package remote

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// AgentControlClient 是 webserver 访问 Collector 主机控制桥接接口的客户端。
//
// 路由策略：主机存在启用的 SSH 配置时优先 SSH；没有 SSH 配置时才使用本客户端
// 经 Collector 控制通道访问 Agent 本机 pty / exec / fs。
type AgentControlClient struct {
	// baseURL Collector 管理 HTTPS 基地址（不含末尾斜杠）。
	baseURL string
	// token 管理 API 访问令牌（X-Collector-Token）；空串表示不带。
	token string
	// timeout 普通请求超时。
	timeout time.Duration
	// client 普通 JSON 请求客户端。
	client *http.Client
	// execClient 命令请求仅由请求上下文限时，不继承普通请求的响应头/总超时。
	execClient *http.Client
	// streamClient 长连接双向流客户端（无总超时，仅限制响应头等待）。
	streamClient *http.Client
}

// NewAgentControlClient 创建 Collector 主机控制客户端；adminURL 为空时返回 nil。
//
// 参数 Parameters:
//   - adminURL (string): Collector 管理 HTTPS 基地址。
//   - insecureTLS (bool): 是否跳过自签证书校验（仅限中心内网）。
//   - timeoutSeconds (int): 普通请求超时（秒）；<=0 默认 10。
//   - token (string): Collector admin_token；空串表示不带令牌。
//
// 返回 Returns:
//   - (*AgentControlClient): 客户端实例；adminURL 为空时返回 nil。
func NewAgentControlClient(adminURL string, insecureTLS bool, timeoutSeconds int, token string) *AgentControlClient {
	if strings.TrimSpace(adminURL) == "" {
		return nil
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 10
	}
	tlsConfig := &tls.Config{InsecureSkipVerify: insecureTLS} //nolint:gosec // 仅限中心到内网 Collector 的自签证书场景
	transport := &http.Transport{
		TLSClientConfig:       tlsConfig,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	execTransport := transport.Clone()
	execTransport.ResponseHeaderTimeout = 0
	return &AgentControlClient{
		baseURL:      strings.TrimRight(adminURL, "/"),
		token:        strings.TrimSpace(token),
		timeout:      time.Duration(timeoutSeconds) * time.Second,
		client:       &http.Client{Timeout: time.Duration(timeoutSeconds) * time.Second, Transport: transport},
		execClient:   &http.Client{Transport: execTransport},
		streamClient: &http.Client{Transport: transport},
	}
}

// Available 查询指定 Agent 的主机控制通道是否在线。
//
// 参数 Parameters:
//   - ctx (context.Context): 请求上下文。
//   - agentID (string): Agent 标识。
//
// 返回 Returns:
//   - available (bool): 控制流在线返回 true。
//   - err (error): 请求失败或 Collector 返回非 2xx 时返回非 nil。
func (c *AgentControlClient) Available(ctx context.Context, agentID string) (bool, error) {
	var resp struct {
		Available bool `json:"available"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/agents/"+url.PathEscape(agentID)+"/control/status", nil, &resp); err != nil {
		return false, err
	}
	return resp.Available, nil
}

// DeleteAgent 通知 Collector 清理该主机在采集侧的状态（agents / 告警 / 探针状态等）。
//
// 删除服务器时调用：webserver 已清掉数据库里的全部关联数据，这里让 Collector 侧也
// 同步丢弃自己的登记，避免残留内存/表记录。
//
// 参数 Parameters:
//   - ctx (context.Context): 请求上下文。
//   - agentID (string): Agent 标识。
//
// 返回 Returns:
//   - err (error): 控制通道不可用或 Collector 返回非 2xx 时返回非 nil。
func (c *AgentControlClient) DeleteAgent(ctx context.Context, agentID string) error {
	if c == nil {
		return fmt.Errorf("未配置 Collector 管理地址，无法清理采集侧状态")
	}
	return c.doJSON(ctx, http.MethodDelete, "/api/v1/agents/"+url.PathEscape(agentID), nil, nil)
}

// ExecResult 是一次性命令执行结果。
type ExecResult struct {
	// Output 合并后的 stdout + stderr。
	Output string `json:"output"`
	// ExitCode 命令退出码。
	ExitCode int `json:"exit_code"`
	// Error 执行异常（超时/启动失败等），非零退出不填此字段。
	Error string `json:"error"`
}

// Exec 通过 Collector 控制通道在目标 Agent 本机执行一条非交互命令。
//
// 参数 Parameters:
//   - ctx (context.Context): 请求上下文。
//   - agentID (string): Agent 标识。
//   - command (string): shell 命令行。
//   - timeout (time.Duration): 目标机执行超时；<=0 默认 15 秒，限制在 1..600 秒。
//
// 返回 Returns:
//   - result (*ExecResult): 执行结果。
//   - err (error): 控制通道不可用、请求失败或 Collector 返回非 2xx 时返回非 nil。
func (c *AgentControlClient) Exec(ctx context.Context, agentID, command string, timeout time.Duration) (*ExecResult, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	seconds := int(timeout / time.Second)
	if seconds <= 0 {
		seconds = 1
	}
	if seconds > 600 {
		seconds = 600
	}
	reqBody := map[string]any{"command": command, "timeout_seconds": seconds}
	var resp ExecResult
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second+8*time.Second)
	defer cancel()
	if err := c.doJSONWithClient(reqCtx, c.execClient, 8<<20, http.MethodPost, "/api/v1/agents/"+url.PathEscape(agentID)+"/control/exec", reqBody, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// FSResult 是一次 Agent 文件操作的结果。
type FSResult struct {
	// Ok 操作是否成功。
	Ok bool `json:"ok"`
	// Error 失败原因（Ok=false 时）。
	Error string `json:"error"`
	// Entries 目录列表（list 操作）。
	Entries []SftpFileInfo `json:"entries"`
	// Data 文件内容（read 操作）。
	Data []byte `json:"-"`
}

// FS 通过 Collector 控制通道在目标 Agent 本机执行文件操作。
//
// 参数 Parameters:
//   - ctx (context.Context): 请求上下文。
//   - agentID (string): Agent 标识。
//   - op (string): list / read / write / rename / remove。
//   - path (string): 目标路径。
//   - newPath (string): 新路径（仅 rename）。
//   - data ([]byte): 写入内容（仅 write）。
//
// 返回 Returns:
//   - result (*FSResult): 操作结果（含 Ok/Error 业务状态）。
//   - err (error): 控制通道不可用或 HTTP 请求失败时返回非 nil。
func (c *AgentControlClient) FS(ctx context.Context, agentID, op, path, newPath string, data []byte) (*FSResult, error) {
	reqBody := map[string]any{"op": op, "path": path, "new_path": newPath}
	if len(data) > 0 {
		reqBody["data"] = base64.StdEncoding.EncodeToString(data)
	}
	var wire struct {
		Ok      bool           `json:"ok"`
		Error   string         `json:"error"`
		Entries []SftpFileInfo `json:"entries"`
		Data    string         `json:"data"`
	}
	timeout := 30 * time.Second
	if op == "read" || op == "write" {
		timeout = 100 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := c.doJSON(reqCtx, http.MethodPost, "/api/v1/agents/"+url.PathEscape(agentID)+"/control/fs", reqBody, &wire); err != nil {
		return nil, err
	}
	result := &FSResult{Ok: wire.Ok, Error: wire.Error, Entries: wire.Entries}
	if wire.Data != "" {
		decoded, err := base64.StdEncoding.DecodeString(wire.Data)
		if err != nil {
			return nil, fmt.Errorf("解析 Agent 文件内容失败: %w", err)
		}
		result.Data = decoded
	}
	return result, nil
}

// doJSON 发送 JSON 请求并解析 JSON 响应。
func (c *AgentControlClient) doJSON(ctx context.Context, method, path string, requestBody any, out any) error {
	return c.doJSONWithClient(ctx, c.client, 1<<20, method, path, requestBody, out)
}

// doJSONWithClient 使用指定客户端与响应字节上限；超限显式报错，绝不解析截断的 JSON。
func (c *AgentControlClient) doJSONWithClient(ctx context.Context, client *http.Client, limit int64, method, path string, requestBody any, out any) error {
	var body io.Reader
	if requestBody != nil {
		raw, err := json.Marshal(requestBody)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	if requestBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("X-Collector-Token", c.token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("请求 Collector 主机控制接口失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > limit {
		return fmt.Errorf("Collector response too large: exceeds %d bytes", limit)
	}
	if resp.StatusCode >= 300 {
		message := strings.TrimSpace(string(raw))
		if message == "" {
			message = resp.Status
		}
		return fmt.Errorf("Collector 主机控制接口返回 HTTP %d: %s", resp.StatusCode, message)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("解析 Collector 响应失败: %w", err)
		}
	}
	return nil
}

// AgentStreamFrame 是终端控制流上的 NDJSON 帧（与 Collector 桥接协议一致）。
type AgentStreamFrame struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id,omitempty"`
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

// AgentStream 是一条 webserver ↔ Collector ↔ Agent 的终端双向流。
type AgentStream struct {
	// pw 请求体管道写端（发送帧）。
	pw *io.PipeWriter
	// resp HTTP 响应（读取回传帧）。
	resp *http.Response
	// cancel 取消流上下文。
	cancel context.CancelFunc
	// encMu 保护 enc 并发写。
	encMu sync.Mutex
	// enc 帧编码器。
	enc *json.Encoder
	// frames 回传帧通道；流结束时关闭。
	frames chan AgentStreamFrame
	// done 读协程结束信号。
	done chan struct{}
}

// OpenStream 建立一条终端控制流。
//
// 参数 Parameters:
//   - parent (context.Context): 上层上下文；取消时关闭流。
//   - agentID (string): 目标 Agent 标识。
//   - sessionID (string): 终端会话标识（同一 Agent 控制流内唯一）。
//
// 返回 Returns:
//   - stream (*AgentStream): 已建立的双向流。
//   - err (error): Collector 不可达、控制通道离线或返回非 2xx 时返回非 nil。
func (c *AgentControlClient) OpenStream(parent context.Context, agentID, sessionID string) (*AgentStream, error) {
	if c == nil {
		return nil, fmt.Errorf("未配置 Collector 管理地址，无法建立 Agent 控制流")
	}
	pr, pw := io.Pipe()
	ctx, cancel := context.WithCancel(parent)
	endpoint := c.baseURL + "/api/v1/agents/" + url.PathEscape(agentID) +
		"/control/stream?session_id=" + url.QueryEscape(sessionID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pr)
	if err != nil {
		cancel()
		_ = pw.Close()
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-ndjson")
	if c.token != "" {
		req.Header.Set("X-Collector-Token", c.token)
	}
	resp, err := c.streamClient.Do(req)
	if err != nil {
		cancel()
		_ = pw.Close()
		return nil, fmt.Errorf("连接 Collector 控制桥接失败: %w", err)
	}
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		cancel()
		_ = pw.Close()
		return nil, fmt.Errorf("Collector 控制桥接返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	stream := &AgentStream{
		pw:     pw,
		resp:   resp,
		cancel: cancel,
		enc:    json.NewEncoder(pw),
		frames: make(chan AgentStreamFrame, 128),
		done:   make(chan struct{}),
	}
	go func() {
		defer close(stream.done)
		defer close(stream.frames)
		defer resp.Body.Close()
		decoder := json.NewDecoder(resp.Body)
		for {
			var frame AgentStreamFrame
			if decodeErr := decoder.Decode(&frame); decodeErr != nil {
				return
			}
			select {
			case stream.frames <- frame:
			case <-ctx.Done():
				return
			}
		}
	}()
	return stream, nil
}

// Send 发送一帧到 Collector。
//
// 参数 Parameters:
//   - frame (AgentStreamFrame): 待发送帧。
//
// 返回 Returns:
//   - err (error): 流已关闭或写入失败时返回非 nil。
func (s *AgentStream) Send(frame AgentStreamFrame) error {
	if s == nil {
		return fmt.Errorf("控制流未建立")
	}
	s.encMu.Lock()
	defer s.encMu.Unlock()
	return s.enc.Encode(frame)
}

// Frames 返回回传帧通道；流结束时通道关闭。
func (s *AgentStream) Frames() <-chan AgentStreamFrame { return s.frames }

// Close 关闭双向流（取消请求上下文并关闭管道）。
func (s *AgentStream) Close() {
	if s == nil {
		return
	}
	s.cancel()
	_ = s.pw.Close()
	if s.resp != nil {
		_ = s.resp.Body.Close()
	}
	<-s.done
}
