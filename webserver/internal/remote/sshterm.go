package remote

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/company/monitor-webserver/internal/ai/capture"
	"github.com/company/monitor-webserver/internal/ai/shellkind"
)

// Terminal 是一次已建立的 SSH 终端会话（pty 已就绪，录像与命令捕获已开启）。
type Terminal struct {
	// client SSH 连接。
	client *ssh.Client
	// session SSH 会话。
	session *ssh.Session
	// stdin 终端输入管道。
	stdin io.WriteCloser
	// stdout 终端输出流。
	stdout io.Reader
	// recorder 会话录像器。
	recorder *Recorder
	// commands 命令流捕获器。
	commands *CommandCapture
	// screen AI 读屏的纯文本滚动缓冲。
	screen *Scrollback
	// sessionID 所属审计会话主键（注册表键）。
	sessionID uint
	// meta 会话元数据快照（AI 会话列表用）。
	meta SSHSession
	// agentStream 非 nil 表示该终端走 Agent 本机 pty 控制通道（非 SSH）。
	agentStream *AgentStream
	// agentCancel 取消 Agent 控制流上下文。
	agentCancel context.CancelFunc
	// agentWriter 写入 Agent 终端输出管道（用于结束 Output 读取）。
	agentWriter *io.PipeWriter
	// closeOnce 保证 Close 幂等。
	closeOnce sync.Once

	// tapMu 保护 tap 探针的挂载（AI 命令执行期间捕获输出）。
	tapMu sync.Mutex
	// tap 当前挂载的命令捕获探针；nil 表示无 AI 命令在执行。
	tap *capture.Tap
	// shellMu 保护 shell 类型探测缓存。
	shellMu sync.Mutex
	// shellKindCache 已探测的 shell 类型缓存；Unknown 表示未探测。
	shellKindCache shellkind.Kind
}

// AttachTap 挂载 AI 命令捕获探针（同一会话同时只允许一个命令在执行）。
func (t *Terminal) AttachTap(tap *capture.Tap) bool {
	t.tapMu.Lock()
	defer t.tapMu.Unlock()
	if t.tap != nil {
		return false
	}
	t.tap = tap
	return true
}

// DetachTap 摘除探针，返回未消费的残余显示（超时/中止时由调用方决定是否回写）。
func (t *Terminal) DetachTap(tap *capture.Tap) []byte {
	t.tapMu.Lock()
	defer t.tapMu.Unlock()
	if t.tap != tap {
		return nil
	}
	t.tap = nil
	return tap.Abort()
}

// ShellKind 返回会话 shell 类型：先读缓存，未探测时向终端写入探针命令并从滚动
// 缓冲解析回显。探测失败回落 Unknown（按 POSIX 包装处理，与 Motty 历史行为一致）。
func (t *Terminal) ShellKind() shellkind.Kind {
	t.shellMu.Lock()
	defer t.shellMu.Unlock()
	if t.shellKindCache != shellkind.Unknown {
		return t.shellKindCache
	}
	if t.screen == nil {
		return shellkind.Unknown
	}
	// 已有历史标记行时不再重复探测（避免把回显当新输出）。
	if strings.Contains(t.ScreenText(200, "scrollback"), "motty-shell:") {
		t.shellKindCache = shellkind.Unknown
		return t.shellKindCache
	}
	if err := t.WriteInput([]byte(shellkind.Probe + "\r")); err != nil {
		return shellkind.Unknown
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(120 * time.Millisecond)
		if kind := parseProbeLines(t.ScreenText(30, "screen")); kind != shellkind.Unknown {
			t.shellKindCache = kind
			return kind
		}
	}
	t.shellKindCache = shellkind.Unknown
	return t.shellKindCache
}

// parseProbeLines 从滚动缓冲尾部解析探针回显，跳过命令自身的字面回显。
func parseProbeLines(text string) shellkind.Kind {
	kind := shellkind.Unknown
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		idx := strings.Index(line, "motty-shell:")
		if idx < 0 {
			continue
		}
		value := line[idx+len("motty-shell:"):]
		// 命令回显带着未展开的字面量与引号；真实输出不含变量名。
		if strings.Contains(value, "$PSVersionTable") || strings.HasPrefix(value, "\"") {
			continue
		}
		if parsed := shellkind.ParseProbe("motty-shell:" + value); parsed != shellkind.Unknown {
			kind = parsed
		}
	}
	return kind
}

// OpenTerminal 建立 SSH 连接、请求 pty 并启动 shell，同时开启录像与命令捕获。
//
// 参数 Parameters:
//   - sessionID (uint): 会话主键（命令流落库使用）。
//   - host (string): 目标地址。
//   - port (int): 端口。
//   - username (string): 登录用户名。
//   - authType (string): password / key。
//   - secret (string): 密码或私钥明文。
//   - passphrase (string): 私钥 passphrase（可空）。
//   - width, height (int): 终端尺寸。
//
// 返回 Returns:
//   - terminal (*Terminal): 就绪的终端会话。
//   - err (error): 连接或 pty 建立失败时返回非 nil。
func (s *Service) OpenTerminal(sessionID uint, host string, port int, username, authType, secret, passphrase string, width, height int) (*Terminal, error) {
	auth, err := sshAuth(authType, secret, passphrase)
	if err != nil {
		return nil, err
	}
	config := &ssh.ClientConfig{
		User: username,
		Auth: auth,
		// 主机密钥 TOFU 校验（评审 P1-4）：首次记录指纹，不符即拒绝（见 hostpins.go）。
		HostKeyCallback: s.sshHostKeyCallback(),
		Timeout:         10 * time.Second,
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return nil, fmt.Errorf("ssh dial %s: %w", addr, err)
	}
	session, err := client.NewSession()
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		_ = client.Close()
		return nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		_ = session.Close()
		_ = client.Close()
		return nil, err
	}
	if err := session.RequestPty("xterm-256color", height, width, ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		_ = session.Close()
		_ = client.Close()
		return nil, err
	}
	if err := session.Shell(); err != nil {
		_ = session.Close()
		_ = client.Close()
		return nil, err
	}

	recorder, err := NewRecorder(s.RecordingPath(sessionID), width, height)
	if err != nil {
		_ = session.Close()
		_ = client.Close()
		return nil, err
	}
	commands := NewCommandCapture(func(seq int, command string) {
		_ = s.db.Create(&SSHCommand{SessionID: sessionID, Seq: seq, Command: command, RecordedAt: time.Now()})
	})

	return &Terminal{
		client:    client,
		session:   session,
		stdin:     stdin,
		stdout:    stdout,
		recorder:  recorder,
		commands:  commands,
		screen:    NewScrollback(ScrollbackMaxLines),
		sessionID: sessionID,
	}, nil
}

// Output 返回终端输出流（供转发到 WebSocket）。
func (t *Terminal) Output() io.Reader { return t.stdout }

// RecordOutput 把一段终端输出写入录像（供 WebSocket 转发处旁路调用）。
func (t *Terminal) RecordOutput(data []byte) { _ = t.recorder.Output(data) }

// WriteInput 把客户端输入写入终端，并旁路记录录像与命令流。
//
// SSH 终端写入 SSH session stdin；Agent 终端把输入封装为 data 帧经控制流下发。
func (t *Terminal) WriteInput(data []byte) error {
	var err error
	if t.agentStream != nil {
		err = t.agentStream.Send(AgentStreamFrame{
			Type: "data", Data: base64.StdEncoding.EncodeToString(data),
		})
	} else {
		_, err = t.stdin.Write(data)
	}
	if err == nil {
		_ = t.recorder.Input(data)
		t.commands.Write(data)
	}
	return err
}

// CancelPendingInput 取消远端 shell 当前已输入但未回车执行的命令行。
func (t *Terminal) CancelPendingInput() error {
	// xterm 按键是逐字节转发的：高危命令命中时，危险命令文本可能已经进入远端 pty 行缓冲。
	// 这里发送 Ctrl+C 取消远端当前输入行，再拦截回车，避免 shell 后续把残留命令执行掉。
	var err error
	if t.agentStream != nil {
		err = t.agentStream.Send(AgentStreamFrame{
			Type: "data", Data: base64.StdEncoding.EncodeToString([]byte{0x03}),
		})
	} else {
		_, err = t.stdin.Write([]byte{0x03})
	}
	if err == nil {
		_ = t.recorder.Input([]byte{0x03})
		t.commands.Write([]byte{0x03})
	}
	return err
}

// Resize 调整终端尺寸。
func (t *Terminal) Resize(width, height int) error {
	if t.agentStream != nil {
		return t.agentStream.Send(AgentStreamFrame{Type: "resize", Cols: width, Rows: height})
	}
	return t.session.WindowChange(height, width)
}

// Close 结束会话：冲刷命令缓冲、关闭录像并关闭 SSH 连接或 Agent 控制流。
func (t *Terminal) Close() {
	t.closeOnce.Do(func() {
		t.commands.Flush()
		_ = t.recorder.Close()
		if t.agentStream != nil {
			// 取消流上下文并关闭输出管道：Collector 检测到流结束会通知 Agent 关闭 pty。
			if t.agentCancel != nil {
				t.agentCancel()
			}
			if t.agentWriter != nil {
				_ = t.agentWriter.Close()
			}
			t.agentStream.Close()
			return
		}
		_ = t.session.Close()
		_ = t.client.Close()
	})
}

// sshAuth 根据认证方式构造 SSH 认证方法。
//
// key 方式解析 PEM / OpenSSH 两种私钥格式；password 方式直接使用密码。
func sshAuth(authType, secret, passphrase string) ([]ssh.AuthMethod, error) {
	if secret == "" {
		return nil, errors.New("缺少密码或私钥")
	}
	if authType == AuthKey {
		var signer ssh.Signer
		var err error
		if passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(secret), []byte(passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(secret))
		}
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	}
	return []ssh.AuthMethod{ssh.Password(secret)}, nil
}

// CreateSession 写入一条 SSH 会话记录（初始为 active）。
func (s *Service) CreateSession(row *SSHSession) error {
	return s.db.Create(row).Error
}

// SetSessionRecording 回写会话的录像文件相对路径。
func (s *Service) SetSessionRecording(id uint, relative string) error {
	return s.db.Model(&SSHSession{}).Where("id = ?", id).Update("recording_path", relative).Error
}

// FinishSession 结束会话：写结束时间、状态、断开原因与流量统计。
func (s *Service) FinishSession(id uint, status, reason string, bytesIn, bytesOut int64) error {
	now := time.Now()
	return s.db.Model(&SSHSession{}).Where("id = ?", id).Updates(map[string]any{
		"status":       status,
		"close_reason": reason,
		"bytes_in":     bytesIn,
		"bytes_out":    bytesOut,
		"ended_at":     now,
	}).Error
}
