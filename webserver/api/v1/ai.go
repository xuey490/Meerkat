package v1

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/company/monitor-webserver/internal/ai"
)

// AiAPI 是 AI 服务商管理 / 助手设置的 HTTP 控制器。
type AiAPI struct {
	service *ai.Service
}

// NewAiAPI 创建 AI 控制器。
func NewAiAPI(service *ai.Service) *AiAPI {
	return &AiAPI{service: service}
}

// Register 注册 AI 模块 REST 路由。
func (h *AiAPI) Register(group *gin.RouterGroup, guard Guard) {
	// 服务商
	group.GET("/ai/providers", guard("ai:provider:list"), h.ListProviders)
	group.POST("/ai/providers", guard("ai:provider:create"), h.CreateProvider)
	group.PUT("/ai/providers/:id", guard("ai:provider:update"), h.UpdateProvider)
	group.DELETE("/ai/providers/:id", guard("ai:provider:delete"), h.DeleteProvider)
	group.PATCH("/ai/providers/:id/toggle", guard("ai:provider:update"), h.ToggleProvider)
	group.PUT("/ai/providers/:id/key", guard("ai:provider:update"), h.SetProviderKey)
	group.DELETE("/ai/providers/:id/key", guard("ai:provider:update"), h.ClearProviderKey)
	group.POST("/ai/providers/:id/test", guard("ai:provider:test"), h.TestProvider)
	// 模型目录
	group.GET("/ai/providers/:id/models", guard("ai:provider:list"), h.ListModels)
	group.POST("/ai/providers/:id/models", guard("ai:provider:update"), h.AddModel)
	group.POST("/ai/providers/:id/models/refresh", guard("ai:provider:test"), h.RefreshModels)
	group.PUT("/ai/providers/:id/models/:name", guard("ai:provider:update"), h.UpdateModel)
	group.DELETE("/ai/providers/:id/models/:name", guard("ai:provider:update"), h.DeleteModel)
	// 助手设置与对话历史
	group.GET("/ai/settings", guard("ai:provider:list"), h.GetSettings)
	group.PUT("/ai/settings", guard("ai:settings:update"), h.UpdateSettings)
	group.GET("/ai/chat/models", guard("ai:provider:list"), h.ChatModels)
	group.GET("/ai/chat/sessions", guard("ai:provider:list"), h.ListChatSessions)
	group.GET("/ai/chat/messages", guard("ai:provider:list"), h.ListChatMessages)
	group.DELETE("/ai/history", guard("ai:settings:update"), h.ClearHistory)
	// 终端 AI 助手
	group.GET("/ai/terminal/sessions", guard("ai:provider:list"), h.TerminalSessions)
	group.POST("/ai/chat/runs", guard("ai:provider:list"), h.StartChatRun)
	group.GET("/ai/chat/runs/:runid/stream", guard("ai:provider:list"), h.StreamChatRun)
	group.POST("/ai/chat/runs/:runid/approval", guard("ai:provider:list"), h.ApproveChatRun)
	group.POST("/ai/chat/runs/:runid/cancel", guard("ai:provider:list"), h.CancelChatRun)
	group.GET("/ai/chat/export", guard("ai:provider:list"), h.ExportChatSession)
	// 告警 AI 分析：事件流与取消复用上面的 chat runs 端点（同一运行登记表）。
	group.POST("/ai/alert-analysis", guard("ai:provider:list"), h.StartAlertAnalysis)
	group.POST("/ai/alert-analysis/followup", guard("ai:provider:list"), h.StartAlertFollowUp)
	group.GET("/ai/analysis-reports", guard("ai:provider:list"), h.ListAnalysisReports)
	// 分级授权：工具权限与审批留痕。
	group.GET("/ai/tools", guard("ai:provider:list"), h.ToolPermissions)
	group.PUT("/ai/tools/policy", guard("ai:settings:update"), h.UpdateToolPolicy)
	group.GET("/ai/approvals", guard("ai:provider:list"), h.ListApprovals)
	// 对外 MCP Server 配置与外部 MCP 服务管理。
	group.GET("/ai/mcp-server", guard("ai:mcp:manage"), h.GetMCPServerConfig)
	group.PUT("/ai/mcp-server", guard("ai:mcp:manage"), h.UpdateMCPServerConfig)
	group.GET("/ai/mcp", guard("ai:mcp:manage"), h.ListMCPServers)
	group.POST("/ai/mcp", guard("ai:mcp:manage"), h.CreateMCPServer)
	group.PUT("/ai/mcp/:id", guard("ai:mcp:manage"), h.UpdateMCPServer)
	group.DELETE("/ai/mcp/:id", guard("ai:mcp:manage"), h.DeleteMCPServer)
	group.GET("/ai/mcp/status", guard("ai:mcp:manage"), h.MCPStatuses)
	group.GET("/ai/mcp/calls", guard("ai:mcp:manage"), h.ListMCPCalls)
	group.GET("/ai/mcp/approvals", guard("ai:mcp:manage"), h.ListMCPApprovals)
	group.POST("/ai/mcp/approvals/:id", guard("ai:mcp:manage"), h.DecideMCPApproval)
	// 归档报告：列表 / 打开 / 下载。
	group.GET("/ai/reports", guard("ai:provider:list"), h.ListReports)
	group.GET("/ai/reports/view", guard("ai:provider:list"), h.ViewReport)
	group.GET("/ai/reports/download", guard("ai:provider:list"), h.DownloadReport)
}

// providerForm 是添加/编辑服务商的请求体。
type providerForm struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	BaseURL   string `json:"baseUrl"`
	ModelsURL string `json:"modelsUrl"`
	ProxyURL  string `json:"proxyUrl"`
	AuthStyle string `json:"authStyle"`
	APIFormat string `json:"apiFormat"`
	APIKey    string `json:"apiKey"`
	Enabled   *bool  `json:"enabled"`
	Remark    string `json:"remark"`
}

// ListProviders 处理 GET /api/v1/ai/providers：服务商列表（不含密钥明文）。
func (h *AiAPI) ListProviders(c *gin.Context) {
	rows, err := h.service.ListProviders()
	if err != nil {
		Fail(c, err, "查询服务商失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// CreateProvider 处理 POST /api/v1/ai/providers：新增服务商。
func (h *AiAPI) CreateProvider(c *gin.Context) {
	var form providerForm
	if !BindJSON(c, &form) {
		return
	}
	row := ai.Provider{
		Name:      form.Name,
		Kind:      form.Kind,
		BaseURL:   form.BaseURL,
		ModelsURL: form.ModelsURL,
		ProxyURL:  form.ProxyURL,
		AuthStyle: form.AuthStyle,
		APIFormat: form.APIFormat,
		Remark:    form.Remark,
		Enabled:   form.Enabled == nil || *form.Enabled,
	}
	if msg := ai.ValidateProvider(&row); msg != "" {
		BadRequest(c, msg)
		return
	}
	if err := h.service.CreateProvider(&row, form.APIKey, operatorName(c)); err != nil {
		Fail(c, err, "创建服务商失败")
		return
	}
	Created(c, row)
}

// UpdateProvider 处理 PUT /api/v1/ai/providers/:id：编辑服务商。
func (h *AiAPI) UpdateProvider(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	var form providerForm
	if !BindJSON(c, &form) {
		return
	}
	enabled := true
	if form.Enabled != nil {
		enabled = *form.Enabled
	}
	row := ai.Provider{
		Name:      form.Name,
		Kind:      form.Kind,
		BaseURL:   form.BaseURL,
		ModelsURL: form.ModelsURL,
		ProxyURL:  form.ProxyURL,
		AuthStyle: form.AuthStyle,
		APIFormat: form.APIFormat,
		Remark:    form.Remark,
		Enabled:   enabled,
	}
	if msg := ai.ValidateProvider(&row); msg != "" {
		BadRequest(c, msg)
		return
	}
	if err := h.service.UpdateProvider(uint(id), &row, form.APIKey, operatorName(c)); err != nil {
		Fail(c, err, "更新服务商失败")
		return
	}
	OK(c, nil)
}

// DeleteProvider 处理 DELETE /api/v1/ai/providers/:id：删除服务商及其模型。
func (h *AiAPI) DeleteProvider(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	if err := h.service.DeleteProvider(uint(id)); err != nil {
		Fail(c, err, "删除服务商失败")
		return
	}
	OK(c, nil)
}

// ToggleProvider 处理 PATCH /api/v1/ai/providers/:id/toggle：启用/停用。
func (h *AiAPI) ToggleProvider(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if !BindJSON(c, &body) {
		return
	}
	if err := h.service.ToggleProvider(uint(id), body.Enabled); err != nil {
		Fail(c, err, "状态更新失败")
		return
	}
	OK(c, nil)
}

// SetProviderKey 处理 PUT /api/v1/ai/providers/:id/key：写入 API Key。
func (h *AiAPI) SetProviderKey(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	var body struct {
		APIKey string `json:"apiKey"`
	}
	if !BindJSON(c, &body) {
		return
	}
	if err := h.service.SetProviderKey(uint(id), body.APIKey); err != nil {
		Fail(c, err, "保存 API Key 失败")
		return
	}
	OK(c, nil)
}

// ClearProviderKey 处理 DELETE /api/v1/ai/providers/:id/key：清除 API Key。
func (h *AiAPI) ClearProviderKey(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	if err := h.service.ClearProviderKey(uint(id)); err != nil {
		Fail(c, err, "清除 API Key 失败")
		return
	}
	OK(c, nil)
}

// TestProvider 处理 POST /api/v1/ai/providers/:id/test：连通测试。
func (h *AiAPI) TestProvider(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	result, err := h.service.TestProvider(c.Request.Context(), uint(id))
	if err != nil {
		Fail(c, err, "连通测试失败")
		return
	}
	OK(c, result)
}

// ListModels 处理 GET /api/v1/ai/providers/:id/models：模型目录。
func (h *AiAPI) ListModels(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	rows, err := h.service.ListModels(uint(id))
	if err != nil {
		Fail(c, err, "查询模型失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// AddModel 处理 POST /api/v1/ai/providers/:id/models：手动添加模型。
func (h *AiAPI) AddModel(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	var body struct {
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
	}
	if !BindJSON(c, &body) {
		return
	}
	row, err := h.service.AddManualModel(uint(id), body.Name, body.DisplayName)
	if err != nil {
		Fail(c, err, "添加模型失败")
		return
	}
	Created(c, row)
}

// RefreshModels 处理 POST /api/v1/ai/providers/:id/models/refresh：拉取模型目录。
func (h *AiAPI) RefreshModels(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	count, refreshedAt, err := h.service.RefreshProviderModels(c.Request.Context(), uint(id))
	if err != nil {
		Fail(c, err, "刷新模型目录失败")
		return
	}
	OK(c, gin.H{"count": count, "refreshedAt": refreshedAt})
}

// UpdateModel 处理 PUT /api/v1/ai/providers/:id/models/:name：更新模型。
func (h *AiAPI) UpdateModel(c *gin.Context) {
	id := PathID(c, "id")
	name := c.Param("name")
	if id <= 0 || strings.TrimSpace(name) == "" {
		BadRequest(c, "参数无效")
		return
	}
	var form ai.Model
	if !BindJSON(c, &form) {
		return
	}
	if err := h.service.UpdateModel(uint(id), name, &form); err != nil {
		Fail(c, err, "更新模型失败")
		return
	}
	OK(c, nil)
}

// DeleteModel 处理 DELETE /ai/providers/:id/models/:name：删除手动模型。
func (h *AiAPI) DeleteModel(c *gin.Context) {
	id := PathID(c, "id")
	name := c.Param("name")
	if id <= 0 || strings.TrimSpace(name) == "" {
		BadRequest(c, "参数无效")
		return
	}
	if err := h.service.DeleteManualModel(uint(id), name); err != nil {
		Fail(c, err, "删除模型失败")
		return
	}
	OK(c, nil)
}

// GetSettings 处理 GET /api/v1/ai/settings：助手设置。
func (h *AiAPI) GetSettings(c *gin.Context) {
	values, err := h.service.Settings()
	if err != nil {
		Fail(c, err, "查询设置失败")
		return
	}
	OK(c, values)
}

// UpdateSettings 处理 PUT /api/v1/ai/settings：部分更新助手设置。
func (h *AiAPI) UpdateSettings(c *gin.Context) {
	var body map[string]string
	if !BindJSON(c, &body) {
		return
	}
	if err := h.service.UpdateSettings(body); err != nil {
		Fail(c, err, "保存设置失败")
		return
	}
	values, err := h.service.Settings()
	if err != nil {
		Fail(c, err, "查询设置失败")
		return
	}
	OK(c, values)
}

// ChatModels 处理 GET /api/v1/ai/chat/models：助手可选模型（启用服务商的启用模型）。
func (h *AiAPI) ChatModels(c *gin.Context) {
	providers, models, err := h.service.EnabledChatModels()
	if err != nil {
		Fail(c, err, "查询模型失败")
		return
	}
	values, err := h.service.Settings()
	if err != nil {
		Fail(c, err, "查询设置失败")
		return
	}
	OK(c, gin.H{
		"providers":       providers,
		"models":          models,
		"defaultProvider": values[ai.SettingDefaultProvider],
		"defaultModel":    values[ai.SettingDefaultModel],
		"autoUpTo":        values[ai.SettingAutoUpTo],
		"maxSteps":        values[ai.SettingMaxSteps],
	})
}

// ClearHistory 处理 DELETE /api/v1/ai/history：清除对话历史。
func (h *AiAPI) ClearHistory(c *gin.Context) {
	sessionKey := c.Query("sessionKey")
	removed, err := h.service.ClearChatHistory(nil, sessionKey)
	if err != nil {
		Fail(c, err, "清除历史失败")
		return
	}
	OK(c, gin.H{"removed": removed})
}

// ListChatSessions 处理 GET /api/v1/ai/chat/sessions：对话会话汇总列表（分页）。
// agentId 按机器过滤，kind 按 ssh / vnc 过滤，均留空表示全部。
func (h *AiAPI) ListChatSessions(c *gin.Context) {
	page, size := PageParams(c)
	rows, total, err := h.service.ListChatSessions(
		strings.TrimSpace(c.Query("agentId")),
		strings.TrimSpace(c.Query("kind")),
		page, size)
	if err != nil {
		Fail(c, err, "查询对话历史失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": total, "page": page, "pageSize": size})
}

// ListChatMessages 处理 GET /api/v1/ai/chat/messages：某会话的消息明细（分页，正序）。
func (h *AiAPI) ListChatMessages(c *gin.Context) {
	page, size := PageParams(c)
	rows, total, err := h.service.ListChatMessagesPage(
		strings.TrimSpace(c.Query("sessionKey")),
		page, size)
	if err != nil {
		Fail(c, err, "查询对话消息失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": total, "page": page, "pageSize": size})
}

// ---------------------------------------------------------------------------
// 终端 AI 助手
// ---------------------------------------------------------------------------

// TerminalSessions 处理 GET /api/v1/ai/terminal/sessions：活跃终端会话列表。
// kind 参数过滤 ssh / vnc（vnc 由 native VNC 会话注册表提供）。
func (h *AiAPI) TerminalSessions(c *gin.Context) {
	kind := c.DefaultQuery("kind", "ssh")
	list := make([]gin.H, 0)
	total := 0
	switch kind {
	case "vnc":
		for _, s := range h.service.DesktopSessions() {
			list = append(list, gin.H{
				"id":        fmt.Sprintf("vnc:%d", s.SessionID),
				"sessionId": s.SessionID,
				"agentId":   s.AgentID,
				"username":  s.Username,
				"operator":  s.Operator,
				"kind":      "vnc",
			})
		}
		total = len(list)
	default:
		rows, err := h.service.TerminalSessions()
		if err != nil {
			Fail(c, err, "查询终端会话失败")
			return
		}
		for _, t := range rows {
			list = append(list, gin.H{
				"id":        fmt.Sprintf("ssh:%d", t.SessionID),
				"sessionId": t.SessionID,
				"agentId":   t.AgentID,
				"username":  t.Username,
				"operator":  t.Operator,
				"kind":      "ssh",
			})
		}
		total = len(list)
	}
	OK(c, gin.H{"list": list, "total": total})
}

// StartChatRun 处理 POST /api/v1/ai/chat/runs：启动一次终端问答。
func (h *AiAPI) StartChatRun(c *gin.Context) {
	var body struct {
		Kind      string `json:"kind"`
		SessionID uint   `json:"sessionId"`
		Mode      string `json:"mode"`
		Question  string `json:"question"`
	}
	if !BindJSON(c, &body) {
		return
	}
	run, err := h.service.StartChat(body.Kind, body.Mode, body.SessionID, body.Question)
	if err != nil {
		Fail(c, err, "启动失败")
		return
	}
	Created(c, gin.H{"runId": run.ID})
}

// StartAlertAnalysis 处理 POST /api/v1/ai/alert-analysis：启动一次告警 AI 分析。
//
// 与终端问答共用事件流与取消端点，这里只负责按告警 ID 建立运行。
func (h *AiAPI) StartAlertAnalysis(c *gin.Context) {
	var body struct {
		AlertID uint `json:"alertId"`
	}
	if !BindJSON(c, &body) {
		return
	}
	if body.AlertID == 0 {
		BadRequest(c, "告警 ID 无效")
		return
	}
	run, err := h.service.StartAlertAnalysis(body.AlertID)
	if err != nil {
		Fail(c, err, "启动分析失败")
		return
	}
	Created(c, gin.H{"runId": run.ID})
}

// StartAlertFollowUp 处理 POST /api/v1/ai/alert-analysis/followup：对既有分析追问。
//
// 追问带该告警会话的历史（含上次分析），模型以问答模式回答；不产出新报告。
func (h *AiAPI) StartAlertFollowUp(c *gin.Context) {
	var body struct {
		AlertID  uint   `json:"alertId"`
		Question string `json:"question"`
	}
	if !BindJSON(c, &body) {
		return
	}
	if body.AlertID == 0 {
		BadRequest(c, "告警 ID 无效")
		return
	}
	run, err := h.service.StartAlertFollowUp(body.AlertID, body.Question)
	if err != nil {
		Fail(c, err, "启动追问失败")
		return
	}
	Created(c, gin.H{"runId": run.ID})
}

// ListAnalysisReports 处理 GET /api/v1/ai/analysis-reports?alertId=：
// 某告警的历史分析报告（倒序，含来源与 token 用量）。
func (h *AiAPI) ListAnalysisReports(c *gin.Context) {
	alertID := parseUintQuery(c, "alertId")
	if alertID == 0 {
		BadRequest(c, "alertId 不能为空")
		return
	}
	limit := 1
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	rows, err := h.service.ListAnalysisReports(alertID, limit)
	if err != nil {
		Fail(c, err, "查询分析报告失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// parseUintQuery 解析非负整数查询参数；缺失或非法返回 0。
func parseUintQuery(c *gin.Context, key string) uint {
	var n uint
	for _, ch := range strings.TrimSpace(c.Query(key)) {
		if ch < '0' || ch > '9' {
			return 0
		}
		n = n*10 + uint(ch-'0')
	}
	return n
}

// ExportChatSession 处理 GET /api/v1/ai/chat/export?session=：
// 把一个 AI 会话的历史导出为自包含单文件 HTML（attachment 下载）。
func (h *AiAPI) ExportChatSession(c *gin.Context) {
	session := strings.TrimSpace(c.Query("session"))
	content, err := h.service.ExportSessionReport(session)
	if err != nil {
		Fail(c, err, "导出会话失败")
		return
	}
	// 文件名里的会话键（ssh:42）含冒号，清洗为安全字符。
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, session)
	// 与报告查看一致的严格 CSP：正文含终端/告警数据，禁止脚本与外联。
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", "attachment; filename*=UTF-8''"+rfc5987("ai-session-"+safe+".html"))
	c.Data(http.StatusOK, "text/html; charset=utf-8", content)
}

// StreamChatRun 处理 GET /api/v1/ai/chat/runs/:runid/stream：SSE 事件流。
func (h *AiAPI) StreamChatRun(c *gin.Context) {
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		write(c, http.StatusInternalServerError, "B0001", "当前服务器不支持 SSE", nil)
		return
	}
	run, okRun := h.service.GetChatRun(c.Param("runid"))
	if !okRun {
		write(c, http.StatusNotFound, "A0404", "运行不存在或已结束", nil)
		return
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	events := run.Events()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case ev, open := <-events:
			if !open {
				// 事件通道已关闭：补一个终态帧后结束。
				_, _ = c.Writer.Write([]byte("event: close\ndata: {}\n\n"))
				flusher.Flush()
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(c.Writer, "data: %s\n\n", payload)
			flusher.Flush()
			if ev.Type == "done" || ev.Type == "error" {
				// 终态后再排空残余事件（工具结果等），通道随即由运行侧关闭。
				for {
					select {
					case ev2, open2 := <-events:
						if !open2 {
							_, _ = c.Writer.Write([]byte("event: close\ndata: {}\n\n"))
							flusher.Flush()
							return
						}
						if payload2, err2 := json.Marshal(ev2); err2 == nil {
							_, _ = fmt.Fprintf(c.Writer, "data: %s\n\n", payload2)
							flusher.Flush()
						}
					case <-time.After(3 * time.Second):
						return
					}
				}
			}
		case <-time.After(30 * time.Second):
			_, _ = c.Writer.Write([]byte(": ping\n\n"))
			flusher.Flush()
		}
	}
}

// ApproveChatRun 处理 POST /api/v1/ai/chat/runs/:runid/approval：审批回填。
func (h *AiAPI) ApproveChatRun(c *gin.Context) {
	var body struct {
		Approved bool `json:"approved"`
	}
	if !BindJSON(c, &body) {
		return
	}
	if err := h.service.ApproveChatRun(c.Param("runid"), body.Approved, operatorName(c)); err != nil {
		Fail(c, err, "审批失败")
		return
	}
	OK(c, nil)
}

// CancelChatRun 处理 POST /api/v1/ai/chat/runs/:runid/cancel：取消运行。
func (h *AiAPI) CancelChatRun(c *gin.Context) {
	run, ok := h.service.GetChatRun(c.Param("runid"))
	if !ok {
		OK(c, nil)
		return
	}
	run.Cancel()
	OK(c, nil)
}
