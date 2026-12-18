package remote

import (
	"errors"
	"fmt"
	"net"
	"strconv"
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
	if timeout <= 0 {
		timeout = commandRunTimeout
	}
	// 无启用的 SSH 配置：降级到 Agent 本机控制通道（exec 已返回退出码）。
	if !s.HasEnabledSSHEndpoint(agentID) {
		return s.AgentExec(agentID, command, timeout)
	}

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
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return "", -1, fmt.Errorf("ssh dial %s: %w", addr, err)
	}
	// 关闭连接会让阻塞中的 CombinedOutput 立即返回，避免超时后泄漏 goroutine。
	defer func() { _ = client.Close() }()

	session, err := client.NewSession()
	if err != nil {
		return "", -1, fmt.Errorf("ssh new session: %w", err)
	}
	defer func() { _ = session.Close() }()

	type commandResult struct {
		output []byte
		err    error
	}
	done := make(chan commandResult, 1)
	go func() {
		output, runErr := session.CombinedOutput(command)
		done <- commandResult{output: output, err: runErr}
	}()

	select {
	case res := <-done:
		if res.err != nil {
			var exitErr *ssh.ExitError
			if errors.As(res.err, &exitErr) {
				return string(res.output), exitErr.ExitStatus(), nil
			}
			return string(res.output), -1, fmt.Errorf("执行命令失败: %w", res.err)
		}
		return string(res.output), 0, nil
	case <-time.After(timeout):
		_ = client.Close()
		return "", -1, fmt.Errorf("命令执行超时（超过 %s）", timeout)
	}
}
