package v1

import (
	"github.com/gin-gonic/gin"

	"github.com/company/monitor-webserver/internal/securitysvc"
)

// SecurityAPI 是主机安全中心的 HTTP 控制器。
//
// 读接口一律登录即可（看清自己机器的问题不需要授权）；任何会改动系统的
// 写操作都叠加独立权限点（security:firewall / security:fim / security:threat）。
type SecurityAPI struct {
	service *securitysvc.Service
	// TriggerAgentScan 触发一次远程基线扫描（经 collector 下发；未装配时返回错误）。
	TriggerAgentScan func(agentID string) error
}

// NewSecurityAPI 创建安全中心控制器。
func NewSecurityAPI(service *securitysvc.Service, trigger func(agentID string) error) *SecurityAPI {
	return &SecurityAPI{service: service, TriggerAgentScan: trigger}
}

// Register 注册安全中心 REST 路由。
func (h *SecurityAPI) Register(group *gin.RouterGroup, guard Guard) {
	// 总览与五模块（只读，评审 P0）：登录记录、防火墙、FIM、威胁等属敏感安全态势，
	// 不再对全体登录用户开放，统一与扫描共用 security:scan 权限点。
	group.GET("/security/overview", guard("security:scan"), h.Overview)
	group.GET("/security/baseline/latest", guard("security:scan"), h.LatestBaseline)
	group.GET("/security/login", guard("security:scan"), h.LoginReport)
	group.GET("/security/firewall", guard("security:scan"), h.FirewallState)
	group.GET("/security/fim/baselines", guard("security:scan"), h.FimBaselines)
	group.GET("/security/fim/events", guard("security:scan"), h.FimEvents)
	group.GET("/security/threats", guard("security:scan"), h.Threats)
	// 多机（远程检查结果，只读）。
	group.GET("/security/agents", guard("security:scan"), h.AgentScans)
	group.GET("/security/agents/:agentId/baseline", guard("security:scan"), h.AgentBaseline)
	// 写操作（独立权限点）。
	group.POST("/security/overview/refresh", guard("security:scan"), h.RefreshOverviewHandler)
	group.POST("/security/baseline/scan", guard("security:scan"), h.RunBaseline)
	group.POST("/security/firewall/port", guard("security:firewall"), h.FirewallPort)
	group.DELETE("/security/firewall/port", guard("security:firewall"), h.DeleteFirewallRule)
	group.POST("/security/firewall/enable", guard("security:firewall"), h.EnableFirewall)
	group.POST("/security/firewall/disable", guard("security:firewall"), h.DisableFirewall)
	group.POST("/security/fim/rebuild", guard("security:fim"), h.RebuildFim)
	group.POST("/security/threats/scan", guard("security:threat"), h.ScanThreats)
	group.POST("/security/threats/:id/resolve", guard("security:threat"), h.ResolveThreat)
	group.POST("/security/agents/:agentId/scan", guard("security:scan"), h.TriggerAgentScanHandler)
}

// Overview 处理 GET /api/v1/security/overview：安全总览快照（瞬时返回，不现场计算）。
// 数据新鲜度见 ScoredAt；重算由后台周期或 POST /security/overview/refresh 触发。
func (h *SecurityAPI) Overview(c *gin.Context) {
	overview, err := h.service.Overview(c.Request.Context())
	if err != nil {
		Fail(c, err, "查询安全总览失败")
		return
	}
	OK(c, overview)
}

// RefreshOverviewHandler 处理 POST /api/v1/security/overview/refresh：
// 管理员手动触发重算（重跑基线体检 + 登录/防火墙分析 + 重新评分，数秒内完成）。
func (h *SecurityAPI) RefreshOverviewHandler(c *gin.Context) {
	overview, err := h.service.RefreshOverview(c.Request.Context())
	if err != nil {
		Fail(c, err, "重新体检失败")
		return
	}
	OK(c, overview)
}

// RunBaseline 处理 POST /api/v1/security/baseline/scan：执行一次基线体检。
func (h *SecurityAPI) RunBaseline(c *gin.Context) {
	scanID, rows, err := h.service.RunBaseline(c.Request.Context())
	if err != nil {
		Fail(c, err, "基线体检失败")
		return
	}
	OK(c, gin.H{"scanId": scanID, "list": rows})
}

// LatestBaseline 处理 GET /api/v1/security/baseline/latest：最新批次体检结果。
func (h *SecurityAPI) LatestBaseline(c *gin.Context) {
	_, rows, err := h.service.LatestBaseline(c.Request.Context())
	if err != nil {
		Fail(c, err, "查询体检结果失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// LoginReport 处理 GET /api/v1/security/login：登录安全分析。
func (h *SecurityAPI) LoginReport(c *gin.Context) {
	report, err := h.service.LoginReport(c.Request.Context())
	if err != nil {
		Fail(c, err, "登录安全分析失败")
		return
	}
	OK(c, report)
}

// FirewallState 处理 GET /api/v1/security/firewall：防火墙状态与规则。
func (h *SecurityAPI) FirewallState(c *gin.Context) {
	state, err := h.service.FirewallState(c.Request.Context())
	if err != nil {
		Fail(c, err, "查询防火墙状态失败")
		return
	}
	OK(c, state)
}

// firewallPortForm 是防火墙端口操作的请求体。
type firewallPortForm struct {
	// Port 端口（1-65535）。
	Port int `json:"port"`
	// Proto 协议：tcp / udp。
	Proto string `json:"proto"`
	// Action 动作：allow / block。
	Action string `json:"action"`
}

// FirewallPort 处理 POST /api/v1/security/firewall/port：放行 / 封禁端口。
func (h *SecurityAPI) FirewallPort(c *gin.Context) {
	var form firewallPortForm
	if !BindJSON(c, &form) {
		return
	}
	if form.Port < 1 || form.Port > 65535 {
		BadRequest(c, "端口范围 1-65535")
		return
	}
	if form.Proto != "tcp" && form.Proto != "udp" {
		BadRequest(c, "协议只支持 tcp / udp")
		return
	}
	var err error
	if form.Action == "block" {
		err = h.service.BlockPort(c.Request.Context(), form.Port, form.Proto)
	} else {
		err = h.service.AllowPort(c.Request.Context(), form.Port, form.Proto)
	}
	if err != nil {
		Fail(c, err, "防火墙操作失败")
		return
	}
	OK(c, nil)
}

// DeleteFirewallRule 处理 DELETE /api/v1/security/firewall/port?port=&proto=：删除端口规则。
func (h *SecurityAPI) DeleteFirewallRule(c *gin.Context) {
	var body firewallPortForm
	if !BindJSON(c, &body) {
		return
	}
	if body.Port < 1 || body.Port > 65535 || (body.Proto != "tcp" && body.Proto != "udp") {
		BadRequest(c, "端口或协议无效")
		return
	}
	if err := h.service.DeleteRule(c.Request.Context(), body.Port, body.Proto); err != nil {
		Fail(c, err, "删除规则失败")
		return
	}
	OK(c, nil)
}

// EnableFirewall 处理 POST /api/v1/security/firewall/enable：启用防火墙（先放行面板端口防锁死）。
func (h *SecurityAPI) EnableFirewall(c *gin.Context) {
	if err := h.service.EnableFirewall(c.Request.Context()); err != nil {
		Fail(c, err, "启用防火墙失败")
		return
	}
	OK(c, nil)
}

// DisableFirewall 处理 POST /api/v1/security/firewall/disable：停用防火墙（iptables 后端不支持）。
func (h *SecurityAPI) DisableFirewall(c *gin.Context) {
	if err := h.service.DisableFirewall(c.Request.Context()); err != nil {
		Fail(c, err, "停用防火墙失败")
		return
	}
	OK(c, nil)
}

// FimBaselines 处理 GET /api/v1/security/fim/baselines：FIM 基线列表。
func (h *SecurityAPI) FimBaselines(c *gin.Context) {
	rows, err := h.service.FimBaselines(c.Request.Context())
	if err != nil {
		Fail(c, err, "查询 FIM 基线失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// RebuildFim 处理 POST /api/v1/security/fim/rebuild：重建基线。
func (h *SecurityAPI) RebuildFim(c *gin.Context) {
	if err := h.service.RebuildFim(c.Request.Context()); err != nil {
		Fail(c, err, "重建基线失败")
		return
	}
	OK(c, nil)
}

// FimEvents 处理 GET /api/v1/security/fim/events：变更事件。
func (h *SecurityAPI) FimEvents(c *gin.Context) {
	page, size := PageParams(c)
	rows, err := h.service.FimChanges(c.Request.Context(), size*page)
	if err != nil {
		Fail(c, err, "查询变更事件失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows), "page": page, "pageSize": size})
}

// Threats 处理 GET /api/v1/security/threats：威胁台账。
func (h *SecurityAPI) Threats(c *gin.Context) {
	rows, err := h.service.Threats(c.Request.Context(), c.Query("status") == "active")
	if err != nil {
		Fail(c, err, "查询威胁失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// ScanThreats 处理 POST /api/v1/security/threats/scan：立即扫描一轮。
func (h *SecurityAPI) ScanThreats(c *gin.Context) {
	findings, err := h.service.RunThreatScan(c.Request.Context())
	if err != nil {
		Fail(c, err, "威胁扫描失败")
		return
	}
	OK(c, gin.H{"list": findings, "total": len(findings)})
}

// ResolveThreat 处理 POST /api/v1/security/threats/:id/resolve：标记已处理。
func (h *SecurityAPI) ResolveThreat(c *gin.Context) {
	id := PathID(c, "id")
	if id <= 0 {
		BadRequest(c, "ID 无效")
		return
	}
	if err := h.service.ResolveThreat(c.Request.Context(), uint(id)); err != nil {
		Fail(c, err, "标记失败")
		return
	}
	OK(c, nil)
}

// AgentScans 处理 GET /api/v1/security/agents：全部纳管主机及其最近扫描结果
// （含未扫描主机与全平台基线均分）。
func (h *SecurityAPI) AgentScans(c *gin.Context) {
	fleet, err := h.service.FleetAgentScans(c.Request.Context())
	if err != nil {
		Fail(c, err, "查询多机体检列表失败")
		return
	}
	platform, err := h.service.PlatformBaselineScore(c.Request.Context())
	if err != nil {
		Fail(c, err, "计算全平台基线得分失败")
		return
	}
	OK(c, gin.H{"list": fleet, "total": len(fleet), "avgScore": platform.AvgScore,
		"scanned": platform.Scanned})
}

// AgentBaseline 处理 GET /api/v1/security/agents/:agentId/baseline：某主机最新基线明细。
func (h *SecurityAPI) AgentBaseline(c *gin.Context) {
	rows, err := h.service.AgentBaseline(c.Request.Context(), c.Param("agentId"))
	if err != nil {
		Fail(c, err, "查询主机基线失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": len(rows)})
}

// TriggerAgentScanHandler 处理 POST /api/v1/security/agents/:agentId/scan：下发远程扫描。
func (h *SecurityAPI) TriggerAgentScanHandler(c *gin.Context) {
	agentID := c.Param("agentId")
	if agentID == "" {
		BadRequest(c, "agentId 不能为空")
		return
	}
	if h.TriggerAgentScan == nil {
		BadRequest(c, "远程扫描通道未装配（collector 地址未配置或 Agent 离线）")
		return
	}
	if err := h.TriggerAgentScan(agentID); err != nil {
		Fail(c, err, "下发远程扫描失败")
		return
	}
	OK(c, nil)
}
