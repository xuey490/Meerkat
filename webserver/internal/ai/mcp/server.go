// Package mcp 把平台的 AI 工具集发布为 Model Context Protocol 服务器
// （Streamable HTTP 传输），供 Claude Code、Codex、Cursor 等外部客户端调用。
//
// 传输层移植自 Motty（https://github.com/t8y2/motty，Apache-2.0）的手写
// JSON-RPC 2.0 实现：单端点、Bearer Token、会话表、批次、协议版本协商。
// 与 Motty 的差异：本包不感知门控——宿主通过 Catalog 提供当前发布的工具清单，
// 通过 Dispatch 执行工具调用（分级授权与 L3 护栏在宿主侧完成）。
package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Path 是 MCP 端点的挂载路径。
const Path = "/mcp"

// MinTokenLen 是可接受的 Bearer Token 最短长度。
const MinTokenLen = 24

// 默认值。
const (
	// DefaultMaxBody 请求体上限，默认 1 MiB。
	DefaultMaxBody int64 = 1 << 20
	// DefaultCallTimeout 单次 tools/call 上限，默认 5 分钟。
	DefaultCallTimeout = 5 * time.Minute
	// maxBatch 一个批次允许的消息数上限。
	maxBatch = 16
	// maxSessions 会话表容量上限（会话只保存 id 与最近使用序号，无保留输出）。
	maxSessions = 128
)

// supportedVersions 是本服务支持的协议版本（新→旧）。
var supportedVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// JSON-RPC 错误码。
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	// codeSessionNotFound 是服务端自定义码（保留区）。会话过期/未知时
	// HTTP 404 与此码配对，客户端据此区分「会话过期」与「地址错误」。
	codeSessionNotFound = -32001
)

// defaultInstructions 是 initialize 响应里的使用说明。
const defaultInstructions = "Meerkat 运维平台的 MCP 工具集：查询纳管主机、时序指标、告警与安全态势。"

// CatalogEntry 是发布给外部客户端的一个工具条目。
type CatalogEntry struct {
	// Name 工具名（含 mcp__ 前缀的本地命名）。
	Name string
	// Description 说明。
	Description string
	// InputSchema JSON Schema；空值按 {"type":"object"} 处理。
	InputSchema json.RawMessage
	// ReadOnly 只读标记（写入 annotations.readOnlyHint）。
	ReadOnly bool
}

// ImageContent 是工具结果里的图片项（Data 为原始字节，编码由 Server 负责）。
type ImageContent struct {
	// Data 图片二进制内容。
	Data []byte
	// MediaType MIME 类型（如 image/png）。
	MediaType string
}

// ToolResult 是一次工具调用的完整结果（文本 + 可选图片 + 可选结构化内容）。
type ToolResult struct {
	// Text 给模型/客户端看的文本结果。
	Text string
	// IsError 是否执行失败（业务失败也通过此标记返回）。
	IsError bool
	// Images 附带图片（如截图类工具）。
	Images []ImageContent
	// Structured 结构化结果 JSON（可选；为空时不输出 structuredContent）。
	Structured json.RawMessage
}

// RequestMeta 是从 HTTP 请求提取并放入上下文的调用元数据（审计用）。
type RequestMeta struct {
	// SessionID 客户端 Mcp-Session-Id。
	SessionID string
	// ClientIP 来源 IP（RemoteAddr 的主机部分）。
	ClientIP string
	// UserAgent 客户端 User-Agent。
	UserAgent string
}

type requestMetaKey struct{}

// WithRequestMeta 把请求元数据放入上下文。
func WithRequestMeta(ctx context.Context, meta RequestMeta) context.Context {
	return context.WithValue(ctx, requestMetaKey{}, meta)
}

// RequestMetaFromContext 从上下文读取请求元数据；缺失时返回零值。
func RequestMetaFromContext(ctx context.Context) RequestMeta {
	meta, _ := ctx.Value(requestMetaKey{}).(RequestMeta)
	return meta
}

// Config 配置一个 Server。
type Config struct {
	// Token 是客户端必须出示的 Bearer Token（≥24 字符可打印 ASCII）。
	Token string
	// Catalog 返回当前应发布的工具清单（每次 tools/list 实时取，配置变更即时生效）。
	Catalog func() []CatalogEntry
	// Dispatch 执行一次工具调用，返回文本、图片与可选结构化结果。
	// 分级授权、L3 护栏与审计都在宿主的 Dispatch 里完成。
	Dispatch func(ctx context.Context, name string, args json.RawMessage) ToolResult
	// RequestGuard 在鉴权之前检查请求来源（Host / Origin 防护）；返回空串放行，
	// 非空为 403 拒绝原因。为 nil 时不检查。
	RequestGuard func(r *http.Request) string
	// OnToolRejected 在 tools/call 因工具未发布/未知被协议层拒绝时回调（审计用）。
	OnToolRejected func(ctx context.Context, name, reason string)
	// ServerName 与 Version 出现在 initialize 响应里。
	ServerName, Version string
	// Instructions 是 initialize 响应里的使用说明；空串用默认值。
	Instructions string
	// MaxBody 请求体上限；默认 1 MiB。
	MaxBody int64
	// CallTimeout 单次 tools/call 上限；默认 5 分钟。
	CallTimeout time.Duration
}

// Server 是 MCP HTTP 处理器。
type Server struct {
	tokenHash [sha256.Size]byte
	catalog   func() []CatalogEntry
	dispatch  func(context.Context, string, json.RawMessage) ToolResult
	guard     func(r *http.Request) string
	reject    func(context.Context, string, string)
	name, ver string
	guidance  string
	maxBody   int64
	timeout   time.Duration

	// initialized 标记客户端已发 notifications/initialized（协议要求先初始化再调工具）。
	initialized atomic.Bool
	// base 是服务生命周期上下文：Close 取消所有在途调用。
	base   context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	sessions map[string]uint64 // 会话 id -> 最近使用序号
	seq      uint64
}

// New 校验配置并构建 Server。
func New(cfg Config) (*Server, error) {
	if len(cfg.Token) < MinTokenLen {
		return nil, fmt.Errorf("mcp: token 必须不少于 %d 个字符", MinTokenLen)
	}
	for i := 0; i < len(cfg.Token); i++ {
		if c := cfg.Token[i]; c <= ' ' || c >= 0x7f {
			return nil, errors.New("mcp: token 必须为不含空格的可打印 ASCII")
		}
	}
	if cfg.Catalog == nil || cfg.Dispatch == nil {
		return nil, errors.New("mcp: Catalog 与 Dispatch 必须提供")
	}
	s := &Server{
		tokenHash: sha256.Sum256([]byte(cfg.Token)),
		catalog:   cfg.Catalog,
		dispatch:  cfg.Dispatch,
		guard:     cfg.RequestGuard,
		reject:    cfg.OnToolRejected,
		name:      cfg.ServerName,
		ver:       cfg.Version,
		maxBody:   cfg.MaxBody,
		timeout:   cfg.CallTimeout,
		sessions:  make(map[string]uint64),
	}
	s.guidance = cfg.Instructions
	if s.guidance == "" {
		s.guidance = defaultInstructions
	}
	if s.name == "" {
		s.name = "meerkat"
	}
	if s.ver == "" {
		s.ver = "1"
	}
	if s.maxBody <= 0 {
		s.maxBody = DefaultMaxBody
	}
	if s.timeout <= 0 {
		s.timeout = DefaultCallTimeout
	}
	s.base, s.cancel = context.WithCancel(context.Background())
	return s, nil
}

// GenerateToken 返回 32 字节 base64url 随机令牌。
func GenerateToken() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("mcp: 无可用随机源: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// Close 取消全部在途调用（应用退出时调用）。
func (s *Server) Close() {
	if s.cancel != nil {
		s.cancel()
	}
}

// Handler 返回 HTTP 处理器（挂到 Gin 引擎的 /mcp 路径）。
func (s *Server) Handler() http.Handler { return http.HandlerFunc(s.serveHTTP) }

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != Path {
		http.NotFound(w, r)
		return
	}
	// Host / Origin 防护在鉴权之前：阻止浏览器跨站请求与 DNS rebinding。
	if s.guard != nil {
		if reason := s.guard(r); reason != "" {
			http.Error(w, "forbidden: "+reason, http.StatusForbidden)
			return
		}
	}
	// 鉴权在前：端点暴露在面板端口上，只认 Bearer Token（不走面板 JWT）。
	if !s.authorized(r.Header.Get("Authorization")) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="meerkat-mcp"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodDelete {
		// 会话终止：尽力而为地移除会话。
		if id := r.Header.Get("Mcp-Session-Id"); id != "" {
			s.mu.Lock()
			delete(s.sessions, id)
			s.mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
		return
	}
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !supported(v) {
		http.Error(w, "unsupported MCP-Protocol-Version", http.StatusBadRequest)
		return
	}
	if r.ContentLength > s.maxBody {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.maxBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "cannot read request body", http.StatusBadRequest)
		}
		return
	}
	ctx := r.Context()
	sessionID := r.Header.Get("Mcp-Session-Id")
	if sessionID != "" {
		// 会话没有空闲过期：id 不是凭据（每个请求都带 Token），只用于会话归属。
		// 未知会话按协议回 404 + 自定义码，客户端会自动开新会话。
		s.mu.Lock()
		_, ok := s.sessions[sessionID]
		if ok {
			s.seq++
			s.sessions[sessionID] = s.seq
		}
		s.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(errorResponse(nil, codeSessionNotFound, "Session not found"))
			return
		}
	} else {
		var request rpcRequest
		if json.Unmarshal(body, &request) == nil && request.JSONRPC == "2.0" && request.Method == "initialize" && len(request.ID) > 0 && validID(request.ID) {
			var random [24]byte
			if _, err := rand.Read(random[:]); err != nil {
				http.Error(w, "cannot create MCP session", http.StatusInternalServerError)
				return
			}
			id := base64.RawURLEncoding.EncodeToString(random[:])
			s.mu.Lock()
			s.addSession(id)
			s.mu.Unlock()
			sessionID = id
			w.Header().Set("Mcp-Session-Id", id)
		}
	}
	ctx = WithRequestMeta(ctx, RequestMeta{
		SessionID: sessionID,
		ClientIP:  remoteIP(r.RemoteAddr),
		UserAgent: r.UserAgent(),
	})
	out := s.handleBody(ctx, body)
	// 客户端已放弃的请求无人应答；服务自身取消（Close）时仍要回包，空 200
	// 且无 Content-Type 会被客户端当传输错误。
	if r.Context().Err() != nil && s.base.Err() == nil {
		return
	}
	if out == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

// addSession 记录新会话；表满时淘汰最久未使用的会话。调用方持有 s.mu。
func (s *Server) addSession(id string) {
	if len(s.sessions) >= maxSessions {
		var oldestID string
		var oldest uint64
		for key, used := range s.sessions {
			if oldestID == "" || used < oldest {
				oldestID, oldest = key, used
			}
		}
		delete(s.sessions, oldestID)
	}
	s.seq++
	s.sessions[id] = s.seq
}

// authorized 以常量时间比较 Bearer Token；两侧先哈希，连长度都不泄露。
func (s *Server) authorized(header string) bool {
	const prefix = "bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return false
	}
	got := sha256.Sum256([]byte(strings.TrimSpace(header[len(prefix):])))
	return subtle.ConstantTimeCompare(got[:], s.tokenHash[:]) == 1
}

func supported(v string) bool {
	for _, s := range supportedVersions {
		if s == v {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// JSON-RPC
// ---------------------------------------------------------------------------

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

var nullID = json.RawMessage("null")

func errorResponse(id json.RawMessage, code int, msg string) []byte {
	if len(id) == 0 {
		id = nullID
	}
	b, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg}})
	return b
}

func resultResponse(id json.RawMessage, result json.RawMessage) []byte {
	b, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
	return b
}

// handleBody 处理一个 POST 体：单条消息或批次；返回 nil 表示无响应（202）。
func (s *Server) handleBody(ctx context.Context, body []byte) []byte {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return errorResponse(nil, codeParse, "empty body")
	}
	if trimmed[0] != '[' {
		return s.handleMessage(ctx, []byte(trimmed))
	}
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		return errorResponse(nil, codeParse, "parse error")
	}
	if len(items) == 0 || len(items) > maxBatch {
		return errorResponse(nil, codeInvalidRequest, fmt.Sprintf("a batch holds 1 to %d messages", maxBatch))
	}
	var out []byte
	n := 0
	for _, item := range items {
		resp := s.handleMessage(ctx, item)
		if resp == nil {
			continue
		}
		if n == 0 {
			out = append(out, '[')
		} else {
			out = append(out, ',')
		}
		out = append(out, resp...)
		n++
	}
	if n == 0 {
		return nil
	}
	return append(out, ']')
}

func (s *Server) handleMessage(ctx context.Context, raw []byte) []byte {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		var syn *json.SyntaxError
		if errors.As(err, &syn) || len(raw) == 0 {
			return errorResponse(nil, codeParse, "parse error")
		}
		return errorResponse(nil, codeInvalidRequest, "invalid request")
	}
	hasID := len(req.ID) > 0
	if hasID && !validID(req.ID) {
		return errorResponse(nil, codeInvalidRequest, "id must be a string or a number")
	}
	// 客户端对我们从未发出的请求的响应：忽略。
	if req.Method == "" && (len(req.Result) > 0 || len(req.Error) > 0) {
		return nil
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return errorResponse(req.ID, codeInvalidRequest, "invalid request")
	}
	if !hasID {
		if req.Method == "notifications/initialized" {
			s.initialized.Store(true)
		}
		return nil // 通知：传输层确认，永不回答
	}
	if req.Method != "initialize" && req.Method != "ping" {
		// 客户端只有在初始化后才发其他请求；部分客户端并发发送，
		// initialized 通知可能晚到，这里宽松放行。
		s.initialized.Store(true)
	}
	switch req.Method {
	case "initialize":
		return resultResponse(req.ID, s.initialize(req.Params))
	case "ping":
		return resultResponse(req.ID, json.RawMessage(`{}`))
	case "tools/list":
		return resultResponse(req.ID, s.toolsList())
	case "tools/call":
		result, perr := s.callTool(ctx, req.Params)
		if perr != nil {
			return errorResponse(req.ID, perr.Code, perr.Message)
		}
		return resultResponse(req.ID, result)
	}
	return errorResponse(req.ID, codeMethodNotFound, "method not found: "+req.Method)
}

func validID(id json.RawMessage) bool {
	switch id[0] {
	case '"', '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return true
	}
	return false
}

// initialize 协商协议版本并返回服务端能力。
func (s *Server) initialize(params json.RawMessage) json.RawMessage {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	version := supportedVersions[0]
	if supported(p.ProtocolVersion) {
		version = p.ProtocolVersion
	}
	b, _ := json.Marshal(struct {
		ProtocolVersion string         `json:"protocolVersion"`
		Capabilities    map[string]any `json:"capabilities"`
		ServerInfo      map[string]any `json:"serverInfo"`
		Instructions    string         `json:"instructions"`
	}{
		ProtocolVersion: version,
		Capabilities:    map[string]any{"tools": map[string]any{}},
		ServerInfo:      map[string]any{"name": s.name, "version": s.ver},
		Instructions:    s.guidance,
	})
	return b
}

// toolsList 组装 tools/list 响应（实时取宿主目录，配置变更即时生效）。
func (s *Server) toolsList() json.RawMessage {
	type annotations struct {
		ReadOnlyHint    bool  `json:"readOnlyHint"`
		DestructiveHint *bool `json:"destructiveHint,omitempty"`
	}
	type entry struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		InputSchema json.RawMessage `json:"inputSchema"`
		Annotations annotations     `json:"annotations"`
	}
	yes, no := true, false
	specs := s.catalog()
	list := make([]entry, 0, len(specs))
	for _, sp := range specs {
		a := annotations{ReadOnlyHint: sp.ReadOnly, DestructiveHint: &yes}
		if sp.ReadOnly {
			a.DestructiveHint = &no
		}
		// inputSchema 必须是 JSON Schema 对象；空 schema 序列化成 null 会被严格客户端整单拒绝。
		schema := sp.InputSchema
		if len(schema) == 0 || string(schema) == "null" {
			schema = json.RawMessage(`{"type":"object"}`)
		}
		list = append(list, entry{sp.Name, sp.Description, schema, a})
	}
	b, _ := json.Marshal(struct {
		Tools []entry `json:"tools"`
	}{list})
	return b
}

// callResult 是 tools/call 的响应体，支持文本、图片与结构化内容。
type callResult struct {
	Content           []textContent   `json:"content"`
	IsError           bool            `json:"isError"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
}

// textContent 是工具结果的一项（文本或 base64 图片）。
type textContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// MarshalJSON 按类型只输出自身字段：文本项即使为空也保留 text；图片项输出 data/mimeType。
func (c textContent) MarshalJSON() ([]byte, error) {
	if c.Type == "image" {
		return json.Marshal(struct {
			Type     string `json:"type"`
			Data     string `json:"data"`
			MimeType string `json:"mimeType"`
		}{c.Type, c.Data, c.MimeType})
	}
	return json.Marshal(struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{c.Type, c.Text})
}

// callTool 执行一次 tools/call。只有请求格式问题才是协议错误；
// 工具自身的行为（含被策略拒绝）都体现在结果的 isError 里。
func (s *Server) callTool(ctx context.Context, params json.RawMessage) (json.RawMessage, *rpcError) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if len(params) == 0 || json.Unmarshal(params, &p) != nil {
		return nil, &rpcError{codeInvalidParams, "params must be an object with name and arguments"}
	}
	if p.Name == "" {
		return nil, &rpcError{codeInvalidParams, "name is required"}
	}
	allowed := false
	for _, e := range s.catalog() {
		if e.Name == p.Name {
			allowed = true
			break
		}
	}
	if !allowed {
		reason := "unknown tool: " + p.Name
		if s.reject != nil {
			s.reject(ctx, p.Name, reason)
		}
		return nil, &rpcError{codeInvalidParams, reason}
	}
	args := strings.TrimSpace(string(p.Arguments))
	if args != "" && args != "null" && args[0] != '{' {
		return nil, &rpcError{codeInvalidParams, "arguments must be an object"}
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	// Close 取消一切在途调用（含纯 Handler 方式提供的服务）。
	defer context.AfterFunc(s.base, cancel)()

	type callOutcome struct {
		result ToolResult
	}
	done := make(chan callOutcome, 1)
	go func() {
		defer func() {
			if recover() != nil {
				done <- callOutcome{result: ToolResult{Text: "internal error while running the tool", IsError: true}}
			}
		}()
		done <- callOutcome{result: s.dispatch(ctx, p.Name, json.RawMessage(args))}
	}()
	select {
	case res := <-done:
		content := []textContent{{Type: "text", Text: res.result.Text}}
		for _, img := range res.result.Images {
			content = append(content, textContent{
				Type:     "image",
				Data:     base64.StdEncoding.EncodeToString(img.Data),
				MimeType: img.MediaType,
			})
		}
		encoded, err := json.Marshal(callResult{
			Content:           content,
			IsError:           res.result.IsError,
			StructuredContent: res.result.Structured,
		})
		if err != nil {
			return toolResultJSON("cannot encode tool result: " + err.Error()), nil
		}
		return encoded, nil
	case <-ctx.Done():
		// 后端协程在 ctx 取消后自行结束，不会阻塞在 done 上。
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return toolResultJSON(fmt.Sprintf("the tool call timed out after %s", s.timeout)), nil
		}
		return toolResultJSON("the tool call was cancelled"), nil
	}
}

// toolResultJSON 组装一个纯文本错误工具结果。
func toolResultJSON(text string) json.RawMessage {
	b, _ := json.Marshal(callResult{Content: []textContent{{Type: "text", Text: text}}, IsError: true})
	return b
}

// remoteIP 从 RemoteAddr（host:port 或裸 IP）提取来源 IP。
func remoteIP(remoteAddr string) string {
	if remoteAddr == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}
