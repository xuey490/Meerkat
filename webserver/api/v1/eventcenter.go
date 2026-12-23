package v1

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/eventcenter"
	"github.com/company/monitor-webserver/internal/util"
)

// EventCenterAPI 是事件中心的 HTTP 控制器。
//
// 路由约定与其它模块一致：读接口 view 权限、处置动作 act 权限、
// 策略/保留/急停等配置写 config 权限。
type EventCenterAPI struct {
	// ec 事件中心服务。
	ec *eventcenter.Service
}

// NewEventCenterAPI 创建事件中心控制器。
func NewEventCenterAPI(ec *eventcenter.Service) *EventCenterAPI {
	return &EventCenterAPI{ec: ec}
}

// 事件中心的权限标识（与 006_eventcenter_menu_seed.sql 的 slug 一致）。
const (
	permEventCenterView       = "monitor:eventcenter:view"
	permEventCenterAct        = "monitor:eventcenter:act"
	permEventCenterConfig     = "monitor:eventcenter:config"
	permEventCenterDelete     = "monitor:eventcenter:delete"
	permEventCenterQuarantine = "monitor:eventcenter:quarantine"
	permEventCenterBlock      = "monitor:eventcenter:block"
	permEventCenterFreeze     = "monitor:eventcenter:freeze"
)

// Register 注册事件中心路由。
//
// 参数 Parameters:
//   - group (*gin.RouterGroup): 已挂载登录鉴权中间件的路由组。
//   - guard (Guard): 按权限标识生成中间件。
func (h *EventCenterAPI) Register(group *gin.RouterGroup, guard Guard) {
	view := guard(permEventCenterView)
	act := guard(permEventCenterAct)
	config := guard(permEventCenterConfig)
	// 处置动作与删除单独授权（菜单 1113-1116）：能看事件不等于能隔离/封禁/冻结，更不等于能删记录。
	del := guard(permEventCenterDelete)
	quarantinePerm := guard(permEventCenterQuarantine)
	blockPerm := guard(permEventCenterBlock)
	freezePerm := guard(permEventCenterFreeze)

	group.GET("/eventcenter/stats", view, h.Stats)
	group.GET("/eventcenter/agent-home", view, h.AgentHome)
	group.GET("/eventcenter/facets", view, h.Facets)
	group.GET("/eventcenter/agents", view, h.AgentOptions)
	group.GET("/eventcenter/capabilities", view, h.Capabilities)
	group.GET("/eventcenter/signals", view, h.Signals)
	group.POST("/eventcenter/signals/ingest", act, h.Ingest)
	// 列表多选删除：路径参数为逗号分隔的主键（与系统模块的批量删除契约一致）。
	group.DELETE("/eventcenter/signals/:ids", del, h.DeleteSignals)
	group.GET("/eventcenter/incidents", view, h.Incidents)
	group.GET("/eventcenter/incidents/:id", view, h.Incident)
	group.DELETE("/eventcenter/incidents/:ids", del, h.DeleteIncidents)
	group.GET("/eventcenter/incidents/:id/members", view, h.Members)
	group.GET("/eventcenter/incidents/:id/report", view, h.IncidentReport)
	group.POST("/eventcenter/incidents/:id/report", act, h.GenerateIncidentReport)
	group.POST("/eventcenter/incidents/:id/ignore", act, h.Ignore)
	group.POST("/eventcenter/incidents/:id/takeover", act, h.Takeover)
	group.POST("/eventcenter/incidents/:id/feedback", act, h.Feedback)
	group.POST("/eventcenter/incidents/:id/resolve", act, h.Resolve)
	// 人工回滚本次处置的可逆动作（隔离还原/封禁解封/冻结恢复），逆序执行。
	group.POST("/eventcenter/incidents/:id/rollback", act, h.Rollback)
	// 审批挂起运行的待确认动作：approved=true 执行并续跑，false 拒绝并收尾。
	group.POST("/eventcenter/incidents/:id/approve", act, h.Approve)
	// 影子复核：手动触发一次 + 报表；token 配额读取/保存。
	group.POST("/eventcenter/incidents/:id/shadow-review", act, h.ShadowReview)
	group.GET("/eventcenter/shadow-report", view, h.ShadowReportHandler)
	group.GET("/eventcenter/token-budget", view, h.TokenBudget)
	group.PUT("/eventcenter/token-budget", config, h.UpdateTokenBudget)
	// 处置动作：隔离 / 封禁 / 冻结 / 恢复，全部经 SSH 在目标主机执行并留痕。
	group.POST("/eventcenter/incidents/:id/quarantine", quarantinePerm, h.Quarantine)
	group.POST("/eventcenter/incidents/:id/block", blockPerm, h.BlockIP)
	group.POST("/eventcenter/incidents/:id/freeze", freezePerm, h.Freeze)
	group.POST("/eventcenter/incidents/:id/resume", freezePerm, h.Resume)
	group.POST("/eventcenter/quarantine/:id/restore", quarantinePerm, h.RestoreQuarantine)
	group.DELETE("/eventcenter/quarantine/:id", quarantinePerm, h.DeleteQuarantine)
	group.GET("/eventcenter/blocks", view, h.Blocks)
	group.DELETE("/eventcenter/blocks/:id", blockPerm, h.UnblockIP)
	group.GET("/eventcenter/actions", view, h.Actions)
	group.DELETE("/eventcenter/actions/:ids", del, h.DeleteActions)
	group.GET("/eventcenter/quarantine", view, h.QuarantineList)
	group.GET("/eventcenter/campaigns", view, h.Campaigns)
	group.GET("/eventcenter/campaigns/:id", view, h.Campaign)
	group.DELETE("/eventcenter/campaigns/:ids", del, h.DeleteCampaigns)

	group.GET("/eventcenter/policies", view, h.Policies)
	group.POST("/eventcenter/policies", config, h.CreatePolicy)
	group.PUT("/eventcenter/policies/:id", config, h.UpdatePolicy)
	group.DELETE("/eventcenter/policies/:id", del, h.DeletePolicy)

	group.GET("/eventcenter/settings", view, h.Settings)
	group.PUT("/eventcenter/noise-settings", config, h.UpdateNoiseSettings)
	group.GET("/eventcenter/retention", view, h.Retention)
	group.PUT("/eventcenter/retention", config, h.UpdateRetention)
	group.POST("/eventcenter/retention/purge", config, h.PurgeRetention)
	group.POST("/eventcenter/reset", config, h.Reset)
	group.POST("/eventcenter/pause", config, h.Pause)
}

// listQuery 从请求参数解析列表查询条件。
func (h *EventCenterAPI) listQuery(c *gin.Context) eventcenter.ListQuery {
	page, size := PageParams(c)
	return eventcenter.ListQuery{
		AgentID:  strings.TrimSpace(c.Query("agentId")),
		Status:   strings.TrimSpace(c.Query("status")),
		Family:   strings.TrimSpace(c.Query("family")),
		Severity: strings.TrimSpace(c.Query("severity")),
		Kind:     strings.TrimSpace(c.Query("kind")),
		Tool:     strings.TrimSpace(c.Query("tool")),
		Verdict:  strings.TrimSpace(c.Query("verdict")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Page:     page,
		Size:     size,
	}
}

// parseStringIDList 解析逗号分隔的字符串主键（事件 / 攻击链 / 信号），去空白并去重。
func parseStringIDList(raw string) []string {
	parts := strings.Split(raw, ",")
	ids := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

// parseUintIDList 解析逗号分隔的整数主键（动作 / 策略 / 隔离 / 封禁）。
func parseUintIDList(raw string) []uint {
	nums := util.ParseIDList(raw)
	out := make([]uint, 0, len(nums))
	for _, n := range nums {
		out = append(out, uint(n))
	}
	return out
}

// DeleteSignals 处理 DELETE /eventcenter/signals/:ids：批量删除信号流记录。
func (h *EventCenterAPI) DeleteSignals(c *gin.Context) {
	ids := parseStringIDList(c.Param("ids"))
	if len(ids) == 0 {
		BadRequest(c, "信号 ID 无效")
		return
	}
	removed, err := h.ec.DeleteSignals(ids)
	if err != nil {
		Fail(c, err, "删除信号失败")
		return
	}
	OK(c, gin.H{"removed": removed})
}

// DeleteIncidents 处理 DELETE /eventcenter/incidents/:ids：批量删除事件。
func (h *EventCenterAPI) DeleteIncidents(c *gin.Context) {
	ids := parseStringIDList(c.Param("ids"))
	if len(ids) == 0 {
		BadRequest(c, "事件 ID 无效")
		return
	}
	removed, err := h.ec.DeleteIncidents(ids)
	if err != nil {
		Fail(c, err, "删除事件失败")
		return
	}
	OK(c, gin.H{"removed": removed})
}

// DeleteActions 处理 DELETE /eventcenter/actions/:ids：批量删除动作审计记录。
func (h *EventCenterAPI) DeleteActions(c *gin.Context) {
	ids := parseUintIDList(c.Param("ids"))
	if len(ids) == 0 {
		BadRequest(c, "动作审计 ID 无效")
		return
	}
	removed, err := h.ec.DeleteActions(ids)
	if err != nil {
		Fail(c, err, "删除动作审计失败")
		return
	}
	OK(c, gin.H{"removed": removed})
}

// DeleteCampaigns 处理 DELETE /eventcenter/campaigns/:ids：批量删除攻击链。
func (h *EventCenterAPI) DeleteCampaigns(c *gin.Context) {
	ids := parseStringIDList(c.Param("ids"))
	if len(ids) == 0 {
		BadRequest(c, "攻击链 ID 无效")
		return
	}
	removed, err := h.ec.DeleteCampaigns(ids)
	if err != nil {
		Fail(c, err, "删除攻击链失败")
		return
	}
	OK(c, gin.H{"removed": removed})
}

// AgentOptions 处理 GET /api/v1/eventcenter/agents：主机下拉选项。
//
// 服务器详情页入口固定主机；事件中心页提供「全部主机」切换，选项来自 agents 表。
func (h *EventCenterAPI) AgentOptions(c *gin.Context) {
	type option struct {
		ID          string `json:"id"`
		Hostname    string `json:"hostname"`
		CurrentIP   string `json:"currentIp"`
		OnlineState string `json:"onlineState"`
	}
	var rows []option
	if err := h.ec.DB().Table("agents").
		Select("id, hostname, current_ip, online_state").
		Order("hostname").Limit(500).Scan(&rows).Error; err != nil {
		Fail(c, err, "查询主机列表失败")
		return
	}
	OK(c, gin.H{"list": rows})
}

// AgentHome 处理 GET /api/v1/eventcenter/agent-home：自主运行概览。
func (h *EventCenterAPI) AgentHome(c *gin.Context) {
	home, err := h.ec.AgentHome(strings.TrimSpace(c.Query("agentId")))
	if err != nil {
		Fail(c, err, "查询运行概览失败")
		return
	}
	OK(c, home)
}

// Stats 处理 GET /api/v1/eventcenter/stats：看板 KPI。
func (h *EventCenterAPI) Stats(c *gin.Context) {
	st, err := h.ec.Stats(c.Query("agentId"))
	if err != nil {
		Fail(c, err, "查询事件中心统计失败")
		return
	}
	OK(c, st)
}

// Facets 处理 GET /api/v1/eventcenter/facets：筛选分面与词汇表。
func (h *EventCenterAPI) Facets(c *gin.Context) {
	out, err := h.ec.Facets(c.Query("agentId"))
	if err != nil {
		Fail(c, err, "查询事件分面失败")
		return
	}
	OK(c, out)
}

// Signals 处理 GET /api/v1/eventcenter/signals：信号流。
func (h *EventCenterAPI) Signals(c *gin.Context) {
	res, err := h.ec.Signals(h.listQuery(c))
	if err != nil {
		Fail(c, err, "查询信号失败")
		return
	}
	OK(c, res)
}

// Capabilities 处理 GET /api/v1/eventcenter/capabilities?agentId=：感知信号能力表。
//
// 信号流筛选器据此禁用当前主机上不可用的类型并给出原因（对齐 OpsMini 的
// Capabilities 语义）：让「没有数据」与「没人采集」可区分。
func (h *EventCenterAPI) Capabilities(c *gin.Context) {
	list, err := h.ec.Capabilities(c.Query("agentId"))
	if err != nil {
		Fail(c, err, "查询感知能力失败")
		return
	}
	OK(c, gin.H{"list": list})
}

// Ingest 处理 POST /api/v1/eventcenter/signals/ingest：手工/外部投递信号。
//
// 供联调与将来 monitor-agent 上报使用；参数与 Signal 模型一致。
func (h *EventCenterAPI) Ingest(c *gin.Context) {
	var in eventcenter.Signal
	if !BindJSON(c, &in) {
		return
	}
	if strings.TrimSpace(in.Subject) == "" || strings.TrimSpace(in.Family) == "" {
		BadRequest(c, "subject 与 family 不能为空")
		return
	}
	if in.Severity == "" {
		in.Severity = eventcenter.SeverityInfo
	}
	if in.Source == "" {
		in.Source = "api"
	}
	h.ec.Publish(in)
	OK(c, gin.H{"accepted": true})
}

// Incidents 处理 GET /api/v1/eventcenter/incidents：事件列表。
func (h *EventCenterAPI) Incidents(c *gin.Context) {
	res, err := h.ec.Incidents(h.listQuery(c))
	if err != nil {
		Fail(c, err, "查询事件失败")
		return
	}
	OK(c, res)
}

// Incident 处理 GET /api/v1/eventcenter/incidents/:id：事件详情。
func (h *EventCenterAPI) Incident(c *gin.Context) {
	detail, err := h.ec.Incident(c.Param("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "查询事件详情失败")
		return
	}
	// 攻击链环节 → 来源场景（详情弹窗的环节 chips 小标用）。
	if detail.Incident.CampaignID != "" {
		OK(c, gin.H{
			"incident":        detail.Incident,
			"signals":         detail.Signals,
			"actions":         detail.Actions,
			"runs":            detail.Runs,
			"campaign":        detail.Campaign,
			"quarantine":      detail.Quarantine,
			"blocks":          detail.Blocks,
			"campaignSources": h.ec.CampaignSources([]string{detail.Incident.CampaignID}),
		})
		return
	}
	OK(c, detail)
}

// Members 处理 GET /api/v1/eventcenter/incidents/:id/members：聚合成员列表。
func (h *EventCenterAPI) Members(c *gin.Context) {
	members, total, err := h.ec.IncidentMembers(c.Param("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "查询事件成员失败")
		return
	}
	OK(c, gin.H{"members": members, "total": total})
}

// Ignore 处理 POST /api/v1/eventcenter/incidents/:id/ignore：人工忽略。
func (h *EventCenterAPI) Ignore(c *gin.Context) {
	var req struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)
	by := CurrentUser(c).Username
	if err := h.ec.Ignore(c.Param("id"), req.Note, by); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "忽略事件失败")
		return
	}
	OK(c, gin.H{"status": "ignored"})
}

// Takeover 处理 POST /api/v1/eventcenter/incidents/:id/takeover：人工接管。
func (h *EventCenterAPI) Takeover(c *gin.Context) {
	if err := h.ec.Takeover(c.Param("id"), CurrentUser(c).Username); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "接管事件失败")
		return
	}
	OK(c, gin.H{"status": "taken_over"})
}

// Feedback 处理 POST /api/v1/eventcenter/incidents/:id/feedback：人工判定。
func (h *EventCenterAPI) Feedback(c *gin.Context) {
	var req struct {
		Verdict string `json:"verdict"`
		Note    string `json:"note"`
	}
	if !BindJSON(c, &req) {
		return
	}
	if err := h.ec.Feedback(c.Param("id"), req.Verdict, req.Note, CurrentUser(c).Username); err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, gin.H{"status": "recorded"})
}

// Resolve 处理 POST /api/v1/eventcenter/incidents/:id/resolve：人工标记已处置。
func (h *EventCenterAPI) Resolve(c *gin.Context) {
	var req struct {
		Summary string `json:"summary"`
	}
	_ = c.ShouldBindJSON(&req)
	if err := h.ec.Resolve(c.Param("id"), req.Summary, CurrentUser(c).Username); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "标记处置完成失败")
		return
	}
	OK(c, gin.H{"status": "resolved"})
}

// Rollback 处理 POST /api/v1/eventcenter/incidents/:id/rollback：人工回滚本次处置。
func (h *EventCenterAPI) Rollback(c *gin.Context) {
	report, err := h.ec.RollbackIncident(c.Param("id"), CurrentUser(c).Username)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "回滚处置失败")
		return
	}
	OK(c, report)
}

// Approve 处理 POST /api/v1/eventcenter/incidents/:id/approve：审批待确认动作并续跑。
func (h *EventCenterAPI) Approve(c *gin.Context) {
	var req struct {
		Approved bool `json:"approved"`
	}
	_ = c.ShouldBindJSON(&req)
	res, err := h.ec.ApproveIncident(c.Param("id"), req.Approved, CurrentUser(c).Username)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "审批续跑失败")
		return
	}
	OK(c, res)
}

// Quarantine 处理 POST /api/v1/eventcenter/incidents/:id/quarantine：隔离文件。
func (h *EventCenterAPI) Quarantine(c *gin.Context) {
	var req struct {
		Path   string `json:"path"`
		Reason string `json:"reason"`
	}
	if !BindJSON(c, &req) {
		return
	}
	if strings.TrimSpace(req.Path) == "" {
		BadRequest(c, "path 不能为空")
		return
	}
	item, err := h.ec.DoQuarantine(c.Param("id"), req.Path, req.Reason, CurrentUser(c).Username)
	if err != nil {
		Fail(c, err, "隔离文件失败")
		return
	}
	OK(c, item)
}

// BlockIP 处理 POST /api/v1/eventcenter/incidents/:id/block：临时封禁 IP。
func (h *EventCenterAPI) BlockIP(c *gin.Context) {
	var req struct {
		IP         string `json:"ip"`
		Reason     string `json:"reason"`
		TTLMinutes int    `json:"ttlMinutes"`
	}
	if !BindJSON(c, &req) {
		return
	}
	if strings.TrimSpace(req.IP) == "" {
		BadRequest(c, "ip 不能为空")
		return
	}
	rec, err := h.ec.DoBlockIP(c.Param("id"), req.IP, req.Reason, CurrentUser(c).Username,
		time.Duration(req.TTLMinutes)*time.Minute)
	if err != nil {
		Fail(c, err, "封禁 IP 失败")
		return
	}
	OK(c, rec)
}

// Freeze 处理 POST /eventcenter/incidents/:id/freeze：冻结进程。
func (h *EventCenterAPI) Freeze(c *gin.Context) {
	var req struct {
		Pattern string `json:"pattern"`
	}
	if !BindJSON(c, &req) {
		return
	}
	out, err := h.ec.DoFreeze(c.Param("id"), req.Pattern, CurrentUser(c).Username)
	if err != nil {
		Fail(c, err, "冻结进程失败")
		return
	}
	OK(c, gin.H{"output": out})
}

// Resume 处理 POST /eventcenter/incidents/:id/resume：恢复进程。
func (h *EventCenterAPI) Resume(c *gin.Context) {
	var req struct {
		Pattern string `json:"pattern"`
	}
	if !BindJSON(c, &req) {
		return
	}
	out, err := h.ec.DoResume(c.Param("id"), req.Pattern, CurrentUser(c).Username)
	if err != nil {
		Fail(c, err, "恢复进程失败")
		return
	}
	OK(c, gin.H{"output": out})
}

// QuarantineList 处理 GET /eventcenter/quarantine：隔离记录分页。
func (h *EventCenterAPI) QuarantineList(c *gin.Context) {
	res, err := h.ec.QuarantineList(h.listQuery(c))
	if err != nil {
		Fail(c, err, "查询隔离记录失败")
		return
	}
	OK(c, res)
}

// RestoreQuarantine 处理 POST /eventcenter/quarantine/:id/restore：还原隔离文件。
func (h *EventCenterAPI) RestoreQuarantine(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		BadRequest(c, "隔离记录 ID 无效")
		return
	}
	item, err := h.ec.UndoQuarantine(uint(id), CurrentUser(c).Username)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "隔离记录不存在")
			return
		}
		Fail(c, err, "还原隔离文件失败")
		return
	}
	OK(c, item)
}

// DeleteQuarantine 处理 DELETE /eventcenter/quarantine/:id：删除隔离记录（支持逗号分隔的批量 ID）。
func (h *EventCenterAPI) DeleteQuarantine(c *gin.Context) {
	ids := parseUintIDList(c.Param("id"))
	if len(ids) == 0 {
		BadRequest(c, "隔离记录 ID 无效")
		return
	}
	withFile := c.Query("withFile") == "1" || strings.EqualFold(c.Query("withFile"), "true")
	removed, err := h.ec.DeleteQuarantineBatch(ids, withFile, CurrentUser(c).Username)
	if err != nil {
		Fail(c, err, "删除隔离记录失败")
		return
	}
	OK(c, gin.H{"deleted": true, "removed": removed})
}

// Blocks 处理 GET /eventcenter/blocks：封禁记录。
func (h *EventCenterAPI) Blocks(c *gin.Context) {
	active := c.Query("active") == "1"
	res, err := h.ec.Blocks(h.listQuery(c), active)
	if err != nil {
		Fail(c, err, "查询封禁记录失败")
		return
	}
	OK(c, res)
}

// UnblockIP 处理 DELETE /eventcenter/blocks/:id：删除封禁记录（支持逗号分隔的批量 ID）。
//
// 仍在生效中的封禁会先解封再删记录；单条删除与批量删除走同一入口。
func (h *EventCenterAPI) UnblockIP(c *gin.Context) {
	ids := parseUintIDList(c.Param("id"))
	if len(ids) == 0 {
		BadRequest(c, "封禁记录 ID 无效")
		return
	}
	removed, err := h.ec.DeleteBlocks(ids, CurrentUser(c).Username)
	if err != nil && removed == 0 {
		Fail(c, err, "删除封禁记录失败")
		return
	}
	OK(c, gin.H{"deleted": true, "removed": removed, "failed": len(ids) - int(removed)})
}

// Actions 处理 GET /eventcenter/actions：动作审计。
func (h *EventCenterAPI) Actions(c *gin.Context) {
	res, err := h.ec.Actions(h.listQuery(c))
	if err != nil {
		Fail(c, err, "查询动作审计失败")
		return
	}
	OK(c, res)
}

// Campaigns 处理 GET /eventcenter/campaigns：攻击链列表。
func (h *EventCenterAPI) Campaigns(c *gin.Context) {
	res, err := h.ec.CampaignList(h.listQuery(c))
	if err != nil {
		Fail(c, err, "查询攻击链失败")
		return
	}
	ids := make([]string, 0, len(res.List))
	for i := range res.List {
		ids = append(ids, res.List[i].ID)
	}
	// sources：覆盖环节 → 来源场景（前端环节 chips 的小标，对齐 OpsMini）。
	OK(c, gin.H{"list": res.List, "total": res.Total, "sources": h.ec.CampaignSources(ids)})
}

// Campaign 处理 GET /eventcenter/campaigns/:id：攻击链详情。
func (h *EventCenterAPI) Campaign(c *gin.Context) {
	camp, incs, err := h.ec.Campaign(c.Param("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "攻击链不存在")
			return
		}
		Fail(c, err, "查询攻击链详情失败")
		return
	}
	OK(c, gin.H{
		"campaign":  camp,
		"incidents": incs,
		"sources":   h.ec.CampaignSources([]string{camp.ID}),
	})
}

// Policies 处理 GET /eventcenter/policies：策略列表。
func (h *EventCenterAPI) Policies(c *gin.Context) {
	list, err := h.ec.Engine.List()
	if err != nil {
		Fail(c, err, "查询策略失败")
		return
	}
	OK(c, list)
}

// CreatePolicy 处理 POST /eventcenter/policies：新建策略。
func (h *EventCenterAPI) CreatePolicy(c *gin.Context) {
	var in eventcenter.TriggerPolicy
	if !BindJSON(c, &in) {
		return
	}
	p, err := h.ec.Engine.Create(in)
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, p)
}

// UpdatePolicy 处理 PUT /eventcenter/policies/:id：更新策略。
func (h *EventCenterAPI) UpdatePolicy(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		BadRequest(c, "策略 ID 无效")
		return
	}
	var in eventcenter.TriggerPolicy
	if !BindJSON(c, &in) {
		return
	}
	p, err := h.ec.Engine.Update(uint(id), in)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "策略不存在")
			return
		}
		BadRequest(c, err.Error())
		return
	}
	OK(c, p)
}

// DeletePolicy 处理 DELETE /eventcenter/policies/:id：删除策略（支持逗号分隔的批量 ID）。
func (h *EventCenterAPI) DeletePolicy(c *gin.Context) {
	ids := parseUintIDList(c.Param("id"))
	if len(ids) == 0 {
		BadRequest(c, "策略 ID 无效")
		return
	}
	removed, err := h.ec.DeletePolicies(ids)
	if err != nil {
		Fail(c, err, "删除策略失败")
		return
	}
	OK(c, gin.H{"deleted": true, "removed": removed})
}

// Settings 处理 GET /eventcenter/settings：降噪设置 + 保留策略 + 运行状态。
func (h *EventCenterAPI) Settings(c *gin.Context) {
	OK(c, gin.H{
		"noise":     h.ec.GetNoiseSettings(),
		"retention": h.ec.Retention,
		"stats":     h.ec.RetentionStats(),
		"paused":    h.ec.Paused(),
		"learning":  h.ec.Learning(),
		"enabled":   h.ec.Enabled(),
	})
}

// UpdateNoiseSettings 处理 PUT /eventcenter/noise-settings：保存降噪设置。
func (h *EventCenterAPI) UpdateNoiseSettings(c *gin.Context) {
	var req eventcenter.NoiseSettings
	if !BindJSON(c, &req) {
		return
	}
	if err := h.ec.UpdateNoiseSettings(req); err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, req)
}

// Retention 处理 GET /eventcenter/retention：保留策略与各表统计。
func (h *EventCenterAPI) Retention(c *gin.Context) {
	OK(c, gin.H{"policy": h.ec.Retention, "stats": h.ec.RetentionStats()})
}

// UpdateRetention 处理 PUT /eventcenter/retention：保存保留策略。
func (h *EventCenterAPI) UpdateRetention(c *gin.Context) {
	var in eventcenter.RetentionPolicy
	if !BindJSON(c, &in) {
		return
	}
	if err := h.ec.SetRetention(in); err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, gin.H{"policy": h.ec.Retention})
}

// PurgeRetention 处理 POST /eventcenter/retention/purge：清理过期数据。
func (h *EventCenterAPI) PurgeRetention(c *gin.Context) {
	var req struct {
		What   string `json:"what"`
		DryRun bool   `json:"dryRun"`
	}
	_ = c.ShouldBindJSON(&req)
	res, err := h.ec.Purge(req.What, req.DryRun)
	if err != nil {
		Fail(c, err, "清理过期数据失败")
		return
	}
	OK(c, res)
}

// Reset 处理 POST /eventcenter/reset：清空事件历史。
func (h *EventCenterAPI) Reset(c *gin.Context) {
	var req struct {
		Scope   string `json:"scope"`
		DryRun  bool   `json:"dryRun"`
		Confirm string `json:"confirm"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Scope == "" {
		req.Scope = "all"
	}
	if !req.DryRun && req.Confirm != "RESET" {
		BadRequest(c, "需要确认：confirm 必须为 RESET")
		return
	}
	res, err := h.ec.Reset(req.Scope, req.DryRun)
	if err != nil {
		Fail(c, err, "清空事件历史失败")
		return
	}
	OK(c, res)
}

// Pause 处理 POST /eventcenter/pause：全局急停（只读）。
func (h *EventCenterAPI) Pause(c *gin.Context) {
	var req struct {
		Paused bool `json:"paused"`
	}
	_ = c.ShouldBindJSON(&req)
	h.ec.Pause(req.Paused)
	OK(c, gin.H{"paused": req.Paused})
}

// IncidentReport 处理 GET /eventcenter/incidents/:id/report：事件报告元信息。
//
// 返回归档报告的相对路径与打开/下载 URL（沿用 /ai/reports 的归档端点，
// 前端以 fetch-blob 方式打开，不新增查询串鉴权面）。reportRel 为空表示
// 尚未生成过报告（可调 POST 生成本端点的 POST 版本）。
func (h *EventCenterAPI) IncidentReport(c *gin.Context) {
	var inc eventcenter.Incident
	if err := h.ec.DB().First(&inc, "id = ?", c.Param("id")).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "查询事件失败")
		return
	}
	resp := gin.H{
		"reportRel":   inc.ReportRel,
		"sessionId":   inc.SessionID,
		"viewUrl":     "",
		"downloadUrl": "",
	}
	if inc.ReportRel != "" {
		resp["viewUrl"] = "/api/v1/ai/reports/view?name=" + url.QueryEscape(inc.ReportRel)
		resp["downloadUrl"] = "/api/v1/ai/reports/download?name=" + url.QueryEscape(inc.ReportRel)
	}
	OK(c, resp)
}

// GenerateIncidentReport 处理 POST /eventcenter/incidents/:id/report：手动生成报告。
//
// 对没有报告的事件补一次只读深度分析（shadow 语义，写审计与运行记录）；
// 已有报告时为重新生成（覆盖事件上的路径引用，归档文件按时间戳并存）。
func (h *EventCenterAPI) GenerateIncidentReport(c *gin.Context) {
	run, err := h.ec.RunManualReport(c.Param("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "生成报告失败")
		return
	}
	OK(c, gin.H{
		"runId":     run.ID,
		"status":    run.Status,
		"sessionId": run.SessionID,
		"summary":   run.Summary,
		"reportRel": run.ReportRel,
	})
}

// ShadowReview 处理 POST /eventcenter/incidents/:id/shadow-review：手动影子复核。
func (h *EventCenterAPI) ShadowReview(c *gin.Context) {
	review := h.ec.ReviewShadow(c.Param("id"))
	if review == nil {
		NotFound(c, "事件不存在")
		return
	}
	OK(c, review)
}

// ShadowReport 处理 GET /eventcenter/shadow-report：影子复核结果列表 + 近 7 天判定计数。
func (h *EventCenterAPI) ShadowReportHandler(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	rows, err := h.ec.ShadowReport(limit)
	if err != nil {
		Fail(c, err, "查询影子复核结果失败")
		return
	}
	OK(c, gin.H{"list": rows, "stats": h.ec.ShadowStats7d()})
}

// TokenBudget 处理 GET /eventcenter/token-budget：自主处置 token 配额视图。
func (h *EventCenterAPI) TokenBudget(c *gin.Context) {
	OK(c, gin.H{
		"dailyLimit": h.ec.TokenDailyLimit(),
		"usedToday":  h.ec.TokenUsageToday(),
	})
}

// UpdateTokenBudget 处理 PUT /eventcenter/token-budget：保存每日 token 配额。
func (h *EventCenterAPI) UpdateTokenBudget(c *gin.Context) {
	var req struct {
		DailyLimit int `json:"dailyLimit"`
	}
	if !BindJSON(c, &req) {
		return
	}
	if err := h.ec.SetTokenDailyLimit(req.DailyLimit); err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, gin.H{"dailyLimit": req.DailyLimit})
}
