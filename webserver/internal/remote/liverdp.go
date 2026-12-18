package remote

// liverdp.go 承载 native RDP 会话：webserver 内置 rdpcore 客户端直连目标机 3389，
// 不经过 guacd。协议转换（RDP 帧缓冲 ↔ Guacamole 指令）在 internal/remote/rdpnative，
// 本文件只做三件事：浏览器 WebSocket 适配、录像落盘、会话审计收尾——
// 与 vncproxy.go（native VNC）保持相同的结构。

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/company/monitor-webserver/internal/remote/rdpnative"
)

// runNativeRDP 运行一次 native RDP 会话直到任一侧结束。
//
// 与 guacd 路径（ServeRemoteDesktop 的 Dial→handshakeGuacd→relay）保持相同的
// 审计语义：返回值回填外层会话记录的收尾字段；建立失败时 failed=true、
// reason=握手失败，并向浏览器发送 error 指令。
//
// 参数 Parameters:
//   - client (*websocket.Conn): 浏览器 WebSocket 连接。
//   - ticket (Ticket): 已消费的一次性票据。
//   - clientIP (string): 操作人来源地址。
//   - hint (DisplayHint): 浏览器上报分辨率（RDP 初始画面尺寸由连接期协商，
//     运行期浏览器 size 指令会经 disp 通道改远端分辨率，此参数仅作日志参考）。
//   - endpoint (*RemoteEndpoint): 已解密的连接配置。
//   - password (string): 已解密的 RDP 密码。
//   - session (*RDPSession): 已创建的会话行（用于录像命名）。
//   - startedAt (time.Time): 会话开始时间。
//
// 返回 Returns:
//   - bytesIn, bytesOut (int64): 双向字节数。
//   - reason (string): 断开原因（closeReason* 常量）。
//   - recordingPath (string): 录像相对路径；未录像时为空。
//   - failed (bool): 会话是否建立失败。
func (s *Service) runNativeRDP(
	client *websocket.Conn,
	ticket Ticket,
	clientIP string,
	hint DisplayHint,
	endpoint *RemoteEndpoint,
	password string,
	session *RDPSession,
	startedAt time.Time,
) (bytesIn, bytesOut int64, reason string, recordingPath string, failed bool) {
	address := net.JoinHostPort(endpoint.Host, strconv.Itoa(endpoint.Port))

	// 录像：与 guacd 模式共用命名规则（guacd.go RecordingName 的公式），
	// 但由本进程直接落盘（不经过 guacd 的 recording 参数），因此只依赖
	// RecordingEnabled + LocalRecordingDir，与 guacd 是否部署无关。
	//
	// Flush 与 Close 必须在【同一个 defer】里按序执行：拆成两个 defer 会因
	// LIFO 先 Close 后 Flush，尾部缓冲全部丢失并报 file already closed。
	var (
		recordingWriter *bufio.Writer
		recordingFile   *os.File
	)
	defer func() {
		if recordingWriter == nil {
			return
		}
		if err := recordingWriter.Flush(); err != nil {
			slog.Warn("刷新 native RDP 录像文件失败", "session_id", session.ID, "error", err)
		}
		if recordingFile != nil {
			_ = recordingFile.Close()
		}
	}()
	if s.guac.RecordingEnabled && strings.TrimSpace(s.guac.LocalRecordingDir) != "" {
		name := fmt.Sprintf("%d-%d.guac", session.ID, startedAt.Unix())
		relative := path.Join(startedAt.Format("20060102"), name)
		dir := filepath.Join(s.guac.LocalRecordingDir, startedAt.Format("20060102"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			slog.Warn("创建 native RDP 录像目录失败，本次会话不录像",
				"session_id", session.ID, "dir", dir, "error", err)
		} else {
			file, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				slog.Warn("创建 native RDP 录像文件失败，本次会话不录像",
					"session_id", session.ID, "error", err)
			} else {
				recordingPath = relative
				recordingFile = file
				recordingWriter = bufio.NewWriter(file)
			}
		}
	}

	// 浏览器 WebSocket → 指令通道。帧里可以有多条指令，逐条解析后投递。
	instructions := make(chan rdpnative.ClientInstruction, 64)
	serveReturned := make(chan struct{})
	go func() {
		defer close(instructions)
		for {
			_, data, err := client.ReadMessage()
			if err != nil {
				return
			}
			atomic.AddInt64(&bytesIn, int64(len(data)))
			pending := data
			for len(bytes.TrimSpace(pending)) > 0 {
				buffered := bufio.NewReader(bytes.NewReader(pending))
				opcode, args, parseErr := readInstruction(buffered)
				if parseErr != nil {
					return
				}
				pending = pending[len(pending)-buffered.Buffered():]
				select {
				case instructions <- rdpnative.ClientInstruction{Opcode: opcode, Args: args}:
				case <-serveReturned:
					return
				}
			}
		}
	}()

	// 向浏览器的写入回调：首次调用前先发会话号通知（浏览器隧道靠第一条指令
	// 标记「已打开」，与 guacd 模式一致），每条指令落录像、计字节。
	var (
		writeOnce sync.Once
		recWarned sync.Once
	)
	write := func(opcode string, args ...string) error {
		payload, err := encodeInstruction(opcode, args...)
		if err != nil {
			return err
		}
		if recordingWriter != nil {
			if _, err := recordingWriter.Write(payload); err != nil {
				recWarned.Do(func() {
					slog.Warn("写 native RDP 录像失败（本会话后续录像内容缺失）",
						"session_id", session.ID, "error", err)
				})
			}
		}
		atomic.AddInt64(&bytesOut, int64(len(payload)))
		return client.WriteMessage(websocket.TextMessage, payload)
	}
	notice := func() {
		writeOnce.Do(func() {
			payload, err := encodeInstruction("", strconv.FormatUint(uint64(session.ID), 10))
			if err != nil {
				return
			}
			atomic.AddInt64(&bytesOut, int64(len(payload)))
			_ = client.WriteMessage(websocket.TextMessage, payload)
		})
	}

	// 握手超时：RDP 的安全协商可能先后尝试多组 TLS×CredSSP 组合，guacd 握手
	// 的 15 秒对它太短；取配置值与 45 秒默认的较大者。
	handshakeTimeout := s.guac.HandshakeTimeout
	if handshakeTimeout < rdpnative.DefaultHandshakeTimeout {
		handshakeTimeout = rdpnative.DefaultHandshakeTimeout
	}

	opts := rdpnative.ServeOptions{
		Address:                  address,
		Username:                 endpoint.Username,
		Password:                 password,
		StandardSecurityFallback: s.RDPStandardFallback(),
		TLSFallback:              s.RDPTLSFallback(),
		DialTimeout:              s.guac.DialTimeout,
		HandshakeTimeout:         handshakeTimeout,
		IdleTimeout:              s.guac.IdleTimeout,
		Write: func(opcode string, args ...string) error {
			// ready 是 Serve 发出的第一条指令，会话号通知插在它前面。
			notice()
			return write(opcode, args...)
		},
	}
	nextInput := func() (rdpnative.ClientInstruction, error) {
		select {
		case ins, ok := <-instructions:
			if !ok {
				return rdpnative.ClientInstruction{}, io.EOF
			}
			return ins, nil
		case <-serveReturned:
			return rdpnative.ClientInstruction{}, io.EOF
		}
	}

	result := rdpnative.Serve(context.Background(), opts, nextInput)
	close(serveReturned)

	switch result.Close {
	case rdpnative.CloseIdle:
		reason = closeReasonIdleTimeout
	case rdpnative.CloseTarget:
		reason = closeReasonGatewayClosed
	default:
		reason = closeReasonNormal
	}
	if !result.Connected {
		failed = true
		reason = closeReasonHandshakeFailed
		s.logSessionFailure(ticket, clientIP, result.Err.Error())
		writeClientError(client, result.Err.Error())
		return bytesIn, bytesOut, reason, recordingPath, failed
	}
	if result.Err != nil && result.Close != rdpnative.CloseClient {
		slog.Warn("native RDP 会话异常结束",
			"agent_id", ticket.AgentID,
			"operator", ticket.Operator,
			"client_ip", clientIP,
			"session_id", session.ID,
			"close", result.Close,
			"error", result.Err)
	}
	return bytesIn, bytesOut, reason, recordingPath, failed
}
