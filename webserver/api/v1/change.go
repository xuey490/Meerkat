package v1

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/apperr"
	"github.com/company/monitor-webserver/internal/change"
	"github.com/company/monitor-webserver/internal/util"
)

// ChangeAPI 是变更感知模块的 HTTP 控制器。
//
// 路由前缀用 /monitor/change（而不是报告里写的 /change）：与既有监控模块
// 保持同一命名空间，权限标识也统一挂在 monitor:change:* 下。
//
// 路径设计上把静态段（events/stats/timeline/verify/ignore/settings）放在
// /monitor/change 之下，而把带参数的详情放在 /monitor/change/events/:id，
// 避免 Gin 在同一层级同时出现静态段与参数段导致的匹配歧义。
type ChangeAPI struct {
	// changes 变更服务。
	changes *change.Service
	// pushSettings 把保存后的采集设置下发到在线 Agent（nil 表示未配置 Collector）。
	pushSettings func(agentID string, settings change.Settings) (int, int)
}

// NewChangeAPI 创建变更控制器。
//
// 参数 Parameters:
//   - service (*change.Service): 变更服务。
//
// 返回 Returns:
//   - api (*ChangeAPI): 控制器。
func NewChangeAPI(service *change.Service, push func(agentID string, settings change.Settings) (int, int)) *ChangeAPI {
	return &ChangeAPI{changes: service, pushSettings: push}
}

// Register 注册变更相关路由。
//
// 参数 Parameters:
//   - group (*gin.RouterGroup): 已挂载登录鉴权中间件的路由组。
//   - guard (Guard): 按权限标识生成中间件。
func (h *ChangeAPI) Register(group *gin.RouterGroup, guard Guard) {
	view := guard("monitor:change:view")
	act := guard("monitor:change:act")
	config := guard("monitor:change:config")
	del := guard("monitor:change:delete")

	group.GET("/monitor/change/events", view, h.List)
	group.GET("/monitor/change/events/:id", view, h.Detail)
	group.GET("/monitor/change/events/:id/related", view, h.Related)
	// 批量删除变更记录：事件 ID 只在单个 Agent 内唯一（复合主键），
	// 所以走请求体传 agentId + id 对，而不是只按 ID 删。
	group.DELETE("/monitor/change/events", del, h.DeleteEvents)
	group.GET("/monitor/change/related", view, h.RelatedByIncident)
	group.GET("/monitor/change/events/:id/window", view, h.Window)
	group.POST("/monitor/change/events/:id/restore", act, h.Restore)

	group.GET("/monitor/change/stats", view, h.Stats)
	group.GET("/monitor/change/timeline", view, h.Timeline)
	group.GET("/monitor/change/verify", view, h.Verify)
	group.GET("/monitor/change/health", view, h.Health)

	group.GET("/monitor/change/ignore", view, h.ListIgnore)
	group.POST("/monitor/change/ignore", config, h.AddIgnore)
	group.DELETE("/monitor/change/ignore/:id", config, h.RemoveIgnore)

	group.GET("/monitor/change/settings", view, h.GetSettings)
	group.PUT("/monitor/change/settings", config, h.SaveSettings)
}

// List 处理 GET /api/v1/monitor/change/events：变更列表。
//
// 返回的每条事件都附带复核结果（verdict / score / reasons），
// 前端据 verdict 渲染「可疑 / 待观察 / 正常」徽标，不必二次查询。
func (h *ChangeAPI) List(c *gin.Context) {
	page, size := PageParams(c)
	filter := change.Filter{
		AgentID:  strings.TrimSpace(c.Query("agentId")),
		Kind:     strings.TrimSpace(c.Query("kind")),
		Verdict:  strings.TrimSpace(c.Query("verdict")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Page:     page,
		PageSize: size,
	}
	if from := parseQueryTime(c.Query("from")); from != nil {
		filter.Since = *from
	}
	if to := parseQueryTime(c.Query("to")); to != nil {
		filter.Until = *to
	}

	events, total, err := h.changes.Store().List(filter)
	if err != nil {
		Fail(c, err, "查询变更列表失败")
		return
	}
	reviews := h.changes.Store().ReviewsFor(filter.AgentID, changeIDs(events))
	incidents := h.changes.IncidentIDs(events)
	incidentList := make([]string, 0, len(incidents))
	for _, id := range incidents {
		incidentList = append(incidentList, id)
	}
	campaigns := h.changes.CampaignIDs(incidentList)
	incidentStates := h.changes.IncidentStates(incidentList)
	campaignIDs := make([]string, 0, len(campaigns))
	for _, cid := range campaigns {
		campaignIDs = append(campaignIDs, cid)
	}
	campaignInfos := h.changes.CampaignInfos(campaignIDs)

	items := make([]changeItem, 0, len(events))
	for _, event := range events {
		item := changeItem{ChangeEvent: event}
		verdict := change.VerdictNormal
		if review, ok := reviews[event.ID]; ok {
			copied := review
			item.Review = &copied
			item.Reasons = change.UnmarshalReasons(review.Reasons)
			verdict = verdictOf(review)
			if stage, ok := change.ChainStage(event.Kind, event.ObjectKey, review.Verdict); ok {
				item.ChainStage = stage
			}
		}
		item.KindLabel = change.KindLabel(event.Kind)
		item.VerdictLabel = change.VerdictLabel(verdict)
		item.IncidentID = incidents[event.ID]
		if item.IncidentID != "" {
			item.CampaignID = campaigns[item.IncidentID]
			if state, ok := incidentStates[item.IncidentID]; ok {
				copied := state
				item.IncidentState = &copied
			}
		}
		if item.CampaignID != "" {
			if info, ok := campaignInfos[item.CampaignID]; ok {
				copied := info
				item.Campaign = &copied
			}
		}
		items = append(items, item)
	}
	OK(c, gin.H{"list": items, "total": total})
}

// changeItem 是列表项（事件 + 复核 + 展示字段）。
type changeItem struct {
	// ChangeEvent 事件本体（内嵌，JSON 扁平化）。
	change.ChangeEvent
	// Review 复核结果。
	Review *change.ChangeReview `json:"review,omitempty"`
	// Reasons 复核理由（已解码）。
	Reasons []string `json:"reasons,omitempty"`
	// ChainStage 攻击链阶段。
	ChainStage string `json:"chainStage,omitempty"`
	// KindLabel 类型中文名。
	KindLabel string `json:"kindLabel"`
	// VerdictLabel 判定中文名。
	VerdictLabel string `json:"verdictLabel"`
	// IncidentID 事件中心关联事件 ID（为空表示信号尚未进入事件中心）。
	IncidentID string `json:"incidentId,omitempty"`
	// CampaignID 已并入的攻击链 ID（为空表示未并入）。
	CampaignID string `json:"campaignId,omitempty"`
	// IncidentState 事件状态摘要（等待分析/分析中/已分析由前端按 status 映射）。
	IncidentState *change.IncidentState `json:"incidentState,omitempty"`
	// Campaign 攻击链摘要（标题/阶段/事件数）。
	Campaign *change.CampaignInfo `json:"campaign,omitempty"`
}

// verdictOf 从复核结果取判定（nil 时按正常处理）。
//
// 参数 Parameters:
//   - review (change.ChangeReview): 复核结果。
//
// 返回 Returns:
//   - verdict (string): 判定。
func verdictOf(review change.ChangeReview) string {
	if review.Verdict == "" {
		return change.VerdictNormal
	}
	return review.Verdict
}

// DeleteEvents 处理 DELETE /api/v1/monitor/change/events：批量删除变更记录。
//
// 请求体 {items:[{agentId,id}]}：事件 ID 只在单个 Agent 内唯一（复合主键），必须成对定位。
// 连带删除差异正文、复核结果与快照索引，已删除行的链哈希记入元数据，链校验不会因此报篡改。
func (h *ChangeAPI) DeleteEvents(c *gin.Context) {
	var req struct {
		Items []change.ChangeKey `json:"items"`
	}
	if !BindJSON(c, &req) {
		return
	}
	if len(req.Items) == 0 {
		BadRequest(c, "请选择要删除的变更记录")
		return
	}
	removed, err := h.changes.Store().DeleteEvents(req.Items)
	if err != nil {
		Fail(c, err, "删除变更记录失败")
		return
	}
	OK(c, gin.H{"removed": removed})
}

// Detail 处理 GET /api/v1/monitor/change/events/:id：变更详情。
func (h *ChangeAPI) Detail(c *gin.Context) {
	agentID, id, ok := h.eventKey(c)
	if !ok {
		return
	}
	detail, err := h.changes.Detail(agentID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "变更记录不存在")
			return
		}
		Fail(c, err, "查询变更详情失败")
		return
	}
	campaignID := ""
	var incidentState *change.IncidentState
	var campaign *change.CampaignInfo
	if detail.IncidentID != "" {
		if ids := h.changes.CampaignIDs([]string{detail.IncidentID}); ids != nil {
			campaignID = ids[detail.IncidentID]
		}
		if states := h.changes.IncidentStates([]string{detail.IncidentID}); states != nil {
			if state, ok := states[detail.IncidentID]; ok {
				copied := state
				incidentState = &copied
			}
		}
		if campaignID != "" {
			if infos := h.changes.CampaignInfos([]string{campaignID}); infos != nil {
				if info, ok := infos[campaignID]; ok {
					copied := info
					campaign = &copied
				}
			}
		}
	}
	OK(c, gin.H{
		"event":             detail.Event,
		"diff":              detail.Diff,
		"review":            detail.Review,
		"reasons":           detail.Reasons,
		"chainStage":        detail.ChainStage,
		"snapshotAvailable": detail.SnapshotAvailable,
		"restorable":        detail.Restorable,
		"related":           detail.Related,
		"kindLabel":         change.KindLabel(detail.Event.Kind),
		"incidentId":        detail.IncidentID,
		"incidentState":     incidentState,
		"campaignId":        campaignID,
		"campaign":          campaign,
	})
}

// Related 处理 GET /api/v1/monitor/change/events/:id/related：关联变更。
func (h *ChangeAPI) Related(c *gin.Context) {
	agentID, id, ok := h.eventKey(c)
	if !ok {
		return
	}
	detail, err := h.changes.Detail(agentID, id)
	if err != nil {
		Fail(c, err, "查询关联变更失败")
		return
	}
	OK(c, detail.Related)
}

// RelatedByIncident 处理 GET /api/v1/monitor/change/related?incidentId=...：
// 按事件中心事件反查最近 30 分钟内时间上接近的变更（关联不是因果）。
func (h *ChangeAPI) RelatedByIncident(c *gin.Context) {
	incidentID := strings.TrimSpace(c.Query("incidentId"))
	if incidentID == "" {
		BadRequest(c, "缺少 incidentId")
		return
	}
	list, err := h.changes.RelatedForIncident(incidentID, 30*time.Minute)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "事件不存在")
			return
		}
		Fail(c, err, "查询相关变更失败")
		return
	}
	OK(c, gin.H{
		"list":  list,
		"count": len(list),
		"note":  "这些只是时间上接近的变更，不等于原因",
	})
}

// Window 处理 GET /api/v1/monitor/change/events/:id/window：前后窗口对比。
func (h *ChangeAPI) Window(c *gin.Context) {
	agentID, id, ok := h.eventKey(c)
	if !ok {
		return
	}
	before := parseDurationParam(c.Query("before"), 10*time.Minute)
	after := parseDurationParam(c.Query("after"), 10*time.Minute)
	result, err := h.changes.Window(agentID, id, before, after)
	if err != nil {
		Fail(c, err, "计算窗口对比失败")
		return
	}
	OK(c, result)
}

// restoreRequest 是回滚请求体。
type restoreRequest struct {
	// Confirm 二次确认文本，必须为 "RESTORE"。
	Confirm string `json:"confirm"`
}

// Restore 处理 POST /api/v1/monitor/change/events/:id/restore：回滚变更。
//
// 要求 body 里 confirm="RESTORE"。这不是形式主义：回滚会覆盖线上配置文件，
// 误触一次就可能让服务起不来，必须有一步「明确知道自己在做什么」的动作。
func (h *ChangeAPI) Restore(c *gin.Context) {
	agentID, id, ok := h.eventKey(c)
	if !ok {
		return
	}
	var req restoreRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请求参数格式错误")
		return
	}
	operator := ""
	if user := CurrentUser(c); user != nil {
		operator = user.Username
	}
	result, err := h.changes.Restore(change.RestoreSpec{
		AgentID: agentID, ChangeID: id, Confirm: req.Confirm, Operator: operator,
	})
	if err != nil {
		switch {
		case errors.Is(err, change.ErrSnapshotNotFound):
			NotFound(c, "该变更没有可用快照，无法回滚")
		case errors.Is(err, change.ErrRestoreBlocked):
			Fail(c, apperr.Invalid("回滚目标被安全策略拒绝（敏感路径不允许写回）"), "回滚被拒绝")
		case errors.Is(err, gorm.ErrRecordNotFound):
			NotFound(c, "变更记录不存在")
		default:
			// 确认文本不符、类型不允许等都属于参数问题，用 400 让前端能直接展示原因。
			BadRequest(c, err.Error())
		}
		return
	}
	OK(c, result)
}

// Stats 处理 GET /api/v1/monitor/change/stats：统计与采集健康度。
func (h *ChangeAPI) Stats(c *gin.Context) {
	agentID := strings.TrimSpace(c.Query("agentId"))
	since := time.Now().Add(-24 * time.Hour)
	stats := h.changes.Store().Stats(agentID, since)
	OK(c, gin.H{
		"stats":  stats,
		"health": h.changes.Health(agentID),
		"chain":  h.changes.Store().VerifyChain(agentID, 2000),
	})
}

// Timeline 处理 GET /api/v1/monitor/change/timeline：变更时间轴。
func (h *ChangeAPI) Timeline(c *gin.Context) {
	agentID := strings.TrimSpace(c.Query("agentId"))
	to := time.Now()
	from := to.Add(-24 * time.Hour)
	if parsed := parseQueryTime(c.Query("from")); parsed != nil {
		from = *parsed
	}
	if parsed := parseQueryTime(c.Query("to")); parsed != nil {
		to = *parsed
	}
	bucket := parseDurationParam(c.Query("bucket"), time.Hour)
	timeline := h.changes.Store().Timeline(agentID, from, to, bucket, 5000)
	OK(c, timeline)
}

// Verify 处理 GET /api/v1/monitor/change/verify：哈希链校验。
func (h *ChangeAPI) Verify(c *gin.Context) {
	agentID := strings.TrimSpace(c.Query("agentId"))
	limit := 2000
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	OK(c, h.changes.Store().VerifyChain(agentID, limit))
}

// Health 处理 GET /api/v1/monitor/change/health：采集源健康度。
func (h *ChangeAPI) Health(c *gin.Context) {
	OK(c, h.changes.Health(strings.TrimSpace(c.Query("agentId"))))
}

// ListIgnore 处理 GET /api/v1/monitor/change/ignore：忽略规则列表。
func (h *ChangeAPI) ListIgnore(c *gin.Context) {
	rules, err := h.changes.Store().ListIgnore()
	if err != nil {
		Fail(c, err, "查询忽略规则失败")
		return
	}
	OK(c, gin.H{"list": rules, "blocked": blockedHighlights()})
}

// blockedHighlights 返回代码级硬屏蔽说明（不可通过配置解除）。
func blockedHighlights() []string {
	return []string{
		"/etc/shadow, /etc/gshadow（密码哈希不采集，只记变化）",
		"*.key, *.pem, *.p12（私钥与证书不读）",
		"/root/.ssh/**, /root/.bash_history（凭据与命令历史）",
		"/opt/meerkat-agent/data/**（自身数据，防自激）",
	}
}

// ignoreRequest 是新增忽略规则的请求体。
type ignoreRequest struct {
	// AgentID 适用 Agent；空表示全局。
	AgentID string `json:"agentId"`
	// Pattern glob 模式（支持 **）。
	Pattern string `json:"pattern"`
	// Note 备注。
	Note string `json:"note"`
}

// AddIgnore 处理 POST /api/v1/monitor/change/ignore：新增忽略规则。
func (h *ChangeAPI) AddIgnore(c *gin.Context) {
	var req ignoreRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请求参数格式错误")
		return
	}
	pattern := strings.TrimSpace(req.Pattern)
	if err := change.ValidateGlob(pattern); err != nil {
		BadRequest(c, "模式语法错误："+err.Error())
		return
	}
	// 硬黑名单不可被配置解除：用户想「排除 /etc/shadow」说明误解了这个功能，
	// 该路径本来就不会被读取。
	if change.IsHardBlocked(pattern) {
		BadRequest(c, "不能排除代码级屏蔽路径（该路径本就不会被读取）")
		return
	}
	operator := ""
	if user := CurrentUser(c); user != nil {
		operator = user.Username
	}
	rule := change.ChangeIgnore{
		AgentID: strings.TrimSpace(req.AgentID), Pattern: pattern,
		Note: strings.TrimSpace(req.Note), CreatedBy: operator,
	}
	if err := h.changes.Store().AddIgnore(&rule); err != nil {
		Fail(c, err, "新增忽略规则失败")
		return
	}
	h.pushIgnoreChange(rule.AgentID)
	OK(c, rule)
}

// RemoveIgnore 处理 DELETE /api/v1/monitor/change/ignore/:id：删除忽略规则。
func (h *ChangeAPI) RemoveIgnore(c *gin.Context) {
	id := util.ParseIDList(c.Param("id"))
	if len(id) == 0 {
		BadRequest(c, "规则 ID 无效")
		return
	}
	agentID := strings.TrimSpace(c.Query("agentId"))
	if err := h.changes.Store().RemoveIgnore(uint(id[0])); err != nil {
		Fail(c, err, "删除忽略规则失败")
		return
	}
	h.pushIgnoreChange(agentID)
	OK(c, nil)
}

// pushIgnoreChange 忽略规则变化后把最新规则下发给在线 Agent（异步，失败只记日志）。
func (h *ChangeAPI) pushIgnoreChange(agentID string) {
	if h.pushSettings == nil {
		return
	}
	go func() {
		if strings.TrimSpace(agentID) != "" {
			settings, err := h.changes.Store().LoadSettingsFor(agentID, "")
			if err == nil {
				h.pushSettings(agentID, settings)
			}
			return
		}
		for _, platform := range []string{change.PlatformLinux, change.PlatformWindows} {
			settings, err := h.changes.Store().LoadSettingsFor("", platform)
			if err == nil {
				h.pushSettings("", settings)
			}
		}
	}()
}

// GetSettings 处理 GET /api/v1/monitor/change/settings：读取采集设置。
//
// 查询参数：
//   - agentId：指定主机（为空表示全局默认）；
//   - platform：全局默认时按平台读取（linux / windows；指定主机时以 agents.os 为准）。
func (h *ChangeAPI) GetSettings(c *gin.Context) {
	agentID := strings.TrimSpace(c.Query("agentId"))
	platform := strings.TrimSpace(c.Query("platform"))
	settings, err := h.changes.Store().LoadSettingsFor(agentID, platform)
	if err != nil {
		Fail(c, err, "读取采集设置失败")
		return
	}
	OK(c, settings)
}

// SaveSettings 处理 PUT /api/v1/monitor/change/settings：保存采集设置。
//
// 保存后不立即重建采集器：采集在 Agent 侧，中心只存配置，
// 由 Agent 在下一次配置下发时生效（避免中心假装能远程改采集范围）。
func (h *ChangeAPI) SaveSettings(c *gin.Context) {
	var settings change.Settings
	if err := c.ShouldBindJSON(&settings); err != nil {
		BadRequest(c, "请求参数格式错误")
		return
	}
	if err := change.ValidateSettings(&settings); err != nil {
		BadRequest(c, err.Error())
		return
	}
	if err := h.changes.Store().SaveSettings(&settings); err != nil {
		Fail(c, err, "保存采集设置失败")
		return
	}
	// 保存后立即下发给在线 Agent，并把成功/失败数量回传界面。
	// 下发失败不阻断保存：设置已落库，Agent 下次重连/下次保存会再拿到。
	pushed, failed := 0, 0
	if h.pushSettings != nil {
		pushed, failed = h.pushSettings(settings.AgentID, settings)
		slog.Info("变更采集设置已下发", "pushed", pushed, "failed", failed)
	}
	OK(c, gin.H{"pushed": pushed, "failed": failed})
}

// eventKey 解析「agentId + 事件 ID」。
//
// 事件 ID 只在 agent 内唯一（复合主键），所以必须同时给出 agentId。
// agentId 既可以从查询串取，也可以从事件 ID 里带（形如 "agentId:chg_xxx"）。
//
// 参数 Parameters:
//   - c (*gin.Context): 请求上下文。
//
// 返回 Returns:
//   - agentID (string): Agent 标识。
//   - id (string): 事件标识。
//   - ok (bool): 解析是否成功（失败时已写出响应）。
func (h *ChangeAPI) eventKey(c *gin.Context) (string, string, bool) {
	agentID := strings.TrimSpace(c.Query("agentId"))
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		BadRequest(c, "变更 ID 无效")
		return "", "", false
	}
	// 兼容 "agentId:chg_xxx" 的写法，前端可以把两者拼成一个路径参数。
	if agentID == "" && strings.Contains(id, ":") {
		parts := strings.SplitN(id, ":", 2)
		agentID, id = parts[0], parts[1]
	}
	if agentID == "" {
		BadRequest(c, "缺少 agentId（事件 ID 仅在单个 Agent 内唯一）")
		return "", "", false
	}
	return agentID, id, true
}

// changeIDs 提取事件标识列表。
//
// 参数 Parameters:
//   - events ([]change.ChangeEvent): 事件列表。
//
// 返回 Returns:
//   - ids ([]string): 标识列表。
func changeIDs(events []change.ChangeEvent) []string {
	ids := make([]string, 0, len(events))
	for _, event := range events {
		ids = append(ids, event.ID)
	}
	return ids
}

// parseQueryTime 解析查询串里的时间（支持 RFC3339 与 yyyy-MM-dd HH:mm:ss）。
//
// 参数 Parameters:
//   - raw (string): 原始值。
//
// 返回 Returns:
//   - parsed (*time.Time): 解析结果；空或非法时返回 nil。
func parseQueryTime(raw string) *time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, trimmed, time.Local); err == nil {
			return &parsed
		}
	}
	return nil
}

// parseDurationParam 解析时长参数（支持 "30m" / "1h" / "3600" 秒）。
//
// 参数 Parameters:
//   - raw (string): 原始值。
//   - fallback (time.Duration): 默认值。
//
// 返回 Returns:
//   - duration (time.Duration): 解析结果。
func parseDurationParam(raw string, fallback time.Duration) time.Duration {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	if parsed, err := time.ParseDuration(trimmed); err == nil && parsed > 0 {
		return parsed
	}
	if seconds, err := strconv.Atoi(trimmed); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return fallback
}
