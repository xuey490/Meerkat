package ai

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/internal/remote"
)

// MCP 客户端的协议与默认值。
const (
	// mcpProtocolVersion 客户端声明支持的协议版本。
	mcpProtocolVersion = "2025-06-18"
	// mcpDefaultTimeout 单次请求默认超时。
	mcpDefaultTimeout = 30 * time.Second
	// MCPToolPrefix 外部工具在注册表中的命名前缀：mcp__<服务>__<工具>。
	MCPToolPrefix = "mcp__"
	// mcpReconcileInterval 外部服务连接的对账周期（配置变更无需重启）。
	mcpReconcileInterval = 2 * time.Minute
)

// mcpNameSaner 把服务名/工具名清洗成 [A-Za-z0-9_-]，避免拼出的工具名不可调用。
var mcpNameSaner = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// MCPServer 对应 sa_ai_mcp_servers 表：一个外部 MCP 服务（Streamable HTTP）。
//
// 自定义请求头可能携带 Bearer 令牌，落库前用与服务商 API Key 同源的
// AES-256-GCM 加密（HeadersCipher），明文只存在于表单输入与运行期工作副本
// （HeadersJSON），永不落库、永不回传前端。
type MCPServer struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// Name 展示名（唯一；工具命名前缀用它）。
	Name string `gorm:"column:name;size:64;not null;uniqueIndex" json:"name"`
	// URL Streamable HTTP 端点地址。
	URL string `gorm:"column:url;size:512;not null" json:"url"`
	// HeadersJSON 明文自定义请求头（JSON 数组文本）。仅作为表单输入与解密后的
	// 运行期工作副本；gorm:"-" 不落库，json:"-" 永不出后端。
	HeadersJSON string `gorm:"-" json:"-"`
	// HeadersCipher 请求头密文（base64(nonce||ct)）。
	HeadersCipher string `gorm:"column:headers_cipher;type:text" json:"-"`
	// HasHeaders 是否已配置自定义请求头。
	HasHeaders bool `gorm:"column:has_headers;not null;default:false" json:"hasHeaders"`
	// TimeoutSeconds 单次请求超时（秒）；0 按 30 秒处理。
	TimeoutSeconds int `gorm:"column:timeout_seconds;not null;default:30" json:"timeoutSeconds"`
	// Enabled 是否启用。
	Enabled bool `gorm:"column:enabled;not null;default:true" json:"enabled"`
	// Remark 备注。
	Remark string `gorm:"column:remark;size:500;not null;default:''" json:"remark"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:update_time" json:"updatedAt"`
}

// TableName 返回 sa_ai_mcp_servers 表名。
func (MCPServer) TableName() string { return "sa_ai_mcp_servers" }

// ValidateMCPServer 校验外部 MCP 服务表单，返回用户可读错误（空串表示通过）。
// row.HeadersJSON 为明文表单输入；空串表示未配置请求头。
func ValidateMCPServer(row *MCPServer) string {
	switch {
	case strings.TrimSpace(row.Name) == "":
		return "服务名称不能为空"
	case !strings.HasPrefix(row.URL, "http://") && !strings.HasPrefix(row.URL, "https://"):
		return "URL 必须以 http:// 或 https:// 开头"
	case row.TimeoutSeconds < 0 || row.TimeoutSeconds > 600:
		return "超时范围 0-600 秒（0 表示默认 30 秒）"
	}
	if strings.TrimSpace(row.HeadersJSON) != "" {
		if _, err := parseMCPHeaders(row.HeadersJSON); err != nil {
			return "请求头 JSON 不合法: " + err.Error()
		}
	}
	return ""
}

// mcpHeader 是一条自定义请求头。
type mcpHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// parseMCPHeaders 解析并校验请求头 JSON 数组。
func parseMCPHeaders(raw string) ([]mcpHeader, error) {
	var hs []mcpHeader
	if err := json.Unmarshal([]byte(raw), &hs); err != nil {
		return nil, err
	}
	for _, h := range hs {
		if strings.TrimSpace(h.Name) == "" {
			return nil, errors.New("请求头 name 不能为空")
		}
	}
	return hs, nil
}

// ---------------------------------------------------------------------------
// JSON-RPC 消息
// ---------------------------------------------------------------------------

// mcpRPCRequest 是一条 JSON-RPC 2.0 请求。
type mcpRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// mcpRPCResponse 是一条 JSON-RPC 2.0 响应。
type mcpRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// mcpToolDef 是 tools/list 返回的一个远程工具定义。
type mcpToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations *struct {
		ReadOnlyHint bool `json:"readOnlyHint"`
	} `json:"annotations,omitempty"`
}

// ---------------------------------------------------------------------------
// mcpSession：与一个外部 MCP 服务的会话
// ---------------------------------------------------------------------------

// mcpSession 是一条已握手的 Streamable HTTP 会话。
type mcpSession struct {
	cfg       MCPServer
	endpoint  string
	client    *http.Client
	sessionID string
	nextID    int64
	mu        sync.Mutex
}

// newMCPSession 建立 SSE 握手：initialize → Mcp-Session-Id → notifications/initialized。
func newMCPSession(ctx context.Context, cfg MCPServer) (*mcpSession, error) {
	timeout := mcpDefaultTimeout
	if cfg.TimeoutSeconds > 0 {
		timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
	}
	s := &mcpSession{
		cfg:      cfg,
		endpoint: cfg.URL,
		client:   &http.Client{Timeout: timeout},
	}
	initParams, _ := json.Marshal(map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "meerkat-webserver", "version": "1"},
	})
	var result json.RawMessage
	if _, err := s.request(ctx, "initialize", initParams, &result, true); err != nil {
		return nil, fmt.Errorf("initialize 失败: %w", err)
	}
	// 通知无 ID：服务端以 202 接收，失败不影响会话。
	_, _ = s.request(ctx, "notifications/initialized", nil, nil, false)
	return s, nil
}

// request 发送一条 JSON-RPC 请求并等待匹配 ID 的响应；params/resp 可为 nil。
// needSession 为 true 时记录响应头里的 Mcp-Session-Id。
func (s *mcpSession) request(ctx context.Context, method string, params json.RawMessage, resp any, needSession bool) (json.RawMessage, error) {
	s.mu.Lock()
	s.nextID++
	id, _ := json.Marshal(s.nextID)
	sessionID := s.sessionID
	s.mu.Unlock()

	body, _ := json.Marshal(mcpRPCRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	if hs, err := parseMCPHeaders(s.cfg.HeadersJSON); err == nil {
		for _, h := range hs {
			req.Header.Set(h.Name, h.Value)
		}
	}
	httpResp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()
	if needSession {
		if sid := httpResp.Header.Get("Mcp-Session-Id"); sid != "" {
			s.mu.Lock()
			s.sessionID = sid
			s.mu.Unlock()
		}
	}
	if httpResp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(httpResp.Body, 2048))
		return nil, fmt.Errorf("HTTP %d: %s", httpResp.StatusCode, strings.TrimSpace(string(b)))
	}
	raw, err := readMCPResponse(httpResp, id)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		// 通知被 202 接收，无响应体。
		return nil, nil
	}
	var rpc mcpRPCResponse
	if err := json.Unmarshal(raw, &rpc); err != nil {
		return nil, fmt.Errorf("响应解析失败: %w", err)
	}
	if rpc.Error != nil {
		return nil, fmt.Errorf("RPC 错误 %d: %s", rpc.Error.Code, rpc.Error.Message)
	}
	if resp != nil && len(rpc.Result) > 0 {
		if err := json.Unmarshal(rpc.Result, resp); err != nil {
			return nil, fmt.Errorf("结果解析失败: %w", err)
		}
	}
	return rpc.Result, nil
}

// readMCPResponse 从 HTTP 响应里取出与 id 匹配的 JSON-RPC 消息：
// application/json 直接读体；text/event-stream 逐帧找 data:。
// 返回 nil 表示无响应体（通知 202）。
func readMCPResponse(httpResp *http.Response, id json.RawMessage) (json.RawMessage, error) {
	ct := httpResp.Header.Get("Content-Type")
	body, err := io.ReadAll(io.LimitReader(httpResp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(body)) == "" {
		return nil, nil
	}
	if strings.HasPrefix(ct, "text/event-stream") {
		sc := bufio.NewScanner(bytes.NewReader(body))
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if payload == "" || payload == "[DONE]" {
				continue
			}
			var probe mcpRPCResponse
			if json.Unmarshal([]byte(payload), &probe) != nil {
				continue
			}
			if string(probe.ID) == string(id) {
				return json.RawMessage(payload), nil
			}
		}
		return nil, errors.New("SSE 流中未找到匹配的响应")
	}
	return json.RawMessage(body), nil
}

// listTools 拉取远端工具清单。
func (s *mcpSession) listTools(ctx context.Context) ([]mcpToolDef, error) {
	var result struct {
		Tools []mcpToolDef `json:"tools"`
	}
	params, _ := json.Marshal(map[string]any{})
	if _, err := s.request(ctx, "tools/list", params, &result, false); err != nil {
		return nil, err
	}
	return result.Tools, nil
}

// callTool 调用远端工具，返回展平的文本结果与错误标记。
func (s *mcpSession) callTool(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	params, _ := json.Marshal(map[string]any{"name": name, "arguments": args})
	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if _, err := s.request(ctx, "tools/call", params, &result, false); err != nil {
		return "", true, err
	}
	parts := make([]string, 0, len(result.Content))
	for _, c := range result.Content {
		if c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	text := strings.Join(parts, "\n")
	if strings.TrimSpace(text) == "" {
		text = "（远程工具无文本输出）"
	}
	return text, result.IsError, nil
}

// close 以 DELETE 结束会话（尽力而为）。
func (s *mcpSession) close() {
	if s.sessionID == "" {
		return
	}
	s.mu.Lock()
	sid := s.sessionID
	s.mu.Unlock()
	req, err := http.NewRequest(http.MethodDelete, s.endpoint, nil)
	if err != nil {
		return
	}
	req.Header.Set("Mcp-Session-Id", sid)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp, err := s.client.Do(req.WithContext(ctx))
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}

// ---------------------------------------------------------------------------
// MCPClientManager：多服务连接管理与工具注册
// ---------------------------------------------------------------------------

// MCPConnStatus 是一个外部服务在 UI 上的连接状态。
type MCPConnStatus struct {
	// ID 服务 ID。
	ID uint `json:"id"`
	// Name 服务名。
	Name string `json:"name"`
	// URL 端点。
	URL string `json:"url"`
	// Connected 是否已连接。
	Connected bool `json:"connected"`
	// ToolCount 已注册的工具数。
	ToolCount int `json:"toolCount"`
	// Tools 工具名列表。
	Tools []string `json:"tools"`
	// Error 最近一次连接失败原因；空串表示正常。
	Error string `json:"error"`
}

// MCPClientManager 管理到外部 MCP 服务的连接，把每个远程工具注册为本地工具
// （命名 mcp__<服务>__<工具>），风险等级由 readOnlyHint 注解推导：
// 只读 → L0；否则 → L1（默认需确认，管理员可在工具权限里放开）。
type MCPClientManager struct {
	mu        sync.Mutex
	registry  *tools.Registry
	conns     map[uint]*mcpSession
	toolNames map[uint][]string
	lastErr   map[uint]string
}

// NewMCPClientManager 创建管理器并绑定共享工具注册表。
func NewMCPClientManager(registry *tools.Registry) *MCPClientManager {
	return &MCPClientManager{
		registry:  registry,
		conns:     map[uint]*mcpSession{},
		toolNames: map[uint][]string{},
		lastErr:   map[uint]string{},
	}
}

// Reload 与数据库配置对账：断开移除/停用/变更的服务，连接新服务并注册工具。
// 由配置保存与后台对账 ticker 调用，配置变更无需重启。
func (m *MCPClientManager) Reload(servers []MCPServer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	want := map[uint]MCPServer{}
	for _, s := range servers {
		if s.Enabled {
			want[s.ID] = s
		}
	}
	// 断开不在期望集合里的连接。
	for id, conn := range m.conns {
		cfg, ok := want[id]
		if ok && cfg.URL == conn.cfg.URL && cfg.HeadersJSON == conn.cfg.HeadersJSON &&
			cfg.TimeoutSeconds == conn.cfg.TimeoutSeconds {
			// 配置未变也重拉一次工具清单：远端新增/下线的工具要及时同步，
			// 否则只有重启或重新保存配置才能被发现（对账循环的核心职责）。
			if defs, err := conn.listTools(ctx); err == nil {
				m.unregisterToolsLocked(id)
				m.registerToolsLocked(id, cfg, defs)
				m.lastErr[id] = ""
			} else {
				m.lastErr[id] = err.Error()
			}
			continue
		}
		conn.close()
		m.unregisterToolsLocked(id)
		delete(m.conns, id)
		delete(m.lastErr, id)
	}
	// 建立新连接。
	for id, cfg := range want {
		if _, exists := m.conns[id]; exists {
			continue
		}
		conn, err := newMCPSession(ctx, cfg)
		if err != nil {
			m.lastErr[id] = err.Error()
			continue
		}
		defs, err := conn.listTools(ctx)
		if err != nil {
			conn.close()
			m.lastErr[id] = err.Error()
			continue
		}
		m.conns[id] = conn
		m.lastErr[id] = ""
		m.registerToolsLocked(id, cfg, defs)
	}
}

// registerToolsLocked 把远端工具注册进共享注册表（调用方持有 m.mu）。
func (m *MCPClientManager) registerToolsLocked(serverID uint, cfg MCPServer, defs []mcpToolDef) {
	prefix := MCPToolPrefix + mcpNameSaner.ReplaceAllString(cfg.Name, "_") + "__"
	names := make([]string, 0, len(defs))
	conn := m.conns[serverID]
	for _, def := range defs {
		if def.Name == "" || conn == nil {
			continue
		}
		localName := prefix + mcpNameSaner.ReplaceAllString(def.Name, "_")
		schema := def.InputSchema
		if len(schema) == 0 || string(schema) == "null" {
			schema = json.RawMessage(`{"type":"object"}`)
		}
		readOnly := def.Annotations != nil && def.Annotations.ReadOnlyHint
		kind, risk := tools.KindExec, tools.RiskLowWrite
		if readOnly {
			kind, risk = tools.KindRead, tools.RiskReadonly
		}
		description := def.Description
		if description != "" {
			description = fmt.Sprintf("[MCP:%s] %s", cfg.Name, description)
		} else {
			description = "[MCP:" + cfg.Name + "] " + def.Name
		}
		session := conn
		m.registry.Register(tools.Spec{
			Name:        localName,
			Description: description,
			Schema:      schema,
			Kind:        kind,
			Risk:        risk,
			// 外部工具按白名单语义管理：默认需确认，「AI 工具权限」设为
			// auto 后才进入自动执行清单。
			External: true,
		}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
			text, isErr, err := session.callTool(ctx, def.Name, args)
			if err != nil {
				return "", nil, err
			}
			// 远端工具以 isError=true 返回业务失败时转为 error，让上层正确标记
			// IsError 并触发错误文案与重试判断，而不是当成功结果喂给模型。
			if isErr {
				if strings.TrimSpace(text) == "" {
					text = "远程工具返回错误"
				}
				return "", nil, errors.New(text)
			}
			return text, nil, nil
		})
		names = append(names, localName)
	}
	m.toolNames[serverID] = names
}

// unregisterToolsLocked 从注册表移除某服务的全部工具（调用方持有 m.mu）。
func (m *MCPClientManager) unregisterToolsLocked(serverID uint) {
	for _, name := range m.toolNames[serverID] {
		m.registry.Remove(name)
	}
	delete(m.toolNames, serverID)
}

// Statuses 返回全部服务的连接状态（UI 展示）。
func (m *MCPClientManager) Statuses(servers []MCPServer) []MCPConnStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]MCPConnStatus, 0, len(servers))
	for _, cfg := range servers {
		status := MCPConnStatus{ID: cfg.ID, Name: cfg.Name, URL: cfg.URL, Tools: []string{}}
		if _, ok := m.conns[cfg.ID]; ok {
			status.Connected = cfg.Enabled
			status.ToolCount = len(m.toolNames[cfg.ID])
			status.Tools = append(status.Tools, m.toolNames[cfg.ID]...)
		}
		status.Error = m.lastErr[cfg.ID]
		out = append(out, status)
	}
	return out
}

// Close 断开全部会话。
func (m *MCPClientManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, conn := range m.conns {
		conn.close()
	}
	m.conns = map[uint]*mcpSession{}
	m.toolNames = map[uint][]string{}
}

// ---------------------------------------------------------------------------
// Service 集成：CRUD + 对账
// ---------------------------------------------------------------------------

// encryptHeaders 把明文请求头加密为落库密文。空串返回未配置（false）；
// 凭据加密密钥未配置时返回错误（与服务商 API Key 的保存语义一致）。
//
// 参数 Parameters:
//   - plain (string): 明文请求头 JSON。
//
// 返回 Returns:
//   - cipher (string): 密文；plain 为空时为空串。
//   - configured (bool): 是否配置了请求头。
//   - err (error): 密钥不可用或加密失败时返回非 nil。
func (s *Service) encryptHeaders(plain string) (cipher string, configured bool, err error) {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return "", false, nil
	}
	if s.key == nil {
		return "", false, ErrKeyUnavailable
	}
	cipher, err = remote.EncryptSecret(s.key, plain)
	if err != nil {
		return "", false, err
	}
	return cipher, true, nil
}

// decryptHeaders 解密请求头密文为运行期明文。未配置返回空串；解密失败
// （如凭据密钥轮换）返回空串并告警——连接会因缺少鉴权头失败，错误会
// 呈现在连接状态里，不静默放行。
func (s *Service) decryptHeaders(cipher string) string {
	if cipher == "" {
		return ""
	}
	if s.key == nil {
		slog.Warn("外部 MCP 请求头解密失败：凭据加密密钥未配置", "hint", "请配置 remote.secret_key 后重新保存该服务的请求头")
		return ""
	}
	plain, err := remote.DecryptSecret(s.key, cipher)
	if err != nil {
		slog.Warn("外部 MCP 请求头解密失败（密钥可能已轮换，请重新保存请求头）", "err", err)
		return ""
	}
	return plain
}

// ListMCPServers 返回全部外部 MCP 服务配置（请求头已解密为运行期明文；
// HeadersJSON 带 json:"-"，不会出现在任何 HTTP 响应里）。
func (s *Service) ListMCPServers() ([]MCPServer, error) {
	rows := []MCPServer{}
	if err := s.db.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].HeadersJSON = s.decryptHeaders(rows[i].HeadersCipher)
	}
	return rows, nil
}

// CreateMCPServer 新增外部 MCP 服务（请求头加密落库）。
func (s *Service) CreateMCPServer(row *MCPServer) error {
	cipher, configured, err := s.encryptHeaders(row.HeadersJSON)
	if err != nil {
		return err
	}
	row.HeadersCipher = cipher
	row.HasHeaders = configured
	row.HeadersJSON = strings.TrimSpace(row.HeadersJSON)
	now := time.Now()
	row.CreatedAt = now
	row.UpdatedAt = now
	if err := s.db.Create(row).Error; err != nil {
		return err
	}
	s.reloadMCPAsync()
	return nil
}

// UpdateMCPServer 更新外部 MCP 服务。表单 HeadersJSON 为空表示保持现有
// 请求头不变（前端编辑页不回显明文），非空则整体替换。
func (s *Service) UpdateMCPServer(id uint, row *MCPServer) error {
	var current MCPServer
	if err := s.db.First(&current, id).Error; err != nil {
		return errors.New("外部 MCP 服务不存在")
	}
	cipher, configured := current.HeadersCipher, current.HasHeaders
	if strings.TrimSpace(row.HeadersJSON) != "" {
		var err error
		if cipher, configured, err = s.encryptHeaders(row.HeadersJSON); err != nil {
			return err
		}
	}
	row.UpdatedAt = time.Now()
	result := s.db.Model(&MCPServer{}).Where("id = ?", id).Updates(map[string]any{
		"name": row.Name, "url": row.URL,
		"headers_cipher": cipher, "has_headers": configured,
		"timeout_seconds": row.TimeoutSeconds, "enabled": row.Enabled,
		"remark": row.Remark, "update_time": row.UpdatedAt,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("外部 MCP 服务不存在")
	}
	s.reloadMCPAsync()
	return nil
}

// DeleteMCPServer 删除外部 MCP 服务。
func (s *Service) DeleteMCPServer(id uint) error {
	result := s.db.Delete(&MCPServer{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("外部 MCP 服务不存在")
	}
	s.reloadMCPAsync()
	return nil
}

// reloadMCPAsync 异步触发一次对账（保存接口立即生效）。
func (s *Service) reloadMCPAsync() {
	if s.mcpClient == nil {
		return
	}
	go func() {
		rows, err := s.ListMCPServers()
		if err != nil {
			return
		}
		s.mcpClient.Reload(rows)
	}()
}

// MCPStatuses 返回全部服务的连接状态。
func (s *Service) MCPStatuses() ([]MCPConnStatus, error) {
	rows, err := s.ListMCPServers()
	if err != nil {
		return nil, err
	}
	if s.mcpClient == nil {
		out := make([]MCPConnStatus, 0, len(rows))
		for _, cfg := range rows {
			out = append(out, MCPConnStatus{ID: cfg.ID, Name: cfg.Name, URL: cfg.URL, Tools: []string{}})
		}
		return out, nil
	}
	return s.mcpClient.Statuses(rows), nil
}

// StartMCPReconciler 启动后台对账 ticker（应用装配阶段调用；ctx 取消即退出）。
func (s *Service) StartMCPReconciler(ctx context.Context) {
	if s.mcpClient == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(mcpReconcileInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				rows, err := s.ListMCPServers()
				if err != nil {
					continue
				}
				s.mcpClient.Reload(rows)
			}
		}
	}()
}

// EnsureMCPToken 返回对外 MCP Server 的令牌；为空时生成一个 32 字节随机令牌并落库。
func (s *Service) EnsureMCPToken() (string, error) {
	values, err := s.Settings()
	if err != nil {
		return "", err
	}
	if token := strings.TrimSpace(values[SettingMCPToken]); token != "" {
		return token, nil
	}
	token, err := GenerateMCPToken()
	if err != nil {
		return "", err
	}
	if err := s.UpdateSettings(map[string]string{SettingMCPToken: token}); err != nil {
		return "", err
	}
	return token, nil
}

// GenerateMCPToken 生成 32 字节 base64url 随机令牌。
func GenerateMCPToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// MCPTokenMinLen 是对外 MCP 令牌的最短长度。
const MCPTokenMinLen = 24
