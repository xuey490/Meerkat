package k8s

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/apperr"
)

const (
	readTimeout  = 25 * time.Second
	shortTimeout = 45 * time.Second // 单个短变更（cordon、scale、删除 Pod 等）的远端执行上限。
	longTimeout  = 600 * time.Second
	maxLogBytes  = 1 << 20 // Exec 响应上限8MiB，可容纳日志最坏6倍的 JSON 控制字符转义。
)

var (
	// ErrUncertain 表示变更可能已执行，调用方不可重试或改走 SSH。
	ErrUncertain = errors.New("远端变更结果未知，必须核对后处理")
	agentPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	namePattern  = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`)
	imagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,254}$`)
	tokenPattern = regexp.MustCompile(`\b[a-z0-9]{6}\.[a-z0-9]{16}\b`)
	hashPattern  = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	uuidPattern  = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
	secretFlag   = regexp.MustCompile(`(?i)(--(?:token|certificate-key)(?:=|\s+))\S+`)
)

// safeError 保留底层错误类型供传输分类，同时仅以脱敏文本展示错误。
type safeError struct{ cause error }

// Error 返回已脱敏文本。
func (e safeError) Error() string { return redact(e.cause.Error()) }

// Unwrap 保留 context/net 错误分类。
func (e safeError) Unwrap() error { return e.cause }

// quote 把任意已校验参数编码为单个 POSIX shell 字面值，永不解释展开。
func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

// command 仅供包内固定命令形态使用，连程序名和静态参数也逐项引用。
func command(args ...string) string {
	out := make([]string, len(args))
	for i, arg := range args {
		out[i] = quote(arg)
	}
	return strings.Join(out, " ")
}

// names 验证 Kubernetes DNS 参数，空值/选项/控制字符等一律拒绝并返回 Invalid。
func names(values ...string) error {
	for _, value := range values {
		if !namePattern.MatchString(value) || strings.Contains(value, "..") {
			return apperr.Invalid("Kubernetes 资源名称无效")
		}
		for _, label := range strings.Split(value, ".") {
			if len(label) > 63 || label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				return apperr.Invalid("Kubernetes DNS 名称无效")
			}
		}
	}
	return nil
}

// redact 清除 join token/证书密钥；输出有界，不保留原始 join 命令。
func redact(text string) string {
	text = tokenPattern.ReplaceAllString(text, "[REDACTED]")
	text = secretFlag.ReplaceAllString(text, "${1}[REDACTED]")
	if len(text) > 16<<10 {
		text = strings.ToValidUTF8(text[:16<<10], "") + "\n[truncated]"
	}
	return text
}

// transportError 仅白名单传输/离线错误允许只读回退；认证、TLS 和命令错误不回退。
func transportError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	for _, deny := range []string{"401", "403", "unauthorized", "forbidden", "permission", "authentication", "certificate", "x509", "tls", "凭据", "认证", "权限"} {
		if strings.Contains(text, deny) {
			return false
		}
	}
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, io.EOF) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	for _, allow := range []string{"connection refused", "connection reset", "unexpected eof", "agent offline", "control channel unavailable", "控制通道不可用", "控制通道不在线", "控制通道未连接", "控制通道已断开", "等待 agent 响应超时", "主机控制通道未连接", "agent 未连接", "agent 不在线", "未配置 collector"} {
		if strings.Contains(text, allow) {
			return true
		}
	}
	return false
}

// exec 执行固定指令：Agent FIRST，只有只读的传输错误可转 SSH；变更不重试。
// 优先使用可取消扩展；兼容旧执行器时不假定 HTTP 超时等于命令 timeout。
func (s *Service) exec(ctx context.Context, agentID string, args []string, read bool, timeout time.Duration) (string, string, error) {
	return s.execOn(ctx, agentID, args, read, read, timeout, nil)
}

// clusterExec 对跨 SSH 的读取再次验证 SSH 侧 UID，防止错误 SSH 端点读取另一个集群。
func (s *Service) clusterExec(ctx context.Context, c *Cluster, agentID string, args []string, read bool, timeout time.Duration) (string, string, error) {
	output, source, err := s.execOn(ctx, agentID, args, read, read, timeout, c)
	if err == nil {
		channel := source
		if agentID == c.BackupAccessAgentID && agentID != "" {
			channel = "backup-" + channel
		}
		if c.source == "" {
			c.source = channel
		} else if c.source != channel {
			c.source = "mixed"
		}
	}
	return output, source, err
}

// execOn 执行命令并单独控制只读回退；目标身份检查可明确禁用 SSH。
func (s *Service) execOn(ctx context.Context, agentID string, args []string, read, allowFallback bool, timeout time.Duration, pinned *Cluster) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	if s.executor == nil {
		return "", "", apperr.Unavailable("远程执行器未配置", nil)
	}
	if len(args) == 0 {
		return "", "", apperr.Invalid("远程指令不能为空")
	}
	osType, err := s.executor.AgentOSContext(ctx, agentID)
	if err != nil {
		return "", "", apperr.Unavailable("无法确认接入机操作系统", safeError{err})
	}
	if osType != "linux" && osType != "windows" {
		return "", "", apperr.Invalid("Kubernetes 接入只支持 Linux 或 Windows")
	}
	if osType == "windows" && args[0] != "kubectl" {
		return "", "", apperr.Invalid("Windows 接入机支持 kubectl 操作，不支持 Linux kubeadm 节点剧本")
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < timeout {
		timeout = time.Until(deadline)
	}
	if timeout <= 0 {
		return "", "", context.DeadlineExceeded
	}
	cmd := command(args...)
	if osType == "windows" {
		cmd = windowsCommand(args...)
		// ponytail: 现有 Windows Agent 经 cmd /c，外层受8191字符限制；超长须升级为结构化 argv 协议。
		if len(cmd) > 8000 {
			return "", "", apperr.Invalid("Windows 命令超过 cmd 长度上限，请缩短 kubeconfig 路径或 context")
		}
	}
	output, code, err := s.agentExec(ctx, agentID, cmd, timeout)
	source := "agent"
	if err != nil && osType == "linux" && read && allowFallback && transportError(err) && ctx.Err() == nil && s.executor.HasEnabledSSHEndpoint(agentID) {
		if pinned != nil {
			identityOut, identityCode, identityErr := s.sshExec(ctx, agentID,
				command(kubectl(pinned, "get", "namespace", "kube-system", "-o", "json")...), timeout)
			if identityErr != nil {
				return "", "ssh", apperr.Unavailable("SSH 集群身份读取失败", safeError{identityErr})
			}
			var ns struct{ Metadata struct{ UID string } }
			if identityCode != 0 || decodeJSON(identityOut, &ns) != nil || pinned.IdentityUID == "" || ns.Metadata.UID != pinned.IdentityUID {
				return "", "ssh", apperr.Conflict("SSH 端点的集群 UID 不匹配或无法验证")
			}
		}
		output, code, err = s.sshExec(ctx, agentID, cmd, timeout)
		source = "ssh"
	}
	if err != nil || code < 0 {
		if !read {
			return "", source, fmt.Errorf("%w: %s", ErrUncertain, redact(fmt.Sprint(err)))
		}
		if err == nil {
			err = errors.New("Agent 未返回有效退出码")
		}
		return "", source, apperr.Unavailable("Kubernetes 接入通道失败", safeError{err})
	}
	if code != 0 {
		failure := fmt.Errorf("命令失败（exit %d）: %s", code, redact(output))
		if !read {
			// kubeadm/drain 非零退出也可能已经产生部分变更。
			return "", source, fmt.Errorf("%w: %s", ErrUncertain, failure)
		}
		return "", source, apperr.Unavailable("Kubernetes 命令失败", failure)
	}
	return output, source, nil
}

// agentExec 优先调用可取消 Agent 方法，不改变 Agent FIRST 约束。
func (s *Service) agentExec(ctx context.Context, agentID, cmd string, timeout time.Duration) (string, int, error) {
	if executor, ok := s.executor.(contextExecutor); ok {
		return executor.AgentExecContext(ctx, agentID, cmd, timeout)
	}
	return s.executor.AgentExec(agentID, cmd, timeout)
}

// sshExec 仅由已校验的只读回退路径调用，优先使用可取消 SSH 方法。
func (s *Service) sshExec(ctx context.Context, agentID, cmd string, timeout time.Duration) (string, int, error) {
	if executor, ok := s.executor.(contextExecutor); ok {
		return executor.RunCommandWithExitContext(ctx, agentID, cmd, timeout)
	}
	return s.executor.RunCommandWithExit(agentID, cmd, timeout)
}

// kubectl 固定公共选项；配置参数经 Save 校验并逐项 shell quote。
func kubectl(c *Cluster, args ...string) []string {
	out := []string{"kubectl", "--request-timeout=20s"}
	if c.KubeconfigPath != "" {
		out = append(out, "--kubeconfig="+c.KubeconfigPath)
	}
	if c.ContextName != "" {
		out = append(out, "--context="+c.ContextName)
	}
	return append(out, args...)
}

// decodeJSON 严格解析 CombinedOutput，仅允许 JSON 前明确的 kubectl Warning 行。
// stderr 若混进 JSON 内部或尾部则报错，不靠寻找任意花括号误判成功。
func decodeJSON(output string, target any) error {
	output = strings.TrimSpace(output)
	for strings.HasPrefix(output, "Warning:") {
		_, rest, found := strings.Cut(output, "\n")
		if !found {
			return errors.New("kubectl 只返回警告，没有 JSON")
		}
		output = strings.TrimSpace(rest)
	}
	if output == "" || output[0] != '{' {
		return errors.New("kubectl 没有返回 JSON 对象（可能混入 stderr）")
	}
	if err := json.Unmarshal([]byte(output), target); err != nil {
		return fmt.Errorf("解析 kubectl JSON 失败（输出可能截断或混入 stderr）: %w", err)
	}
	return nil
}

// identity 读取 kube-system UID，拒绝无 UID 的响应和同名错误集群。
func (s *Service) identity(ctx context.Context, c *Cluster, agentID string, allowSSH bool) (string, string, error) {
	out, source, err := s.execOn(ctx, agentID, kubectl(c, "get", "namespace", "kube-system", "-o", "json"), true, allowSSH, readTimeout, nil)
	if err != nil {
		return "", source, err
	}
	var ns struct {
		Metadata struct{ UID string }
	}
	if err := decodeJSON(out, &ns); err != nil {
		return "", source, err
	}
	if ns.Metadata.UID == "" || !validText(ns.Metadata.UID, 128) {
		return "", source, errors.New("kube-system UID 缺失")
	}
	if c.IdentityUID != "" && c.IdentityUID != ns.Metadata.UID {
		return "", source, apperr.Conflict("接入机 kubeconfig 指向不同集群，UID 不匹配")
	}
	return ns.Metadata.UID, source, nil
}

// access 固定主机探测身份；只读且主机纯传输不可用才允许已固定身份的备机接入。
// 初次 pin 只能来自主接入机，通过 CAS 防止并发探测覆盖身份。
func (s *Service) access(ctx context.Context, c *Cluster, read bool) (string, string, error) {
	uid, source, err := s.identity(ctx, c, c.AccessAgentID, read)
	if err != nil {
		if !read || c.BackupAccessAgentID == "" || c.IdentityUID == "" || !transportError(err) {
			return "", source, err
		}
		_, source, err = s.identity(ctx, c, c.BackupAccessAgentID, true)
		c.source = "backup-" + source
		return c.BackupAccessAgentID, "backup-" + source, err
	}
	if c.IdentityUID == "" {
		result := s.db.WithContext(ctx).Model(&Cluster{}).Where("id = ? AND (identity_uid = '' OR identity_uid IS NULL)", c.ID).
			Update("identity_uid", uid)
		if result.Error != nil {
			return "", source, result.Error
		}
		if result.RowsAffected == 0 {
			current, err := s.cluster(ctx, c.ID)
			if err != nil {
				return "", source, err
			}
			if current.IdentityUID != uid {
				return "", source, apperr.Conflict("并发身份探测不一致")
			}
		}
		c.IdentityUID = uid
	}
	c.source = source
	return c.AccessAgentID, source, nil
}

// readJSON 在已固定身份的同一接入机读取 JSON；命令失败不切备用集群。
func (s *Service) readJSON(ctx context.Context, c *Cluster, agentID string, target any, args ...string) error {
	args = append(args, "-o", "json")
	output, _, err := s.clusterExec(ctx, c, agentID, kubectl(c, args...), true, readTimeout)
	if err != nil {
		return err
	}
	return decodeJSON(output, target)
}

// namespaceArgs 为可选 namespace 构建固定列表参数，非法值返回 Invalid。
func namespaceArgs(namespace string) ([]string, error) {
	if namespace == "" {
		return []string{"--all-namespaces"}, nil
	}
	if err := names(namespace); err != nil {
		return nil, err
	}
	return []string{"--namespace", namespace}, nil
}

// parseJoin 仅接受 kubeadm 输出的 worker join 端点/token/CA hash，拒绝附加 shell 或参数。
func parseJoin(output string) ([]string, error) {
	fields := strings.Fields(strings.TrimSpace(output))
	if len(fields) != 7 || fields[0] != "kubeadm" || fields[1] != "join" ||
		fields[3] != "--token" || fields[5] != "--discovery-token-ca-cert-hash" ||
		!tokenPattern.MatchString(fields[4]) || len(fields[4]) != 23 || !hashPattern.MatchString(fields[6]) {
		return nil, errors.New("kubeadm 未返回受控 worker join 参数")
	}
	host, port, err := net.SplitHostPort(fields[2])
	if err != nil || host == "" {
		return nil, errors.New("join endpoint 无效")
	}
	if net.ParseIP(host) == nil {
		if err := names(host); err != nil {
			return nil, errors.New("join endpoint 主机名无效")
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return nil, errors.New("join endpoint 端口无效")
	}
	return []string{"kubeadm", "join", fields[2], "--token", fields[4], "--discovery-token-ca-cert-hash", fields[6]}, nil
}
