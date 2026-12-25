package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// RunCommandWithExit 在目标主机上执行一条命令，返回合并输出与退出码。
//
// 与 RunCommand 的差异：命令非零退出属于「正常执行结果」——返回 exitCode 非 0 且
// err 为 nil，调用方（批量执行、批量上传建目录）据此判定成功/失败；err 只表示
// 取凭据、连接、启动失败或执行超时。
//
// 通道路由与 RunCommand 完全一致：存在已启用的 SSH 配置时走 SSH，否则经 Collector
// 控制通道在 Agent 本机执行（本机 exec，等价于无 SSH 时的本机控制面）。
//
// 参数 Parameters:
//   - agentID (string): 目标资产主键。
//   - command (string): 待执行命令。
//   - timeout (time.Duration): 执行超时；<=0 时用 commandRunTimeout。
//
// 返回 Returns:
//   - output (string): 合并后的 stdout + stderr。
//   - exitCode (int): 命令退出码；执行异常/超时为 -1。
//   - err (error): 连接、执行异常或超时时返回非 nil。
func (s *Service) RunCommandWithExit(agentID, command string, timeout time.Duration) (string, int, error) {
	return s.RunCommandWithExitContext(context.Background(), agentID, command, timeout)
}

// RunCommandWithExitContext 按既有 SSH 优先策略执行命令，不重试或在 SSH 失败后切换通道。
//
// 参数 Parameters:
//   - ctx (context.Context): 调用方取消/截止时间；不可为 nil。
//   - agentID, command (string): 目标资产与待执行命令。
//   - timeout (time.Duration): 执行上限；<=0 使用 commandRunTimeout，Agent 请求保留桥接余量。
//
// 返回 Returns:
//   - output (string): 合并输出，SSH 最多 4 MiB；超限同时返回明确错误。
//   - exitCode (int): 命令退出码，连接/执行异常为 -1。
//   - err (error): 凭据、连接、取消、超时或输出超限错误；非零退出本身不是错误。
//     取消/超时可用 errors.Is 判断。取消覆盖拨号、握手、session 与输出读取。
func (s *Service) RunCommandWithExitContext(ctx context.Context, agentID, command string, timeout time.Duration) (string, int, error) {
	if timeout <= 0 {
		timeout = commandRunTimeout
	}
	if err := ctx.Err(); err != nil {
		return "", -1, err
	}
	// 为既有凭据/路由查询附加上下文，不修改共享 Service 或改变路由策略。
	scoped := *s
	scoped.db = s.db.WithContext(ctx)
	s = &scoped
	// 无启用的 SSH 配置：降级到 Agent 本机控制通道（exec 已返回退出码）。
	if !s.HasEnabledSSHEndpoint(agentID) {
		return s.AgentExecContext(ctx, agentID, command, timeout)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	s.db = s.db.WithContext(ctx)

	host, port, username, authType, secret, passphrase, err := s.SSHCredentials(agentID)
	if err != nil {
		return "", -1, err
	}
	auth, err := sshAuth(authType, secret, passphrase)
	if err != nil {
		return "", -1, err
	}
	config := &ssh.ClientConfig{
		User: username,
		Auth: auth,
		// 主机密钥 TOFU 校验（评审 P1-4）：与终端模块共用同一份指纹记录。
		HostKeyCallback: s.sshHostKeyCallback(),
		Timeout:         commandDialTimeout,
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	return runSSHCommandContext(ctx, addr, config, command)
}

// runSSHCommandContext 用可取消的 TCP 连接承载 SSH；关闭底层连接中断所有阻塞阶段。
func runSSHCommandContext(ctx context.Context, addr string, config *ssh.ClientConfig, command string) (string, int, error) {
	conn, err := (&net.Dialer{Timeout: commandDialTimeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", -1, fmt.Errorf("ssh dial %s: %w", addr, err)
	}
	defer conn.Close() // 连接清理错误不影响已经取得的执行结果。
	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			_ = conn.Close() // 取消必须立即中断握手/session/输出；关闭错误可忽略。
		case <-stop:
		}
	}()
	defer func() {
		close(stop)
		<-stopped
	}()
	// 上下文截止由关闭连接处理，避免 socket deadline 抢先导致取消错误丢失。
	if err := conn.SetDeadline(time.Now().Add(commandDialTimeout)); err != nil {
		return "", -1, err
	}
	sshConn, channels, requests, err := ssh.NewClientConn(conn, addr, config)
	if ctx.Err() != nil {
		if sshConn != nil {
			_ = sshConn.Close() // 取消后的连接清理。
		}
		return "", -1, ctx.Err()
	}
	if err != nil {
		return "", -1, fmt.Errorf("ssh handshake %s: %w", addr, err)
	}
	client := ssh.NewClient(sshConn, channels, requests)
	defer func() { _ = client.Close() }()
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return "", -1, err
	}
	session, err := client.NewSession()
	if err != nil {
		if ctx.Err() != nil {
			return "", -1, ctx.Err()
		}
		return "", -1, fmt.Errorf("ssh new session: %w", err)
	}
	defer func() { _ = session.Close() }()

	output := &execOutputBuffer{close: conn.Close}
	session.Stdout = output
	session.Stderr = output
	err = session.Run(command)
	output.mu.Lock()
	text, truncated := output.buf.String(), output.truncated
	output.mu.Unlock()
	if truncated {
		return text, -1, errExecOutputTooLarge
	}
	if ctx.Err() != nil {
		return text, -1, ctx.Err()
	}
	if err != nil {
		var exitErr *ssh.ExitError
		if errors.As(err, &exitErr) {
			return text, exitErr.ExitStatus(), nil
		}
		return text, -1, fmt.Errorf("执行命令失败: %w", err)
	}
	return text, 0, nil
}

const maxSSHExecOutput = 4 << 20

var errExecOutputTooLarge = errors.New("SSH command output truncated: exceeds 4194304 bytes")

// execOutputBuffer 合并 stdout/stderr 并限制内存；超限时关闭连接，阻止远端无限输出。
type execOutputBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	truncated bool
	close     func() error
}

// Write 并发安全地保留最多 4 MiB 输出；超限返回错误，调用者不得解析截断内容。
func (b *execOutputBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	if n > maxSSHExecOutput-b.buf.Len() {
		n = maxSSHExecOutput - b.buf.Len()
		b.truncated = true
	}
	_, _ = b.buf.Write(p[:n]) // bytes.Buffer.Write 永远成功。
	if b.truncated {
		_ = b.close() // 超限后终止连接；关闭错误不覆盖超限错误。
		return n, errExecOutputTooLarge
	}
	return n, nil
}
