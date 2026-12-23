package v1

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/company/monitor-webserver/internal/ai"
	"github.com/company/monitor-webserver/internal/ai/policy"
)

// ---------------------------------------------------------------------------
// 分级授权：工具权限
// ---------------------------------------------------------------------------

// ToolPermissions 处理 GET /api/v1/ai/tools：工具清单 + 生效策略 + MCP 状态。
func (h *AiAPI) ToolPermissions(c *gin.Context) {
	view, err := h.service.GetToolPermissions()
	if err != nil {
		Fail(c, err, "查询工具权限失败")
		return
	}
	OK(c, view)
}

// UpdateToolPolicy 处理 PUT /api/v1/ai/tools/policy：全量替换按工具覆盖表。
func (h *AiAPI) UpdateToolPolicy(c *gin.Context) {
	var body map[string]string
	if !BindJSON(c, &body) {
		return
	}
	if err := h.service.UpdateToolPolicy(policy.Map(body)); err != nil {
		Fail(c, err, "保存工具策略失败")
		return
	}
	view, err := h.service.GetToolPermissions()
	if err != nil {
		Fail(c, err, "查询工具权限失败")
		return
	}
	OK(c, view)
}

// ListApprovals 处理 GET /api/v1/ai/approvals：审批留痕（审计页）。
func (h *AiAPI) ListApprovals(c *gin.Context) {
	page, size := PageParams(c)
	rows, err := h.service.ListApprovals(size * page)
	if err != nil {
		Fail(c, err, "查询审批记录失败")
		return
	}
	// 简单分页截断（审批量小，直接内存分页）。
	start := (page - 1) * size
	end := start + size
	if start > len(rows) {
		start = len(rows)
	}
	if end > len(rows) {
		end = len(rows)
	}
	OK(c, gin.H{"list": rows[start:end], "total": len(rows), "page": page, "pageSize": size})
}

// ---------------------------------------------------------------------------
// 对外 MCP Server
// ---------------------------------------------------------------------------

// GetMCPServerConfig 处理 GET /api/v1/ai/mcp-server：对外端点配置（含令牌）。
func (h *AiAPI) GetMCPServerConfig(c *gin.Context) {
	cfg, err := h.service.GetMCPServerConfig()
	if err != nil {
		Fail(c, err, "查询 MCP 端点配置失败")
		return
	}
	OK(c, cfg)
}

// UpdateMCPServerConfig 处理 PUT /api/v1/ai/mcp-server：更新对外端点配置。
func (h *AiAPI) UpdateMCPServerConfig(c *gin.Context) {
	var patch ai.MCPServerConfigPatch
	if !BindJSON(c, &patch) {
		return
	}
	cfg, err := h.service.UpdateMCPServerConfig(patch)
	if err != nil {
		Fail(c, err, "保存 MCP 端点配置失败")
		return
	}
	OK(c, cfg)
}

// ---------------------------------------------------------------------------
// 外部 MCP 服务（客户端方向）
// ---------------------------------------------------------------------------

// mcpServerForm 是外部 MCP 服务的创建/编辑请求体。
//
// headersJson 为明文（仅出现在请求里）；编辑时留空表示保持现有请求头不变
// （服务端不回显明文）。
type mcpServerForm struct {
	// Name 服务名。
	Name string `json:"name"`
	// URL 端点地址。
	URL string `json:"url"`
	// HeadersJSON 明文自定义请求头（JSON 数组文本）。
	HeadersJSON string `json:"headersJson"`
	// TimeoutSeconds 请求超时（秒，0 = 默认 30）。
	TimeoutSeconds int `json:"timeoutSeconds"`
	// Enabled 是否启用。
	Enabled bool `json:"enabled"`
	// Remark 备注。
	Remark string `json:"remark"`
}

// toMCPServer 把表单转换为服务层模型。
func (f *mcpServerForm) toMCPServer() *ai.MCPServer {
	return &ai.MCPServer{
		Name:           f.Name,
		URL:            f.URL,
		HeadersJSON:    f.HeadersJSON,
		TimeoutSeconds: f.TimeoutSeconds,
		Enabled:        f.Enabled,
		Remark:         f.Remark,
	}
}

// ListMCPServers 处理 GET /api/v1/ai/mcp：外部 MCP 服务列表
// （headersJson 永不下发，只返回 hasHeaders 标记）。
func (h *AiAPI) ListMCPServers(c *gin.Context) {
	rows, err := h.service.ListMCPServers()
	if err != nil {
		Fail(c, err, "查询外部 MCP 服务失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// CreateMCPServer 处理 POST /api/v1/ai/mcp：新增外部 MCP 服务。
func (h *AiAPI) CreateMCPServer(c *gin.Context) {
	var form mcpServerForm
	if !BindJSON(c, &form) {
		return
	}
	row := form.toMCPServer()
	row.ID = 0
	if msg := ai.ValidateMCPServer(row); msg != "" {
		BadRequest(c, msg)
		return
	}
	if err := h.service.CreateMCPServer(row); err != nil {
		Fail(c, err, "创建外部 MCP 服务失败")
		return
	}
	Created(c, row)
}

// UpdateMCPServer 处理 PUT /api/v1/ai/mcp/:id：编辑外部 MCP 服务。
func (h *AiAPI) UpdateMCPServer(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	var form mcpServerForm
	if !BindJSON(c, &form) {
		return
	}
	row := form.toMCPServer()
	if msg := ai.ValidateMCPServer(row); msg != "" {
		BadRequest(c, msg)
		return
	}
	if err := h.service.UpdateMCPServer(uint(id), row); err != nil {
		Fail(c, err, "更新外部 MCP 服务失败")
		return
	}
	OK(c, nil)
}

// DeleteMCPServer 处理 DELETE /api/v1/ai/mcp/:id：删除外部 MCP 服务。
func (h *AiAPI) DeleteMCPServer(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	if err := h.service.DeleteMCPServer(uint(id)); err != nil {
		Fail(c, err, "删除外部 MCP 服务失败")
		return
	}
	OK(c, nil)
}

// MCPStatuses 处理 GET /api/v1/ai/mcp/status：外部服务连接状态。
func (h *AiAPI) MCPStatuses(c *gin.Context) {
	rows, err := h.service.MCPStatuses()
	if err != nil {
		Fail(c, err, "查询 MCP 连接状态失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// ---------------------------------------------------------------------------
// 对外 MCP 治理：调用审计与审批
// ---------------------------------------------------------------------------

// ListMCPCalls 处理 GET /api/v1/ai/mcp/calls：对外 MCP 调用审计记录。
func (h *AiAPI) ListMCPCalls(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	rows, err := h.service.ListMCPCalls(limit, c.Query("tool"), c.Query("session"))
	if err != nil {
		Fail(c, err, "查询 MCP 调用记录失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// ListMCPApprovals 处理 GET /api/v1/ai/mcp/approvals：待审批的对外 MCP 调用。
func (h *AiAPI) ListMCPApprovals(c *gin.Context) {
	rows, err := h.service.ListPendingMCPApprovals()
	if err != nil {
		Fail(c, err, "查询 MCP 待审批记录失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// DecideMCPApproval 处理 POST /api/v1/ai/mcp/approvals/:id：批准或拒绝一次对外 MCP 调用。
func (h *AiAPI) DecideMCPApproval(c *gin.Context) {
	var body struct {
		Approved bool `json:"approved"`
	}
	if !BindJSON(c, &body) {
		return
	}
	if err := h.service.DecideMCPApproval(c.Param("id"), body.Approved, operatorName(c)); err != nil {
		Fail(c, err, "处理 MCP 审批失败")
		return
	}
	OK(c, nil)
}

// ---------------------------------------------------------------------------
// 报告
// ---------------------------------------------------------------------------

// ListReports 处理 GET /api/v1/ai/reports：归档报告列表。
func (h *AiAPI) ListReports(c *gin.Context) {
	rows, err := h.service.ListReports()
	if err != nil {
		Fail(c, err, "查询报告列表失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// writeReport 以 inline / attachment 输出报告内容。
func (h *AiAPI) writeReport(c *gin.Context, disposition string) {
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		BadRequest(c, "name 不能为空")
		return
	}
	content, err := h.service.ReadReport(name)
	if err != nil {
		write(c, http.StatusNotFound, "A0404", "报告不存在或路径非法", nil)
		return
	}
	filename := pathBase(name)
	// 严格 CSP：报告正文含主机数据，禁止任何脚本与外联（第二道防线）。
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", disposition+"; filename*=UTF-8''"+rfc5987(filename))
	if strings.HasSuffix(strings.ToLower(filename), ".md") {
		c.Data(http.StatusOK, "text/markdown; charset=utf-8", content)
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", content)
}

// ViewReport 处理 GET /api/v1/ai/reports/view?name=：浏览器内直接渲染。
func (h *AiAPI) ViewReport(c *gin.Context) {
	h.writeReport(c, "inline")
}

// DownloadReport 处理 GET /api/v1/ai/reports/download?name=：强制下载。
func (h *AiAPI) DownloadReport(c *gin.Context) {
	h.writeReport(c, "attachment")
}

// pathBase 取相对路径的文件名部分（正反斜杠都识别）。
func pathBase(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		name = name[idx+1:]
	}
	return name
}

// rfc5987 按 RFC 5987 编码文件名（Content-Disposition 扩展参数）。
func rfc5987(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '.' || r == '_' {
			b.WriteRune(r)
			continue
		}
		for _, by := range []byte(string(r)) {
			b.WriteString("%")
			const hex = "0123456789ABCDEF"
			b.WriteByte(hex[by>>4])
			b.WriteByte(hex[by&0x0f])
		}
	}
	return b.String()
}
