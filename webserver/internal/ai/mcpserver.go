package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/company/monitor-webserver/internal/ai/agent"
	"github.com/company/monitor-webserver/internal/ai/guard"
	"github.com/company/monitor-webserver/internal/ai/mcp"
	"github.com/company/monitor-webserver/internal/ai/policy"
	"github.com/company/monitor-webserver/internal/ai/tools"
)

// MCPServerConfig 是对外 MCP 端点的配置视图（GET/PUT /ai/mcp-server 的载体）。
type MCPServerConfig struct {
	// Enabled 端点是否启用。
	Enabled bool `json:"enabled"`
	// Token Bearer 令牌（管理页查看/复制；为空表示尚未生成，首次启用时自动生成）。
	Token string `json:"token"`
	// Mode 访问级别：observe / ask / allow-all。
	Mode string `json:"mode"`
	// AllowHighRisk 兼容旧前端的布尔视图（等价于 Mode==allow-all）。
	AllowHighRisk bool `json:"allowHighRisk"`
	// Endpoint 端点路径（固定 /mcp）。
	Endpoint string `json:"endpoint"`
	// PublicURL 对外展示地址（可选；空则按当前站点 origin + Endpoint）。
	PublicURL string `json:"publicUrl"`
	// AllowedHosts 允许的 Host 白名单文本（逗号/换行分隔；空表示不限制）。
	AllowedHosts string `json:"allowedHosts"`
	// AllowedOrigins 允许的 Origin 白名单文本（逗号/换行分隔；空表示仅同源/回环）。
	AllowedOrigins string `json:"allowedOrigins"`
	// HostScope 主机授权范围（哪些纳管主机可被外部 MCP 访问）。
	HostScope MCPHostScope `json:"hostScope"`
	// TransferRoots 本地传输目录白名单文本（逗号/换行分隔的绝对路径）。
	TransferRoots string `json:"transferRoots"`
}

// MCPServerConfigPatch 是对外 MCP 端点配置的部分更新请求。
type MCPServerConfigPatch struct {
	// Enabled 端点开关；nil 表示保持不变。
	Enabled *bool `json:"enabled"`
	// Mode 访问级别：observe / ask / allow-all；空串表示保持不变。
	Mode string `json:"mode"`
	// AllowHighRisk 旧版布尔开关（仅在 Mode 为空时用于推导访问级别）。
	AllowHighRisk *bool `json:"allowHighRisk"`
	// PublicURL 对外展示地址；nil 表示保持不变。
	PublicURL *string `json:"publicUrl"`
	// AllowedHosts Host 白名单文本；nil 表示保持不变。
	AllowedHosts *string `json:"allowedHosts"`
	// AllowedOrigins Origin 白名单文本；nil 表示保持不变。
	AllowedOrigins *string `json:"allowedOrigins"`
	// HostScope 主机授权范围；nil 表示保持不变。
	HostScope *MCPHostScope `json:"hostScope"`
	// TransferRoots 本地传输目录白名单文本；nil 表示保持不变。
	TransferRoots *string `json:"transferRoots"`
	// RegenerateToken 是否重置访问令牌。
	RegenerateToken bool `json:"regenerateToken"`
}

// mcpCallTimeout 是单次对外 MCP 工具调用的上限：需覆盖「询问」级别下
// 等待人工审批的最长时间（ApprovalTTL）并留出执行余量，与 Motty 的 12 分钟一致。
const mcpCallTimeout = ApprovalTTL + 2*time.Minute

// mcpFacade 持有对外 MCP Server 实例及其构建参数（仅令牌变化才重建）。
type mcpFacade struct {
	mu       sync.Mutex
	server   *mcp.Server
	builtKey string
}

// GetMCPHandler 返回挂载在 /mcp 的 HTTP 处理器。
//
// 端点未启用时返回一个恒 403 的处理器（路由无需动态摘挂）；已启用时
// 返回带 Bearer Token 鉴权的 MCP 处理器。令牌缺失时自动生成并落库。
// 访问级别、工具目录与主机范围都在请求处理时实时读取，因此级别切换无需
// 重建实例，客户端的 Mcp-Session-Id 得以保留。
//
// 返回 Returns:
//   - handler (http.Handler): 可直接挂载的处理器。
//   - err (error): 令牌生成或服务构建失败时返回非 nil。
func (s *Service) GetMCPHandler() (http.Handler, error) {
	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	if values[SettingMCPEnabled] != "on" {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Meerkat MCP server is disabled", http.StatusForbidden)
		}), nil
	}
	token, err := s.EnsureMCPToken()
	if err != nil {
		return nil, err
	}
	facade := &s.mcpServer
	facade.mu.Lock()
	defer facade.mu.Unlock()
	// 只有令牌变化才需要重建实例（会关闭旧实例并使旧会话失效）；
	// 访问级别切换由动态 Catalog/Dispatch 原地生效，避免中断客户端会话。
	if facade.server != nil && facade.builtKey == token {
		return facade.server.Handler(), nil
	}
	server, err := mcp.New(mcp.Config{
		Token:          token,
		Catalog:        s.mcpCatalog,
		Dispatch:       s.mcpDispatch,
		RequestGuard:   s.mcpRequestGuard,
		OnToolRejected: s.recordMCPRejected,
		ServerName:     "meerkat",
		Version:        "1",
		MaxBody:        mcp.DefaultMaxBody,
		CallTimeout:    mcpCallTimeout,
	})
	if err != nil {
		return nil, err
	}
	if facade.server != nil {
		facade.server.Close()
	}
	facade.server = server
	facade.builtKey = token
	return server.Handler(), nil
}

// MCPHTTPHandler 返回动态转发的 /mcp HTTP 处理器：每次请求按当前设置获取
// 应使用的 Server，使启用开关、令牌重置等配置保存后无需重启即生效。
//
// 返回 Returns:
//   - handler (http.Handler): 可直接挂载到路由的处理器；内部按请求复用实例。
func (s *Service) MCPHTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, err := s.GetMCPHandler()
		if err != nil {
			slog.Warn("构建 MCP 处理器失败", "err", err)
			http.Error(w, "Meerkat MCP server unavailable", http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// InvalidateMCPServer 令已构建的 MCP Server 失效（下次请求按新参数重建）。
func (s *Service) InvalidateMCPServer() {
	facade := &s.mcpServer
	facade.mu.Lock()
	facade.builtKey = ""
	facade.mu.Unlock()
}

// mcpCatalog 返回当前访问级别下应发布的工具目录（每次 tools/list 实时取）。
//
// 观察级别只发布只读工具；询问/全部允许级别发布全部工具（写操作由
// mcpDispatch 在调用时进入审批或放行）。内部 AI 助手直接读共享注册表，不受此过滤影响。
func (s *Service) mcpCatalog() []mcp.CatalogEntry {
	values, err := s.Settings()
	mode := MCPModeObserve
	if err == nil {
		mode = mcpModeOf(values)
	}
	onlyReadonly := mode == MCPModeObserve
	out := []mcp.CatalogEntry{}
	appendFrom := func(reg *tools.Registry) {
		if reg == nil {
			return
		}
		for _, spec := range reg.Specs() {
			readOnly := spec.EffectiveRisk() == tools.RiskReadonly
			if onlyReadonly && !readOnly {
				continue
			}
			out = append(out, mcp.CatalogEntry{
				Name:        spec.Name,
				Description: spec.Description,
				InputSchema: spec.Schema,
				ReadOnly:    readOnly,
			})
		}
	}
	appendFrom(s.platformTools)
	appendFrom(s.externalTools)
	return out
}

// mcpAuthDecision 是对外 MCP 一次工具调用的授权判定结果。
type mcpAuthDecision struct {
	// Allowed 是否允许继续（含需审批后继续）。
	Allowed bool
	// NeedsApproval 是否需要进入人工审批（仅 ask 级别下写操作/显式 confirm）。
	NeedsApproval bool
	// Action 策略决策：auto / confirm / deny。
	Action string
	// Reason 拒绝原因（Allowed=false 时）。
	Reason string
}

// mcpEvaluate 按访问级别与工具策略判定一次对外 MCP 调用。
//
// 规则：
//   - 管理员 deny 一律拒绝（任何级别）；
//   - 外部只读工具默认的 confirm 来自交互式助手白名单语义，对外端点按自动放行；
//   - observe：仅只读工具允许，需确认的只读覆盖也拒绝；
//   - ask：只读/auto 自动放行，其余 confirm 进入人工审批；
//   - allow-all：除 deny 外全部自动放行（含 confirm）。
func mcpEvaluate(spec tools.Spec, overrides policy.Map, mode string) mcpAuthDecision {
	decision := policy.Decide(spec, overrides)
	readonly := spec.EffectiveRisk() == tools.RiskReadonly
	if decision.Action == policy.DecideDeny {
		return mcpAuthDecision{Allowed: false, Action: policy.DecideDeny, Reason: "工具已被管理员禁用。"}
	}
	// 外部只读默认白名单语义不约束对外 MCP 端点。
	if readonly && decision.Source == policy.SourceExternal {
		decision.Action = policy.DecideAuto
	}
	switch mode {
	case MCPModeAsk:
		if decision.Action == policy.DecideConfirm {
			return mcpAuthDecision{Allowed: true, NeedsApproval: true, Action: policy.DecideConfirm}
		}
		return mcpAuthDecision{Allowed: true, Action: policy.DecideAuto}
	case MCPModeAllowAll:
		return mcpAuthDecision{Allowed: true, Action: decision.Action}
	default: // observe
		if !readonly {
			return mcpAuthDecision{
				Allowed: false, Action: policy.DecideDeny,
				Reason: "当前为观察模式，仅允许只读工具；请管理员在 MCP 设置中调整访问级别。",
			}
		}
		if decision.Action == policy.DecideConfirm {
			return mcpAuthDecision{
				Allowed: false, Action: policy.DecideConfirm,
				Reason: fmt.Sprintf("工具 %s 需人工确认，而观察模式不提供审批通道，已拒绝。", spec.Name),
			}
		}
		return mcpAuthDecision{Allowed: true, Action: policy.DecideAuto}
	}
}

// mcpDispatch 执行一次来自外部 MCP 客户端的工具调用。
//
// 安全管线：主机范围校验 → L3 护栏扫描 → 访问级别/分级策略 → （ask 级别）人工审批
// → 执行；全过程写 sa_ai_mcp_calls 审计。
func (s *Service) mcpDispatch(ctx context.Context, name string, args json.RawMessage) mcp.ToolResult {
	start := time.Now()
	meta := mcp.RequestMetaFromContext(ctx)
	argsText := mcpAuditArgs(args)

	target := mcpToolTarget(args)
	audit := func(mode, risk, action string, denied bool, errText string) {
		s.RecordMCPCall(&MCPCall{
			Tool:       name,
			Mode:       mode,
			Risk:       risk,
			Decision:   action,
			Args:       argsText,
			Denied:     denied,
			ErrorText:  errText,
			DurationMS: time.Since(start).Milliseconds(),
			SessionID:  meta.SessionID,
			ClientIP:   meta.ClientIP,
			UserAgent:  meta.UserAgent,
			Target:     target,
		})
	}
	deny := func(mode, risk, action, reason string) mcp.ToolResult {
		audit(mode, risk, action, true, reason)
		return mcp.ToolResult{Text: reason, IsError: true}
	}

	// 1) 访问级别、策略覆盖与主机范围（实时读取，切换即时生效）。
	values, err := s.Settings()
	if err != nil {
		return deny("", "", "deny", "读取策略失败："+err.Error())
	}
	mode := mcpModeOf(values)
	overrides, err := policyMapOf(values)
	if err != nil {
		return deny(mode, "", "deny", "策略配置不合法："+err.Error())
	}
	scope, err := s.GetMCPHostScope()
	if err != nil {
		return deny(mode, "", "deny", "读取主机授权范围失败："+err.Error())
	}
	registry := tools.NewRegistry()
	registry.MergeFrom(s.platformTools)
	registry.MergeFrom(s.externalTools)
	spec, known := registry.Get(name)
	if !known {
		return deny(mode, "", "deny", "未知工具 "+name)
	}
	risk := spec.EffectiveRisk()

	// 2) 主机范围：带 agentId 参数的工具逐次校验；全平台汇总类工具在受限时拒绝。
	if agentID := tools.Arg(args, "agentId"); agentID != "" && !scope.Allows(agentID) {
		return deny(mode, risk, "deny", fmt.Sprintf("主机 %s 不在 MCP 主机授权范围内。", agentID))
	}
	if name == "agents_security" && scope.Restricted() {
		return deny(mode, risk, "deny", "当前 MCP 主机授权范围受限，agents_security 不返回全平台主机摘要；请改用逐主机工具。")
	}
	ctx = withMCPHostScope(ctx, scope)
	// 绑定访问级别周期：级别降低时中断本次在途调用（含等待中的审批）。
	ctx, cancel := s.bindMCPLevelContext(ctx)
	defer cancel()

	// 3) L3 护栏：与内置 Agent 同一组规则。
	grd := guard.NewGuard(s.chatDataDirs)
	if v, hit := grd.ScanArgs(args); hit {
		slog.Warn("MCP 调用被 L3 护栏拒绝", "tool", name, "rule", v.Rule)
		return deny(mode, risk, "guard", v.Reason)
	}

	// 4) 访问级别 + 分级策略。
	auth := mcpEvaluate(spec, overrides, mode)
	if !auth.Allowed {
		return deny(mode, risk, auth.Action, auth.Reason)
	}
	if auth.NeedsApproval {
		summary := tools.Summary(spec, args)
		target := tools.Arg(args, "agentId")
		approved, reason := s.requestMCPApproval(ctx, meta.SessionID, risk, name, summary, target, clipApprovalField(argsText, approvalCommandMax))
		if !approved {
			return deny(mode, risk, auth.Action, reason)
		}
	}

	// 5) 执行。
	result, images, found, callErr := registry.Call(ctx, name, args)
	if !found {
		return deny(mode, risk, auth.Action, "未知工具 "+name)
	}
	res := mcp.ToolResult{Text: result}
	if callErr != nil {
		res.Text = "错误：" + callErr.Error()
		res.IsError = true
	}
	if ctx.Err() != nil {
		res.Text = "调用因访问级别降低、超时或客户端取消而中止"
		res.IsError = true
		res.Structured = nil
		res.Images = nil
	}
	if !res.IsError {
		for _, img := range images {
			res.Images = append(res.Images, mcp.ImageContent{Data: img.Data, MediaType: img.MediaType})
		}
		if structured := detectStructuredJSON(res.Text); len(structured) > 0 {
			res.Structured = structured
		}
	}
	errText := ""
	if res.IsError {
		errText = res.Text
	}
	audit(mode, risk, auth.Action, false, errText)
	slog.Info("MCP 远程工具调用", "tool", name, "mode", mode, "operator", "mcp-client", "denied", res.IsError,
		"session", meta.SessionID, "client_ip", meta.ClientIP)
	return res
}

// recordMCPRejected 记录协议层因工具未知/未发布而被拒绝的调用（审计用）。
func (s *Service) recordMCPRejected(ctx context.Context, name, reason string) {
	meta := mcp.RequestMetaFromContext(ctx)
	mode := MCPModeObserve
	if values, err := s.Settings(); err == nil {
		mode = mcpModeOf(values)
	}
	s.RecordMCPCall(&MCPCall{
		Tool:      name,
		Mode:      mode,
		Decision:  "deny",
		Args:      "{}",
		Denied:    true,
		ErrorText: reason,
		SessionID: meta.SessionID,
		ClientIP:  meta.ClientIP,
		UserAgent: meta.UserAgent,
	})
}

// mcpToolTarget 从工具参数提取目标主机/会话标识（用于审计与 host_activity 过滤）。
func mcpToolTarget(args json.RawMessage) string {
	for _, key := range []string{"agentId", "agent_id", "host_id", "session"} {
		if v := tools.Arg(args, key); v != "" {
			return clipApprovalField(v, 128)
		}
	}
	return ""
}

// mcpAuditArgs 把调用参数序列化并脱敏/截断为审计摘要。
// 先按敏感键名（secret/passphrase/password/token 等）把值替换为 ***，再正则脱敏。
func mcpAuditArgs(args json.RawMessage) string {
	raw := strings.TrimSpace(string(args))
	if raw == "" {
		return "{}"
	}
	var parsed any
	if json.Unmarshal([]byte(raw), &parsed) == nil {
		redactMapSecrets(parsed)
		if b, err := json.Marshal(parsed); err == nil {
			raw = string(b)
		}
	}
	return clipApprovalField(agent.Redact(raw), 2048)
}

// redactMapSecrets 递归把敏感键名对应的值替换为 "***"。
func redactMapSecrets(v any) {
	switch node := v.(type) {
	case map[string]any:
		for key, val := range node {
			lower := strings.ToLower(key)
			if strings.Contains(lower, "secret") || strings.Contains(lower, "passphrase") ||
				strings.Contains(lower, "password") || strings.Contains(lower, "token") ||
				strings.Contains(lower, "apikey") || strings.Contains(lower, "api_key") {
				node[key] = "***"
				continue
			}
			redactMapSecrets(val)
		}
	case []any:
		for _, item := range node {
			redactMapSecrets(item)
		}
	}
}

// detectStructuredJSON 在工具返回纯 JSON 对象/数组时提取为 structuredContent。
func detectStructuredJSON(text string) json.RawMessage {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') || !json.Valid([]byte(trimmed)) {
		return nil
	}
	return json.RawMessage(trimmed)
}

// mcpRequestGuard 校验请求的 Host / Origin（在鉴权之前执行）。
//
// 规则：配置了 allowed_hosts 时 Host 必须匹配；请求带 Origin 时必须命中
// allowed_origins、与 Host 同源，或双方都是回环地址（本地 Vite 代理场景）。
func (s *Service) mcpRequestGuard(r *http.Request) string {
	values, err := s.Settings()
	if err != nil {
		return "无法读取 MCP 防护配置"
	}
	allowedHosts := splitListEntries(values[SettingMCPAllowedHosts])
	if len(allowedHosts) > 0 && !hostMatchesList(r.Host, allowedHosts) {
		return "host not allowed"
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return ""
	}
	if originAllowed(origin, values[SettingMCPAllowedOrigins]) {
		return ""
	}
	if sameOrigin(origin, r.Host) || (isLoopbackHostPort(r.Host) && isLoopbackOrigin(origin)) {
		return ""
	}
	return "origin not allowed"
}

// originAllowed 判断 Origin 是否命中白名单配置文本。
func originAllowed(origin, configured string) bool {
	entries := splitListEntries(configured)
	if len(entries) == 0 {
		return false
	}
	normalized := strings.TrimSuffix(strings.TrimSpace(origin), "/")
	for _, entry := range entries {
		if entry == "*" {
			return true
		}
		if strings.EqualFold(strings.TrimSuffix(entry, "/"), normalized) {
			return true
		}
	}
	return false
}

// hostMatchesList 判断 Host 是否命中 Host 白名单（支持 * 与 *.domain 通配）。
func hostMatchesList(hostPort string, patterns []string) bool {
	hostOnly := stripPort(hostPort)
	full := strings.ToLower(strings.TrimSpace(hostPort))
	only := strings.ToLower(hostOnly)
	for _, raw := range patterns {
		pattern := strings.ToLower(strings.TrimSpace(raw))
		if pattern == "" {
			continue
		}
		if pattern == "*" || strings.EqualFold(pattern, full) || pattern == only {
			return true
		}
		if strings.HasPrefix(pattern, "*.") && strings.HasSuffix(only, pattern[1:]) {
			return true
		}
	}
	return false
}

// sameOrigin 判断 Origin 是否与请求 Host 同源（比较 host:port）。
func sameOrigin(origin, hostPort string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSuffix(u.Host, "/"), strings.TrimSpace(hostPort))
}

// isLoopbackOrigin 判断 Origin 的主机是否为回环地址。
func isLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return isLoopbackHostPort(u.Host)
}

// isLoopbackHostPort 判断 host[:port] 的主机是否为 localhost 或回环 IP。
func isLoopbackHostPort(hostPort string) bool {
	host := stripPort(hostPort)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// stripPort 去掉 host:port 中的端口（兼容 IPv6 方括号写法）。
func stripPort(hostPort string) string {
	hostPort = strings.TrimSpace(hostPort)
	if host, _, err := net.SplitHostPort(hostPort); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(hostPort, "[]")
}

// ToolPermissions 是工具权限页的完整视图：工具清单 + 当前策略 + MCP 连接状态。
type ToolPermissions struct {
	// Tools 每个工具的生效决策。
	Tools []policy.Entry `json:"tools"`
	// MCPServers 外部 MCP 服务连接状态。
	MCPServers []MCPConnStatus `json:"mcpServers"`
	// Overrides 当前按工具覆盖表（原样返回，便于前端回显）。
	Overrides policy.Map `json:"overrides"`
}

// GetToolPermissions 返回工具权限视图。
func (s *Service) GetToolPermissions() (*ToolPermissions, error) {
	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	overrides, err := policyMapOf(values)
	if err != nil {
		return nil, err
	}
	registry := tools.NewRegistry()
	registry.MergeFrom(s.platformTools)
	registry.MergeFrom(s.externalTools)
	servers, _ := s.MCPStatuses()
	return &ToolPermissions{
		Tools:      policy.Effective(registry.Specs(), overrides),
		MCPServers: servers,
		Overrides:  overrides,
	}, nil
}

// UpdateToolPolicy 更新按工具覆盖表（全量替换）。
func (s *Service) UpdateToolPolicy(overrides policy.Map) error {
	if err := policy.ValidateMap(overrides); err != nil {
		return err
	}
	raw, err := json.Marshal(overrides)
	if err != nil {
		return err
	}
	value := ""
	if len(overrides) > 0 {
		value = string(raw)
	}
	if err := s.UpdateSettings(map[string]string{SettingToolPolicy: value}); err != nil {
		return err
	}
	return nil
}

// GetMCPServerConfig 返回对外 MCP 端点配置（含令牌，管理页展示/复制）。
func (s *Service) GetMCPServerConfig() (*MCPServerConfig, error) {
	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(values[SettingMCPToken])
	if values[SettingMCPEnabled] == "on" && token == "" {
		// 首次查看即生成，避免「开启后不知道令牌」的空窗。
		token, err = s.EnsureMCPToken()
		if err != nil {
			return nil, err
		}
	}
	scope, err := s.GetMCPHostScope()
	if err != nil {
		return nil, err
	}
	mode := mcpModeOf(values)
	return &MCPServerConfig{
		Enabled:        values[SettingMCPEnabled] == "on",
		Token:          token,
		Mode:           mode,
		AllowHighRisk:  mode == MCPModeAllowAll,
		Endpoint:       mcp.Path,
		PublicURL:      strings.TrimSpace(values[SettingMCPPublicURL]),
		AllowedHosts:   values[SettingMCPAllowedHosts],
		AllowedOrigins: values[SettingMCPAllowedOrigins],
		HostScope:      scope,
		TransferRoots:  values[SettingMCPTransferRoots],
	}, nil
}

// UpdateMCPServerConfig 更新对外 MCP 端点配置。
//
// 支持部分更新：未传字段保持原值；令牌重置时重新生成令牌；访问级别降低时
// 取消所有已放行的在途调用；切换访问级别不重建 Server 实例（保留客户端会话）。
//
// 参数 Parameters:
//   - patch (MCPServerConfigPatch): 待更新的字段。
//
// 返回 Returns:
//   - cfg (*MCPServerConfig): 保存后的完整配置。
//   - err (error): 校验或写库失败时返回非 nil。
func (s *Service) UpdateMCPServerConfig(patch MCPServerConfigPatch) (*MCPServerConfig, error) {
	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	oldMode := mcpModeOf(values)
	newMode := oldMode
	if strings.TrimSpace(patch.Mode) != "" {
		newMode = strings.TrimSpace(patch.Mode)
		if !ValidMCPMode(newMode) {
			return nil, &settingError{msg: "MCP 访问级别只支持 observe / ask / allow-all"}
		}
	} else if patch.AllowHighRisk != nil {
		if *patch.AllowHighRisk {
			newMode = MCPModeAllowAll
		} else if newMode == MCPModeAllowAll {
			newMode = MCPModeObserve
		}
	}
	enabled := values[SettingMCPEnabled] == "on"
	if patch.Enabled != nil {
		enabled = *patch.Enabled
	}
	publicURL := values[SettingMCPPublicURL]
	if patch.PublicURL != nil {
		publicURL = strings.TrimSpace(*patch.PublicURL)
	}
	allowedHosts := values[SettingMCPAllowedHosts]
	if patch.AllowedHosts != nil {
		allowedHosts = strings.TrimSpace(*patch.AllowedHosts)
	}
	allowedOrigins := values[SettingMCPAllowedOrigins]
	if patch.AllowedOrigins != nil {
		allowedOrigins = strings.TrimSpace(*patch.AllowedOrigins)
	}
	transferRoots := values[SettingMCPTransferRoots]
	if patch.TransferRoots != nil {
		transferRoots = strings.TrimSpace(*patch.TransferRoots)
	}
	var normalizedScope *MCPHostScope
	if patch.HostScope != nil {
		normalized, err := normalizeMCPHostScope(*patch.HostScope)
		if err != nil {
			return nil, err
		}
		normalizedScope = &normalized
	}

	settingsPatch := map[string]string{
		SettingMCPEnabled:        boolSettingValue(enabled),
		SettingMCPMode:           newMode,
		SettingMCPAllowHighRisk:  boolSettingValue(newMode == MCPModeAllowAll),
		SettingMCPPublicURL:      publicURL,
		SettingMCPAllowedHosts:   allowedHosts,
		SettingMCPAllowedOrigins: allowedOrigins,
		SettingMCPTransferRoots:  transferRoots,
	}
	if patch.RegenerateToken {
		token, err := GenerateMCPToken()
		if err != nil {
			return nil, err
		}
		settingsPatch[SettingMCPToken] = token
	}
	if err := s.UpdateSettings(settingsPatch); err != nil {
		return nil, err
	}
	if normalizedScope != nil {
		if err := s.UpdateMCPHostScope(*normalizedScope); err != nil {
			return nil, err
		}
	}
	// 访问级别降低：中断已按更高级别放行的在途调用（含等待中的审批）。
	if MCPModeRank(newMode) < MCPModeRank(oldMode) {
		s.cancelMCPLevelCalls()
	}
	return s.GetMCPServerConfig()
}

// boolSettingValue 布尔转 on/off。
func boolSettingValue(v bool) string {
	if v {
		return "on"
	}
	return "off"
}
