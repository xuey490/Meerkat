package api

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"

	collectorv1 "monitor-server/api/proto/collector/v1"
)

// ControlBridge 是 Collector 主机控制能力（由 collector.Service 实现）。
type ControlBridge interface {
	// ControlAvailable 判断 Agent 控制流是否在线。
	ControlAvailable(agentID string) bool
	// OpenControlSession 订阅一个终端会话的 Agent 回传消息。
	OpenControlSession(agentID, sessionID string) (send func(*collectorv1.ControlMessage) error, recv <-chan *collectorv1.ControlMessage, closeFn func(), err error)
	// ControlExec 下发一次性命令并等待结果。
	ControlExec(ctx context.Context, agentID, command string, timeoutSeconds int) (*collectorv1.ControlExecResult, error)
	// ControlFS 下发文件操作并等待结果。
	ControlFS(ctx context.Context, agentID, op, path, newPath string, data []byte) (*collectorv1.ControlFSResult, error)
}

// SetAdminToken 设置管理 API 访问令牌（为空时控制类端点仅允许回环访问）。
func (s *Server) SetAdminToken(token string) {
	s.adminToken = strings.TrimSpace(token)
}

// controlAuthorized 校验控制类端点访问权限。
//
// 配置了 admin_token 时要求请求头 X-Collector-Token 精确匹配；
// 未配置时仅允许回环地址（同机 webserver），避免内网任意主机拿到 root 终端。
func (s *Server) controlAuthorized(r *http.Request) bool {
	if s.adminToken != "" {
		provided := r.Header.Get("X-Collector-Token")
		return subtle.ConstantTimeCompare([]byte(provided), []byte(s.adminToken)) == 1
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// handleControl 处理 /api/v1/agents/{agentID}/control/{action} 控制类端点。
//
// 动作：
//   - GET  status：Agent 控制流是否在线
//   - POST exec：执行一次性命令
//   - POST fs：文件操作（list/read/write/rename/remove）
//   - POST stream?session_id=xxx：终端双向流（NDJSON 帧）
func (s *Server) handleControl(w http.ResponseWriter, r *http.Request, agentID, action string) {
	if s.control == nil {
		http.Error(w, "host control unavailable", http.StatusServiceUnavailable)
		return
	}
	if !s.controlAuthorized(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch action {
	case "status":
		s.controlStatus(w, r, agentID)
	case "exec":
		s.controlExec(w, r, agentID)
	case "fs":
		s.controlFS(w, r, agentID)
	case "stream":
		s.controlStream(w, r, agentID)
	default:
		http.NotFound(w, r)
	}
}

// controlStatus 返回 Agent 控制流可用状态。
func (s *Server) controlStatus(w http.ResponseWriter, r *http.Request, agentID string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_id":  agentID,
		"available": s.control.ControlAvailable(agentID),
	})
}

// controlExec 执行一次性命令。
func (s *Server) controlExec(w http.ResponseWriter, r *http.Request, agentID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Command        string `json:"command"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErrorStatus(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.control.ControlExec(r.Context(), agentID, req.Command, req.TimeoutSeconds)
	if err != nil {
		writeErrorStatus(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"output":    result.GetOutput(),
		"exit_code": result.GetExitCode(),
		"error":     result.GetError(),
	})
}

// controlFSRequest 是文件操作请求体。
type controlFSRequest struct {
	Op      string `json:"op"`
	Path    string `json:"path"`
	NewPath string `json:"new_path"`
	Data    string `json:"data"`
}

// controlFS 执行文件操作。
func (s *Server) controlFS(w http.ResponseWriter, r *http.Request, agentID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req controlFSRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 40<<20)).Decode(&req); err != nil {
		writeErrorStatus(w, http.StatusBadRequest, err)
		return
	}
	var data []byte
	if req.Data != "" {
		decoded, err := base64.StdEncoding.DecodeString(req.Data)
		if err != nil {
			writeErrorStatus(w, http.StatusBadRequest, errors.New("data 不是合法 base64"))
			return
		}
		data = decoded
	}
	result, err := s.control.ControlFS(r.Context(), agentID, req.Op, req.Path, req.NewPath, data)
	if err != nil {
		writeErrorStatus(w, http.StatusBadGateway, err)
		return
	}
	entries := make([]map[string]any, 0, len(result.GetEntries()))
	for _, entry := range result.GetEntries() {
		entries = append(entries, map[string]any{
			"name":    entry.GetName(),
			"path":    entry.GetPath(),
			"size":    entry.GetSize(),
			"mode":    entry.GetMode(),
			"modTime": entry.GetModTime(),
			"isDir":   entry.GetIsDir(),
		})
	}
	resp := map[string]any{
		"ok":      result.GetOk(),
		"error":   result.GetError(),
		"entries": entries,
	}
	if len(result.GetData()) > 0 {
		resp["data"] = base64.StdEncoding.EncodeToString(result.GetData())
	}
	writeJSON(w, http.StatusOK, resp)
}

// streamFrame 是终端双向流上的 NDJSON 帧。
type streamFrame struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	Cols      int    `json:"cols,omitempty"`
	Rows      int    `json:"rows,omitempty"`
	Data      string `json:"data,omitempty"`
	Pid       int32  `json:"pid,omitempty"`
	User      string `json:"user,omitempty"`
	Shell     string `json:"shell,omitempty"`
	ExitCode  int32  `json:"exit_code,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Message   string `json:"message,omitempty"`
}

// controlStream 在 webserver 与 Agent 控制流之间桥接一个终端会话。
//
// 使用 HTTP/1.1 全双工流：请求体为 webserver 下发的 NDJSON 帧，响应体为
// Agent 回传的 NDJSON 帧。握手后立即写响应头并 Flush，客户端即可双向收发。
func (s *Server) controlStream(w http.ResponseWriter, r *http.Request, agentID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if sessionID == "" {
		http.Error(w, "session_id is required", http.StatusBadRequest)
		return
	}
	send, recv, closeFn, err := s.control.OpenControlSession(agentID, sessionID)
	if err != nil {
		writeErrorStatus(w, http.StatusBadGateway, err)
		return
	}
	defer closeFn()
	// 无论从哪条路径退出，都通知 Agent 关闭该 pty 会话，避免残留 shell 进程。
	defer func() {
		_ = send(&collectorv1.ControlMessage{
			Payload: &collectorv1.ControlMessage_Close{Close: &collectorv1.ControlClose{SessionId: sessionID}},
		})
	}()

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	// HTTP/1.1 默认会在写响应前把未读请求体读完/丢弃，导致双向流无法同时收发；
	// 显式开启全双工，才能一边读 webserver 下发的帧一边把 Agent 回传帧写回响应。
	_ = http.NewResponseController(w).EnableFullDuplex()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// webserver -> Agent：读取请求体 NDJSON 帧并转换为控制消息。
	go func() {
		decoder := json.NewDecoder(r.Body)
		for {
			var frame streamFrame
			if decodeErr := decoder.Decode(&frame); decodeErr != nil {
				// 请求体结束（正常 EOF 或异常断开）：退出循环，由 defer 通知 Agent 关闭会话。
				return
			}
			var msg *collectorv1.ControlMessage
			switch frame.Type {
			case "open":
				cols := uint32(frame.Cols)
				rows := uint32(frame.Rows)
				if cols == 0 {
					cols = 80
				}
				if rows == 0 {
					rows = 24
				}
				msg = &collectorv1.ControlMessage{
					Payload: &collectorv1.ControlMessage_Open{Open: &collectorv1.ControlOpen{
						SessionId: sessionID, Shell: frame.Shell, Cols: cols, Rows: rows,
					}},
				}
			case "data":
				data, decodeErr := base64.StdEncoding.DecodeString(frame.Data)
				if decodeErr != nil {
					continue
				}
				msg = &collectorv1.ControlMessage{
					Payload: &collectorv1.ControlMessage_Data{Data: &collectorv1.ControlData{
						SessionId: sessionID, Data: data,
					}},
				}
			case "resize":
				msg = &collectorv1.ControlMessage{
					Payload: &collectorv1.ControlMessage_Resize{Resize: &collectorv1.ControlResize{
						SessionId: sessionID, Cols: uint32(frame.Cols), Rows: uint32(frame.Rows),
					}},
				}
			case "close":
				return
			}
			if msg == nil {
				continue
			}
			if sendErr := send(msg); sendErr != nil {
				return
			}
		}
	}()

	encoder := json.NewEncoder(w)
	writeFrame := func(frame streamFrame) bool {
		frame.SessionID = sessionID
		if err := encoder.Encode(frame); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	for {
		select {
		case <-r.Context().Done():
			// webserver 断开：退出并由 defer 通知 Agent 关闭 pty。
			return
		case msg, open := <-recv:
			if !open {
				_ = writeFrame(streamFrame{Type: "error", Message: "Agent 控制通道已断开"})
				return
			}
			switch payload := msg.GetPayload().(type) {
			case *collectorv1.ControlMessage_Opened:
				if !writeFrame(streamFrame{Type: "opened", Pid: payload.Opened.GetPid(), User: payload.Opened.GetUser(), Shell: payload.Opened.GetShell()}) {
					return
				}
			case *collectorv1.ControlMessage_Data:
				if !writeFrame(streamFrame{Type: "data", Data: base64.StdEncoding.EncodeToString(payload.Data.GetData())}) {
					return
				}
			case *collectorv1.ControlMessage_Exit:
				_ = writeFrame(streamFrame{Type: "exit", ExitCode: payload.Exit.GetExitCode(), Reason: payload.Exit.GetReason()})
				return
			case *collectorv1.ControlMessage_Error:
				_ = writeFrame(streamFrame{Type: "error", Message: payload.Error.GetMessage()})
				return
			default:
				// 非终端消息忽略。
			}
		}
	}
}
