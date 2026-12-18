package eventcenter

import (
	"fmt"
	"net"
	"strings"
	"time"

	gossh "golang.org/x/crypto/ssh"
)

// CredentialProvider 提供目标主机的 SSH 连接凭据。由 app 层注入 remote.Service，
// 本包不直接依赖 remote 包。
type CredentialProvider interface {
	// SSHCredentials 返回资产的 SSH 地址与解密凭据。
	SSHCredentials(agentID string) (host string, port int, username, authType, secret, passphrase string, err error)
	// HasEnabledSSHEndpoint 判断资产是否存在启用中的 SSH 连接配置。
	HasEnabledSSHEndpoint(agentID string) bool
}

// AgentExecProvider 是 Agent 主机控制通道（经 Collector 桥接）。
//
// 没有配置 SSH 连接的主机用它执行处置命令，与远程终端 / 文件管理的路由策略一致：
// 有启用中的 SSH 配置一律 SSH 优先，没有配置才降级到 Agent 本机通道。
type AgentExecProvider interface {
	// AgentExec 在目标 Agent 本机执行一条命令，返回合并输出与退出码。
	// 命令非零退出不视为执行异常，err 只表示控制通道不可用或执行超时/启动失败。
	AgentExec(agentID, command string, timeout time.Duration) (output string, exitCode int, err error)
}

// ExecResult 是一次远程命令执行的结果。
type ExecResult struct {
	Output   string
	ExitCode int
}

// agentExecTimeout 是经 Agent 控制通道执行单条处置命令的超时。
const agentExecTimeout = 30 * time.Second

// SSHExecutor 在目标主机上执行处置动作（一次性 exec 通道，非交互终端）。
type SSHExecutor struct {
	creds     CredentialProvider
	agentExec AgentExecProvider
	// hostKey SSH 主机密钥校验回调（TOFU，由 app 层注入 remote 的指纹记录）；
	// nil 表示不校验（insecure 策略）。
	hostKey gossh.HostKeyCallback
}

// NewSSHExecutor 创建远程执行器。
func NewSSHExecutor(creds CredentialProvider) *SSHExecutor {
	return &SSHExecutor{creds: creds}
}

// SetHostKeyCallback 注入 SSH 主机密钥校验回调（与远程终端模块共用同一份 TOFU 指纹记录）。
//
// 参数 Parameters:
//   - cb (gossh.HostKeyCallback): 回调；nil 表示跳过校验。
func (e *SSHExecutor) SetHostKeyCallback(cb gossh.HostKeyCallback) {
	e.hostKey = cb
}

// SetAgentExec 注入 Agent 主机控制通道（未配置 SSH 连接时的降级执行通道）。
//
// 参数 Parameters:
//   - provider (AgentExecProvider): 控制通道；nil 表示不启用降级。
func (e *SSHExecutor) SetAgentExec(provider AgentExecProvider) {
	e.agentExec = provider
}

// Run 在目标主机上执行一条命令（10 秒连接超时，命令本身无超时限制——调用方传 ctx）。
//
// 路由：配置了启用中的 SSH 连接一律走 SSH；没有配置时降级到 Agent 主机控制通道
// （经 Collector 在 Agent 本机执行），避免「没配 SSH 凭据」的主机所有处置动作直接失败。
//
// 参数 Parameters:
//   - agentID (string): 主机标识。
//   - command (string): 待执行命令。
//
// 返回 Returns:
//   - res (*ExecResult): 输出与退出码。
//   - err (error): 连接、认证或控制通道失败时返回非 nil（命令非零退出不视为连接错误）。
func (e *SSHExecutor) Run(agentID, command string) (*ExecResult, error) {
	if e.creds == nil && e.agentExec == nil {
		return nil, fmt.Errorf("未配置 SSH 凭据服务，无法远程执行处置动作")
	}
	if e.creds != nil && e.creds.HasEnabledSSHEndpoint(agentID) {
		return e.runSSH(agentID, command)
	}
	if e.agentExec != nil {
		out, code, err := e.agentExec.AgentExec(agentID, command, agentExecTimeout)
		if err != nil {
			return nil, fmt.Errorf("该主机未配置可用的 SSH 连接，Agent 控制通道执行失败: %w", err)
		}
		return &ExecResult{Output: strings.TrimSpace(out), ExitCode: code}, nil
	}
	return e.runSSH(agentID, command)
}

// runSSH 经 SSH 在目标主机执行一条命令。
func (e *SSHExecutor) runSSH(agentID, command string) (*ExecResult, error) {
	if e.creds == nil {
		return nil, fmt.Errorf("未配置 SSH 凭据服务，无法远程执行处置动作")
	}
	host, port, username, authType, secret, passphrase, err := e.creds.SSHCredentials(agentID)
	if err != nil {
		return nil, fmt.Errorf("读取主机 SSH 连接配置失败: %w", err)
	}
	auth, err := sshAuthMethod(authType, secret, passphrase)
	if err != nil {
		return nil, err
	}
	hostKey := e.hostKey
	if hostKey == nil {
		// 未注入回调（insecure 策略）：保留旧行为，仅显式降级可达此分支。
		hostKey = gossh.InsecureIgnoreHostKey()
	}
	cfg := &gossh.ClientConfig{
		User:            username,
		Auth:            auth,
		HostKeyCallback: hostKey, // 主机密钥 TOFU 校验（评审 P1-4），与终端模块同一份指纹记录
		Timeout:         10 * time.Second,
	}
	client, err := gossh.Dial("tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)), cfg)
	if err != nil {
		return nil, fmt.Errorf("连接 %s:%d 失败: %w", host, port, err)
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer session.Close()

	var out strings.Builder
	session.Stdout = &out
	session.Stderr = &out
	exitCode := 0
	err = session.Run(command)
	if err != nil {
		if exitErr, ok := err.(*gossh.ExitError); ok {
			exitCode = exitErr.ExitStatus()
		} else {
			return nil, fmt.Errorf("执行命令失败: %w", err)
		}
	}
	return &ExecResult{Output: strings.TrimSpace(out.String()), ExitCode: exitCode}, nil
}

// QuarantineFile 把目标主机上的文件移入隔离目录（保留权限，可还原）。
//
// 隔离目录固定为 /var/lib/meerkat-quarantine（root 预创建），文件重命名附加
// .quarantined 后缀并 chmod 000。原路径、摘要与还原命令记录在 ec_quarantines。
func (e *SSHExecutor) QuarantineFile(agentID, path, incidentID string) (*QuarantineItem, error) {
	path = strings.TrimSpace(path)
	if path == "" || strings.ContainsAny(path, ";\n|&$`") {
		return nil, fmt.Errorf("非法路径 %q", path)
	}
	// sha256sum 失败不阻断隔离（文件可能已消失），但记进输出供排查。
	const quarantineDir = "/var/lib/meerkat-quarantine"
	script := fmt.Sprintf(
		`mkdir -p %[1]s && chmod 700 %[1]s && `+
			`sha=$(sha256sum %[2]q 2>/dev/null | cut -d" " -f1) && `+
			`sz=$(stat -c '%%s' %[2]q 2>/dev/null) && md=$(stat -c '%%a' %[2]q 2>/dev/null) && `+
			`mv %[2]q %[1]s/ && name=$(ls %[1]s | head -n1) && mv %[1]s/$name %[1]s/$name.quarantined && chmod 000 %[1]s/$name.quarantined && `+
			`echo "$sha|$sz|$md|%[1]s/$name.quarantined"`,
		quarantineDir, path)
	res, err := e.Run(agentID, script)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("隔离失败（退出码 %d）：%s", res.ExitCode, res.Output)
	}
	item := &QuarantineItem{
		IncidentID:   incidentID,
		AgentID:      agentID,
		OriginalPath: path,
		Reason:       "",
	}
	parts := strings.SplitN(res.Output, "|", 4)
	if len(parts) == 4 {
		item.SHA256 = parts[0]
		item.Size = parseInt64(parts[1])
		item.Mode = uint32(parseInt64(parts[2]))
		item.StoredPath = parts[3]
	}
	return item, nil
}

// RestoreQuarantine 把隔离文件还原到原路径（还原后删除隔离副本）。
func (e *SSHExecutor) RestoreQuarantine(item *QuarantineItem) error {
	if item.StoredPath == "" || strings.ContainsAny(item.StoredPath, ";\n|&$`") {
		return fmt.Errorf("隔离副本路径缺失或非法")
	}
	mode := item.Mode
	if mode == 0 {
		mode = 0o644
	}
	script := fmt.Sprintf(
		`mv %[1]q %[2]q && chmod %[3]o %[2]q`,
		item.StoredPath, item.OriginalPath, mode)
	res, err := e.Run(item.AgentID, script)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("还原失败（退出码 %d）：%s", res.ExitCode, res.Output)
	}
	return nil
}

// DeleteQuarantineCopy 永久删除隔离副本（记录删除时调用）。
func (e *SSHExecutor) DeleteQuarantineCopy(item *QuarantineItem) error {
	if item.StoredPath == "" {
		return nil
	}
	_, err := e.Run(item.AgentID, fmt.Sprintf(`rm -f %[1]q`, item.StoredPath))
	return err
}

// BlockIP 在目标主机上插入一条 iptables/nftables 临时封禁规则。
func (e *SSHExecutor) BlockIP(agentID, ip string) error {
	ip = strings.TrimSpace(ip)
	if ip == "" || strings.ContainsAny(ip, " /;|&$`") {
		return fmt.Errorf("非法 IP：%q", ip)
	}
	res, err := e.Run(agentID, fmt.Sprintf(
		`iptables -w -I INPUT -s %[1]q -j DROP 2>/dev/null || nft add rule inet filter input ip saddr %[1]q drop`, ip))
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("封禁失败：%s", res.Output)
	}
	return nil
}

// UnblockIP 移除目标主机上的封禁规则（两种防火墙都尝试，保证不残留）。
func (e *SSHExecutor) UnblockIP(agentID, ip string) error {
	ip = strings.TrimSpace(ip)
	if ip == "" || strings.ContainsAny(ip, " /;|&$`") {
		return fmt.Errorf("非法 IP：%q", ip)
	}
	_, _ = e.Run(agentID, fmt.Sprintf(`iptables -w -D INPUT -s %[1]q -j DROP 2>/dev/null; `+
		`nft delete rule inet filter input ip saddr %[1]q drop 2>/dev/null; true`, ip))
	return nil
}

// FreezeProcess 对目标主机上的进程发 SIGSTOP（冻结而非杀，可 SIGCONT 恢复）。
func (e *SSHExecutor) FreezeProcess(agentID, pattern string) (string, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || strings.ContainsAny(pattern, ";\n|&$`") {
		return "", fmt.Errorf("非法进程匹配串 %q", pattern)
	}
	res, err := e.Run(agentID,
		fmt.Sprintf(`pids=$(pgrep -f %[1]q); if [ -n "$pids" ]; then kill -STOP $pids; echo "frozen: $pids"; else echo "no-match"; fi`, pattern))
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", fmt.Errorf("冻结失败（退出码 %d）：%s", res.ExitCode, res.Output)
	}
	return res.Output, nil
}

// ResumeProcess 对冻结的进程发 SIGCONT。
func (e *SSHExecutor) ResumeProcess(agentID, pattern string) (string, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || strings.ContainsAny(pattern, ";\n|&$`") {
		return "", fmt.Errorf("非法进程匹配串 %q", pattern)
	}
	res, err := e.Run(agentID,
		fmt.Sprintf(`pids=$(pgrep -f %[1]q); if [ -n "$pids" ]; then kill -CONT $pids; echo "resumed: $pids"; else echo "no-match"; fi`, pattern))
	if err != nil {
		return "", err
	}
	return res.Output, nil
}

// sshAuthMethod 根据认证方式构造 SSH 认证方法（与 remote 包口径一致）。
func sshAuthMethod(authType, secret, passphrase string) ([]gossh.AuthMethod, error) {
	if secret == "" {
		return nil, fmt.Errorf("该主机未配置密码或私钥，请先在远程运维里补全 SSH 连接配置")
	}
	if authType == "key" {
		var signer gossh.Signer
		var err error
		if passphrase != "" {
			signer, err = gossh.ParsePrivateKeyWithPassphrase([]byte(secret), []byte(passphrase))
		} else {
			signer, err = gossh.ParsePrivateKey([]byte(secret))
		}
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		return []gossh.AuthMethod{gossh.PublicKeys(signer)}, nil
	}
	return []gossh.AuthMethod{gossh.Password(secret)}, nil
}

// parseInt64 容错解析整数文本。
func parseInt64(s string) int64 {
	var n int64
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			return n
		}
		n = n*10 + int64(r-'0')
	}
	return n
}
