package collector

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	collectorv1 "monitor-server/api/proto/collector/v1"
)

// controlRequestTimeout 是 exec / fs 请求等待 Agent 回执的默认超时。
const controlRequestTimeout = 30 * time.Second

// controlRequestSeq 为控制请求生成进程内唯一 request_id。
var controlRequestSeq atomic.Uint64

// agentControl 是一条已注册的 Agent 主机控制流。
type agentControl struct {
	// agentID Agent 标识。
	agentID string
	// stream 控制流（服务端视角）。
	stream collectorv1.HostControl_SessionServer
	// sendCh 单写者发送队列：gRPC 流不允许并发 Send。
	sendCh chan *collectorv1.ControlMessage
	// done 流结束信号。
	done chan struct{}
	// closeOnce 保证 close 幂等。
	closeOnce sync.Once

	// mu 保护 sessions / pending / closed。
	mu sync.Mutex
	// sessions 终端桥订阅表：session_id -> 消息通道。
	sessions map[string]chan *collectorv1.ControlMessage
	// pending 一次性请求等待表：request_id -> 响应通道。
	pending map[string]chan *collectorv1.ControlMessage
	// closed 是否已关闭。
	closed bool
}

// newAgentControl 创建控制流封装。
func newAgentControl(agentID string, stream collectorv1.HostControl_SessionServer) *agentControl {
	return &agentControl{
		agentID:  agentID,
		stream:   stream,
		sendCh:   make(chan *collectorv1.ControlMessage, 256),
		done:     make(chan struct{}),
		sessions: make(map[string]chan *collectorv1.ControlMessage),
		pending:  make(map[string]chan *collectorv1.ControlMessage),
	}
}

// writeLoop 是控制流的唯一发送协程。
func (c *agentControl) writeLoop() {
	for {
		select {
		case <-c.done:
			return
		case msg := <-c.sendCh:
			if msg == nil {
				continue
			}
			if err := c.stream.Send(msg); err != nil {
				c.close()
				return
			}
		}
	}
}

// enqueue 把消息放入发送队列；流已关闭时返回错误。
func (c *agentControl) enqueue(msg *collectorv1.ControlMessage) error {
	select {
	case <-c.done:
		return fmt.Errorf("agent %s 控制通道已断开", c.agentID)
	default:
	}
	select {
	case c.sendCh <- msg:
		return nil
	case <-c.done:
		return fmt.Errorf("agent %s 控制通道已断开", c.agentID)
	}
}

// close 关闭控制流并唤醒所有等待者（幂等）。
func (c *agentControl) close() {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		close(c.done)
		for id, ch := range c.sessions {
			close(ch)
			delete(c.sessions, id)
		}
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.mu.Unlock()
	})
}

// dispatch 按 session_id / request_id 把 Agent 回传消息路由给等待方。
func (c *agentControl) dispatch(msg *collectorv1.ControlMessage) {
	if msg == nil {
		return
	}
	requestID := controlMessageRequestID(msg)
	sessionID := controlMessageSessionID(msg)
	c.mu.Lock()
	defer c.mu.Unlock()
	if requestID != "" {
		if ch, ok := c.pending[requestID]; ok {
			select {
			case ch <- msg:
			default:
			}
		}
	}
	if sessionID != "" {
		if ch, ok := c.sessions[sessionID]; ok {
			select {
			case ch <- msg:
			default:
			}
		}
	}
}

// controlMessageRequestID 提取消息中的 request_id。
func controlMessageRequestID(msg *collectorv1.ControlMessage) string {
	switch payload := msg.GetPayload().(type) {
	case *collectorv1.ControlMessage_ExecResult:
		return payload.ExecResult.GetRequestId()
	case *collectorv1.ControlMessage_FsResult:
		return payload.FsResult.GetRequestId()
	case *collectorv1.ControlMessage_Error:
		return payload.Error.GetRequestId()
	}
	return ""
}

// controlMessageSessionID 提取消息中的 session_id。
func controlMessageSessionID(msg *collectorv1.ControlMessage) string {
	switch payload := msg.GetPayload().(type) {
	case *collectorv1.ControlMessage_Opened:
		return payload.Opened.GetSessionId()
	case *collectorv1.ControlMessage_Data:
		return payload.Data.GetSessionId()
	case *collectorv1.ControlMessage_Exit:
		return payload.Exit.GetSessionId()
	case *collectorv1.ControlMessage_Error:
		return payload.Error.GetSessionId()
	}
	return ""
}

// Session 实现 HostControl.Session：接收 Agent 控制流并注册。
//
// 首帧必须是 ControlHello（携带 agent_id）；注册成功后同一 Agent 的新流会
// 替换旧流。流断开时清理该 Agent 的会话订阅与等待中的请求。
//
// 参数 Parameters:
//   - stream (collectorv1.HostControl_SessionServer): 双向控制流。
//
// 返回 Returns:
//   - err (error): 首帧非法或流读取出错时返回；正常断开返回 nil。
func (s *Service) Session(stream collectorv1.HostControl_SessionServer) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	hello := first.GetHello()
	if hello == nil || strings.TrimSpace(hello.GetAgentId()) == "" {
		return status.Error(codes.InvalidArgument, "first control message must be hello with agent_id")
	}
	agentID := strings.TrimSpace(hello.GetAgentId())
	// 证书身份绑定：Hello 帧的 agent_id 必须与对端 client 证书 CN 一致，
	// 否则记录 WARN 并返回错误关闭控制流（尚未注册任何会话，直接退出即可）。
	if err := s.verifyAgentIdentity(stream.Context(), agentID, "host-control"); err != nil {
		return err
	}
	ctl := newAgentControl(agentID, stream)

	s.ctlMu.Lock()
	old := s.controls[agentID]
	s.controls[agentID] = ctl
	s.ctlMu.Unlock()
	if old != nil {
		old.close()
	}

	go ctl.writeLoop()
	_ = ctl.enqueue(&collectorv1.ControlMessage{
		Payload: &collectorv1.ControlMessage_HelloAck{HelloAck: &collectorv1.ControlHelloAck{Ok: true}},
	})
	s.logger.Info("agent host control connected", "agent_id", agentID, "capabilities", hello.GetCapabilities())

	defer func() {
		s.ctlMu.Lock()
		if current, ok := s.controls[agentID]; ok && current == ctl {
			delete(s.controls, agentID)
		}
		s.ctlMu.Unlock()
		ctl.close()
		s.logger.Info("agent host control disconnected", "agent_id", agentID)
	}()

	for {
		msg, recvErr := stream.Recv()
		if recvErr != nil {
			return recvErr
		}
		ctl.dispatch(msg)
	}
}

// controlFor 返回 Agent 当前活跃的控制流。
func (s *Service) controlFor(agentID string) *agentControl {
	s.ctlMu.Lock()
	defer s.ctlMu.Unlock()
	return s.controls[agentID]
}

// ControlAvailable 返回指定 Agent 的主机控制流是否在线。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//
// 返回 Returns:
//   - (bool): 控制流已注册且未关闭时为 true。
func (s *Service) ControlAvailable(agentID string) bool {
	ctl := s.controlFor(agentID)
	if ctl == nil {
		return false
	}
	ctl.mu.Lock()
	defer ctl.mu.Unlock()
	return !ctl.closed
}

// OpenControlSession 为一次终端桥接订阅指定会话的 Agent 回传消息。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - sessionID (string): 会话标识（同一流内唯一）。
//
// 返回 Returns:
//   - send (func(*collectorv1.ControlMessage) error): 向 Agent 下发控制消息。
//   - recv (<-chan *collectorv1.ControlMessage): Agent 回传消息通道；流断开时关闭。
//   - closeFn (func()): 取消订阅。
//   - err (error): Agent 控制通道不在线或会话标识重复时返回非 nil。
func (s *Service) OpenControlSession(agentID, sessionID string) (send func(*collectorv1.ControlMessage) error, recv <-chan *collectorv1.ControlMessage, closeFn func(), err error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, nil, nil, errors.New("session_id 不能为空")
	}
	ctl := s.controlFor(agentID)
	if ctl == nil {
		return nil, nil, nil, fmt.Errorf("agent %s 控制通道未连接", agentID)
	}
	ch := make(chan *collectorv1.ControlMessage, 64)
	ctl.mu.Lock()
	if ctl.closed {
		ctl.mu.Unlock()
		return nil, nil, nil, fmt.Errorf("agent %s 控制通道已断开", agentID)
	}
	if _, exists := ctl.sessions[sessionID]; exists {
		ctl.mu.Unlock()
		return nil, nil, nil, fmt.Errorf("会话 %s 已存在", sessionID)
	}
	ctl.sessions[sessionID] = ch
	ctl.mu.Unlock()
	closeFn = func() {
		ctl.mu.Lock()
		if current, ok := ctl.sessions[sessionID]; ok && current == ch {
			delete(ctl.sessions, sessionID)
		}
		ctl.mu.Unlock()
	}
	return ctl.enqueue, ch, closeFn, nil
}

// ControlExec 通过 Agent 控制流向指定主机下发一次性命令并等待结果。
//
// 参数 Parameters:
//   - ctx (context.Context): 等待上下文；取消时提前返回。
//   - agentID (string): Agent 标识。
//   - command (string): 要执行的命令。
//   - timeoutSeconds (int): 目标机执行超时（秒）；<=0 用 15，上限 600。
//
// 返回 Returns:
//   - result (*collectorv1.ControlExecResult): 执行结果（含合并输出与退出码）。
//   - err (error): 控制通道不在线、等待超时或上下文取消时返回非 nil。
func (s *Service) ControlExec(ctx context.Context, agentID, command string, timeoutSeconds int) (*collectorv1.ControlExecResult, error) {
	if strings.TrimSpace(command) == "" {
		return nil, errors.New("command 不能为空")
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 15
	}
	if timeoutSeconds > 600 {
		timeoutSeconds = 600
	}
	wait := time.Duration(timeoutSeconds)*time.Second + 5*time.Second
	msg, err := s.controlRoundTrip(ctx, agentID, wait, func(requestID string) *collectorv1.ControlMessage {
		return &collectorv1.ControlMessage{
			Payload: &collectorv1.ControlMessage_Exec{Exec: &collectorv1.ControlExec{
				RequestId: requestID, Command: command, TimeoutSeconds: int32(timeoutSeconds),
			}},
		}
	})
	if err != nil {
		return nil, err
	}
	result := msg.GetExecResult()
	if result == nil {
		if ctlErr := msg.GetError(); ctlErr != nil {
			return nil, errors.New(ctlErr.GetMessage())
		}
		return nil, errors.New("Agent 返回了非预期的控制响应")
	}
	return result, nil
}

// ControlFS 通过 Agent 控制流执行一次文件操作。
//
// 参数 Parameters:
//   - ctx (context.Context): 等待上下文。
//   - agentID (string): Agent 标识。
//   - op (string): 操作类型：list / read / write / rename / remove。
//   - path (string): 目标路径。
//   - newPath (string): 新路径（仅 rename）。
//   - data ([]byte): 写入内容（仅 write）。
//
// 返回 Returns:
//   - result (*collectorv1.ControlFSResult): 文件操作结果。
//   - err (error): 控制通道不在线、等待超时或上下文取消时返回非 nil。
func (s *Service) ControlFS(ctx context.Context, agentID, op, path, newPath string, data []byte) (*collectorv1.ControlFSResult, error) {
	wait := 30 * time.Second
	if op == "read" || op == "write" {
		wait = 90 * time.Second
	}
	msg, err := s.controlRoundTrip(ctx, agentID, wait, func(requestID string) *collectorv1.ControlMessage {
		return &collectorv1.ControlMessage{
			Payload: &collectorv1.ControlMessage_Fs{Fs: &collectorv1.ControlFS{
				RequestId: requestID, Op: op, Path: path, NewPath: newPath, Data: data,
			}},
		}
	})
	if err != nil {
		return nil, err
	}
	result := msg.GetFsResult()
	if result == nil {
		if ctlErr := msg.GetError(); ctlErr != nil {
			return nil, errors.New(ctlErr.GetMessage())
		}
		return nil, errors.New("Agent 返回了非预期的控制响应")
	}
	return result, nil
}

// controlRoundTrip 发送一条带 request_id 的请求并等待匹配回执。
func (s *Service) controlRoundTrip(ctx context.Context, agentID string, wait time.Duration, build func(requestID string) *collectorv1.ControlMessage) (*collectorv1.ControlMessage, error) {
	ctl := s.controlFor(agentID)
	if ctl == nil {
		return nil, fmt.Errorf("agent %s 控制通道未连接（Agent 未升级或不在线）", agentID)
	}
	requestID := fmt.Sprintf("req-%d-%d", time.Now().UnixNano(), controlRequestSeq.Add(1))
	ch := make(chan *collectorv1.ControlMessage, 1)
	ctl.mu.Lock()
	if ctl.closed {
		ctl.mu.Unlock()
		return nil, fmt.Errorf("agent %s 控制通道已断开", agentID)
	}
	ctl.pending[requestID] = ch
	ctl.mu.Unlock()
	defer func() {
		ctl.mu.Lock()
		delete(ctl.pending, requestID)
		ctl.mu.Unlock()
	}()
	if err := ctl.enqueue(build(requestID)); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case msg, ok := <-ch:
		if !ok || msg == nil {
			return nil, fmt.Errorf("agent %s 控制通道已断开", agentID)
		}
		return msg, nil
	case <-ctl.done:
		return nil, fmt.Errorf("agent %s 控制通道已断开", agentID)
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, fmt.Errorf("等待 Agent 响应超时（%s）", wait)
	}
}
