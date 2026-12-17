package transport

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"time"

	"google.golang.org/grpc"
	collectorv1 "monitor-client/collector/v1"
	"monitor-client/internal/config"
	"monitor-client/internal/hostctl"
)

// hostControlMaxMessageSize 是控制流单帧大小上限（文件读写与终端输出共用）。
// 与 Collector 侧保持一致，避免大文件/长日志在默认 4MB 处被截断。
const hostControlMaxMessageSize = 32 << 20

// maxFSReadBytes 是单次文件读取上限，防止误读超大文件打爆控制流与内存。
const maxFSReadBytes = 24 << 20

// AgentCapabilities 返回 Agent 在 Register 中声明的可选能力。
//
// 参数 Parameters:
//   - cfg (config.Config): Agent 配置。
//
// 返回 Returns:
//   - ([]string): 能力标识列表；关闭控制通道或其它平台时为空。
//
// Windows 也启用控制通道（exec / fs）：没有 SSH 配置的 Windows 主机靠它完成
// 事件中心处置与「系统管理」实时采集；本机 pty 仅 Linux 支持（能力表由 Manager 声明）。
func AgentCapabilities(cfg config.Config) []string {
	if (runtime.GOOS == "linux" || runtime.GOOS == "windows") && cfg.HostControl.Enabled {
		return []string{"hostctl"}
	}
	return nil
}

// RunHostControl 运行本机控制流客户端：连接 Collector 的 HostControl.Session，
// 断线自动退避重连，直到 ctx 取消。
//
// 该流与遥测 Connect 流物理隔离，终端字节/命令/文件请求不会阻塞心跳与指标上报。
//
// 参数 Parameters:
//   - ctx (context.Context): 生命周期；取消时关闭全部本机 pty 会话并退出。
//   - cfg (config.Config): Agent 配置（地址、证书、agent_id 等）。
//   - mgr (*hostctl.Manager): 本机 pty/exec/fs 管理器。
//
// 返回 Returns:
//   - err (error): 仅在 ctx 被取消且非正常结束时可能返回；正常退出返回 nil。
func RunHostControl(ctx context.Context, cfg config.Config, mgr *hostctl.Manager) error {
	if mgr == nil || !cfg.HostControl.Enabled || (runtime.GOOS != "linux" && runtime.GOOS != "windows") {
		return nil
	}
	backoff := time.Second
	for ctx.Err() == nil {
		err := runHostControlSession(ctx, cfg, mgr)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			log.Printf("host control %s: %v; retry in %s", cfg.ServerAddress, err, backoff)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		backoff *= 2
		if backoff > cfg.ReconnectMax {
			backoff = cfg.ReconnectMax
		}
	}
	return nil
}

// runHostControlSession 建立一条控制流会话并处理中心下发请求，直到流断开。
func runHostControlSession(ctx context.Context, cfg config.Config, mgr *hostctl.Manager) error {
	creds, err := clientCredentials(cfg)
	if err != nil {
		return err
	}
	conn, err := grpc.NewClient(cfg.ServerAddress,
		grpc.WithTransportCredentials(creds),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(hostControlMaxMessageSize),
			grpc.MaxCallSendMsgSize(hostControlMaxMessageSize),
		))
	if err != nil {
		return err
	}
	defer conn.Close()

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := collectorv1.NewHostControlClient(conn).Session(sctx)
	if err != nil {
		return err
	}
	if err := stream.Send(&collectorv1.ControlMessage{
		Payload: &collectorv1.ControlMessage_Hello{Hello: &collectorv1.ControlHello{
			AgentId:      cfg.AgentID,
			BootId:       bootID,
			Capabilities: mgr.Capabilities(),
		}},
	}); err != nil {
		return fmt.Errorf("send control hello: %w", err)
	}
	// 等待中心确认注册成功；旧 Collector 未实现该服务时在这里就会返回 Unimplemented。
	ack, err := stream.Recv()
	if err != nil {
		return fmt.Errorf("control handshake: %w", err)
	}
	if helloAck := ack.GetHelloAck(); helloAck == nil || !helloAck.GetOk() {
		reason := "collector rejected control session"
		if helloAck != nil && helloAck.GetError() != "" {
			reason = helloAck.GetError()
		}
		return fmt.Errorf("control handshake rejected: %s", reason)
	}
	log.Printf("host control connected to %s (capabilities=%v)", cfg.ServerAddress, mgr.Capabilities())

	outbound := make(chan *collectorv1.ControlMessage, 256)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			select {
			case <-sctx.Done():
				return
			case msg := <-outbound:
				if msg == nil {
					continue
				}
				if err := stream.Send(msg); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	send := func(msg *collectorv1.ControlMessage) error {
		select {
		case outbound <- msg:
			return nil
		case <-sctx.Done():
			return sctx.Err()
		}
	}

	defer func() {
		// 控制流断开只清会话、不停用管理器（mgr 由进程生命周期持有，重连复用；
		// 旧实现 CloseAll 会把管理器永久置为 closed，重连后终端全部报
		// "控制管理器已关闭"，须重启 Agent 进程才能恢复）。
		mgr.Reset()
		cancel()
		<-writerDone
	}()

	for {
		msg, err := stream.Recv()
		if err != nil {
			return err
		}
		switch payload := msg.GetPayload().(type) {
		case *collectorv1.ControlMessage_Open:
			handleControlOpen(payload.Open, mgr, send)
		case *collectorv1.ControlMessage_Data:
			if writeErr := mgr.Write(payload.Data.GetSessionId(), payload.Data.GetData()); writeErr != nil {
				_ = send(controlError(payload.Data.GetSessionId(), "", writeErr.Error()))
			}
		case *collectorv1.ControlMessage_Resize:
			if resizeErr := mgr.Resize(payload.Resize.GetSessionId(), payload.Resize.GetCols(), payload.Resize.GetRows()); resizeErr != nil {
				_ = send(controlError(payload.Resize.GetSessionId(), "", resizeErr.Error()))
			}
		case *collectorv1.ControlMessage_Close:
			mgr.Close(payload.Close.GetSessionId())
		case *collectorv1.ControlMessage_Exec:
			go handleControlExec(sctx, payload.Exec, mgr, send)
		case *collectorv1.ControlMessage_Fs:
			go handleControlFS(payload.Fs, mgr, send)
		default:
			// hello_ack / 未知分支忽略，保持向前兼容。
		}
	}
}

// handleControlOpen 启动 pty 会话并把输出/退出事件回传中心。
func handleControlOpen(req *collectorv1.ControlOpen, mgr *hostctl.Manager, send func(*collectorv1.ControlMessage) error) {
	if req == nil {
		return
	}
	sessionID := req.GetSessionId()
	onData := func(id string, data []byte) {
		_ = send(&collectorv1.ControlMessage{
			Payload: &collectorv1.ControlMessage_Data{Data: &collectorv1.ControlData{
				SessionId: id, Data: data,
			}},
		})
	}
	onExit := func(id string, code int32, reason string) {
		_ = send(&collectorv1.ControlMessage{
			Payload: &collectorv1.ControlMessage_Exit{Exit: &collectorv1.ControlExit{
				SessionId: id, ExitCode: code, Reason: reason,
			}},
		})
	}
	pid, userName, shellPath, err := mgr.Open(sessionID, req.GetShell(), req.GetCols(), req.GetRows(), onData, onExit)
	if err != nil {
		_ = send(controlError(sessionID, "", err.Error()))
		return
	}
	_ = send(&collectorv1.ControlMessage{
		Payload: &collectorv1.ControlMessage_Opened{Opened: &collectorv1.ControlOpened{
			SessionId: sessionID, Pid: pid, User: userName, Shell: shellPath,
		}},
	})
	mgr.Start(sessionID)
}

// handleControlExec 执行一次性命令并回传结果。
func handleControlExec(ctx context.Context, req *collectorv1.ControlExec, mgr *hostctl.Manager, send func(*collectorv1.ControlMessage) error) {
	if req == nil {
		return
	}
	timeout := time.Duration(req.GetTimeoutSeconds()) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	output, code, err := mgr.Exec(ctx, req.GetCommand(), timeout)
	result := &collectorv1.ControlExecResult{
		RequestId: req.GetRequestId(),
		Output:    output,
		ExitCode:  int32(code),
	}
	// 非零退出由 exit_code 表达；error 只承载超时/启动失败等执行异常。
	if err != nil && code < 0 {
		result.Error = err.Error()
	}
	_ = send(&collectorv1.ControlMessage{
		Payload: &collectorv1.ControlMessage_ExecResult{ExecResult: result},
	})
}

// handleControlFS 执行文件操作并回传结果。
func handleControlFS(req *collectorv1.ControlFS, mgr *hostctl.Manager, send func(*collectorv1.ControlMessage) error) {
	if req == nil {
		return
	}
	result := &collectorv1.ControlFSResult{RequestId: req.GetRequestId()}
	switch req.GetOp() {
	case "list":
		entries, err := mgr.FSList(req.GetPath())
		if err != nil {
			result.Error = err.Error()
			break
		}
		result.Ok = true
		for _, entry := range entries {
			result.Entries = append(result.Entries, &collectorv1.ControlFileEntry{
				Name: entry.Name, Path: entry.Path, Size: entry.Size,
				Mode: entry.Mode, ModTime: entry.ModTime, IsDir: entry.IsDir,
			})
		}
	case "read":
		data, err := mgr.FSRead(req.GetPath())
		if err != nil {
			result.Error = err.Error()
			break
		}
		if len(data) > maxFSReadBytes {
			result.Error = fmt.Sprintf("文件过大（%d 字节），Agent 通道单次读取上限 %d 字节", len(data), maxFSReadBytes)
			break
		}
		result.Ok = true
		result.Data = data
	case "write":
		if len(req.GetData()) > maxFSReadBytes {
			result.Error = fmt.Sprintf("文件过大（%d 字节），Agent 通道单次写入上限 %d 字节", len(req.GetData()), maxFSReadBytes)
			break
		}
		if err := mgr.FSWrite(req.GetPath(), req.GetData()); err != nil {
			result.Error = err.Error()
			break
		}
		result.Ok = true
	case "rename":
		if err := mgr.FSRename(req.GetPath(), req.GetNewPath()); err != nil {
			result.Error = err.Error()
			break
		}
		result.Ok = true
	case "remove":
		if err := mgr.FSRemove(req.GetPath()); err != nil {
			result.Error = err.Error()
			break
		}
		result.Ok = true
	default:
		result.Error = "不支持的文件操作: " + req.GetOp()
	}
	_ = send(&collectorv1.ControlMessage{
		Payload: &collectorv1.ControlMessage_FsResult{FsResult: result},
	})
}

// controlError 构造控制错误消息。
func controlError(sessionID, requestID, message string) *collectorv1.ControlMessage {
	return &collectorv1.ControlMessage{
		Payload: &collectorv1.ControlMessage_Error{Error: &collectorv1.ControlError{
			SessionId: sessionID, RequestId: requestID, Message: message,
		}},
	}
}
