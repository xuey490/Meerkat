package remote

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"time"
)

// OpenAgentTerminal 通过 Collector 控制通道在目标 Agent 本机启动 pty 终端。
//
// 仅在没有启用 SSH 配置时由 webserver 路由到此路径；输出统一为 io.Pipe，
// 录像、命令捕获、滚动缓冲与 AI 读屏/执行能力与 SSH 终端完全一致。
//
// 参数 Parameters:
//   - sessionID (uint): 审计会话主键（用于录像路径、命令流与 AI 会话标识）。
//   - agentID (string): 目标资产主键。
//   - width, height (int): 初始终端尺寸。
//
// 返回 Returns:
//   - terminal (*Terminal): 已就绪的终端会话。
//   - err (error): 控制通道不可用、Agent 拒绝打开或等待超时时返回非 nil。
func (s *Service) OpenAgentTerminal(sessionID uint, agentID string, width, height int) (*Terminal, error) {
	if s.agentCtl == nil {
		return nil, errors.New("未配置 Collector 管理地址，且该主机未配置 SSH 连接")
	}
	sessionKey := fmt.Sprintf("web-%d", sessionID)
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := s.agentCtl.OpenStream(ctx, agentID, sessionKey)
	if err != nil {
		cancel()
		return nil, err
	}
	fail := func(reason error) (*Terminal, error) {
		cancel()
		stream.Close()
		return nil, reason
	}
	if err := stream.Send(AgentStreamFrame{Type: "open", Cols: width, Rows: height}); err != nil {
		return fail(fmt.Errorf("发送终端打开请求失败: %w", err))
	}

	// 等待 Agent 回传 opened；极端情况下数据帧可能先到，先暂存再补写。
	var pre []byte
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	opened := false
	for !opened {
		select {
		case frame, ok := <-stream.Frames():
			if !ok {
				return fail(errors.New("Agent 控制通道已断开"))
			}
			switch frame.Type {
			case "opened":
				opened = true
			case "data":
				if decoded, decodeErr := base64.StdEncoding.DecodeString(frame.Data); decodeErr == nil {
					pre = append(pre, decoded...)
				}
			case "error":
				message := frame.Message
				if message == "" {
					message = "Agent 打开终端失败"
				}
				return fail(errors.New(message))
			case "exit":
				return fail(fmt.Errorf("Agent 终端会话已结束（exit=%d %s）", frame.ExitCode, frame.Reason))
			}
		case <-timer.C:
			return fail(errors.New("等待 Agent 终端就绪超时（15 秒）"))
		}
	}

	recorder, err := NewRecorder(s.RecordingPath(sessionID), width, height)
	if err != nil {
		return fail(err)
	}
	commands := NewCommandCapture(func(seq int, command string) {
		_ = s.db.Create(&SSHCommand{SessionID: sessionID, Seq: seq, Command: command, RecordedAt: time.Now()})
	})
	pr, pw := io.Pipe()
	terminal := &Terminal{
		agentStream: stream,
		agentCancel: cancel,
		agentWriter: pw,
		stdout:      pr,
		recorder:    recorder,
		commands:    commands,
		screen:      NewScrollback(ScrollbackMaxLines),
		sessionID:   sessionID,
	}
	go func() {
		defer func() { _ = pw.Close() }()
		if len(pre) > 0 {
			if _, writeErr := pw.Write(pre); writeErr != nil {
				return
			}
		}
		for {
			select {
			case <-ctx.Done():
				return
			case frame, ok := <-stream.Frames():
				if !ok {
					return
				}
				switch frame.Type {
				case "data":
					decoded, decodeErr := base64.StdEncoding.DecodeString(frame.Data)
					if decodeErr != nil {
						continue
					}
					if _, writeErr := pw.Write(decoded); writeErr != nil {
						return
					}
				case "exit", "error":
					return
				}
			}
		}
	}()
	return terminal, nil
}
