package v1

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/company/monitor-webserver/internal/apperr"
	"github.com/company/monitor-webserver/internal/notify"
)

// NotifyAPI 是告警通知渠道的 HTTP 控制器。
//
// 与 OpsMini 的差异：OpsMini 把渠道配置塞进全局 settings（每种 IM 只能配一个、
// 失败只打日志），这里做成独立表 + 发送日志，支持多渠道并存、可启停、可排障。
type NotifyAPI struct {
	// notify 通知服务（渠道 CRUD + 发送 + 测试）。
	notify *notify.Service
}

// NewNotifyAPI 创建通知渠道控制器。
//
// 参数 Parameters:
//   - service (*notify.Service): 通知服务。
//
// 返回 Returns:
//   - api (*NotifyAPI): 渠道控制器。
func NewNotifyAPI(service *notify.Service) *NotifyAPI {
	return &NotifyAPI{notify: service}
}

// Register 注册通知渠道相关路由。
//
// 参数 Parameters:
//   - group (*gin.RouterGroup): 已挂载登录鉴权中间件的路由组。
//   - guard (Guard): 按权限标识生成中间件。
func (h *NotifyAPI) Register(group *gin.RouterGroup, guard Guard) {
	read := guard("monitor:alert:channel:list")
	write := guard("monitor:alert:channel:update")
	group.GET("/monitor/alert-channels/types", read, h.Types)
	group.GET("/monitor/alert-channels", read, h.List)
	group.POST("/monitor/alert-channels", write, h.Create)
	group.PUT("/monitor/alert-channels/:id", write, h.Update)
	group.DELETE("/monitor/alert-channels/:id", write, h.Delete)
	// 测试发送：会真的往群里/邮箱发消息，用独立权限标识避免只读账号误触。
	group.POST("/monitor/alert-channels/:id/test", guard("monitor:alert:channel:test"), h.Test)
	// 发送日志：排障用（「为什么没收到通知」直接看这里）。
	group.GET("/monitor/alert-notifications", read, h.Notifications)
	// 规则与渠道的绑定关系。
	group.GET("/monitor/alert-rules/:id/channels", read, h.RuleChannels)
	group.PUT("/monitor/alert-rules/:id/channels", write, h.BindRuleChannels)
}

// Types 处理 GET /api/v1/monitor/alert-channels/types：返回渠道类型与表单字段定义。
//
// 字段元数据由后端提供，前端不写死：新增一种渠道只需改后端。
func (h *NotifyAPI) Types(c *gin.Context) {
	OK(c, notify.TypeSpecs())
}

// List 处理 GET /api/v1/monitor/alert-channels：返回全部渠道（敏感字段脱敏）。
func (h *NotifyAPI) List(c *gin.Context) {
	channels, err := h.notify.Store().ListChannels()
	if err != nil {
		Fail(c, err, "查询通知渠道失败")
		return
	}
	views := make([]notify.ChannelView, 0, len(channels))
	for _, channel := range channels {
		views = append(views, h.notify.View(channel))
	}
	OK(c, views)
}

// channelPayload 是新建/修改渠道的请求体。
type channelPayload struct {
	// Name 渠道名称。
	Name string `json:"name"`
	// Type 渠道类型。
	Type string `json:"type"`
	// Config 渠道配置（敏感字段可传掩码表示不修改）。
	Config map[string]any `json:"config"`
	// Enabled 是否启用。
	Enabled bool `json:"enabled"`
}

// Create 处理 POST /api/v1/monitor/alert-channels：新建渠道。
func (h *NotifyAPI) Create(c *gin.Context) {
	var req channelPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请求参数格式错误")
		return
	}
	if _, ok := notify.TypeSpecOf(req.Type); !ok {
		BadRequest(c, "不支持的通知渠道类型")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		BadRequest(c, "请填写渠道名称")
		return
	}
	configJSON, err := h.notify.PrepareConfig(req.Type, encodeConfig(req.Config), nil)
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	channel := notify.Channel{Name: name, Type: req.Type, ConfigJSON: configJSON, Enabled: req.Enabled}
	if err := h.notify.Store().SaveChannel(&channel); err != nil {
		Fail(c, err, "保存通知渠道失败")
		return
	}
	OK(c, h.notify.View(channel))
}

// Update 处理 PUT /api/v1/monitor/alert-channels/:id：修改渠道。
//
// 密码/密钥留空或传掩码表示不修改——否则前端把脱敏值原样回传会把密码改成 "****abcd"。
func (h *NotifyAPI) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		BadRequest(c, "渠道 ID 无效")
		return
	}
	var req channelPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请求参数格式错误")
		return
	}
	existing, err := h.notify.Store().GetChannel(uint(id))
	if err != nil {
		if errors.Is(err, notify.ErrChannelNotFound) {
			NotFound(c, "通知渠道不存在")
			return
		}
		Fail(c, err, "查询通知渠道失败")
		return
	}
	if existing.Type == notify.ChannelPanel {
		// 面板渠道是内置的：只允许改名与启停，不允许改类型。
		name := strings.TrimSpace(req.Name)
		if name == "" {
			BadRequest(c, "请填写渠道名称")
			return
		}
		existing.Name = name
		existing.Enabled = req.Enabled
		if err := h.notify.Store().SaveChannel(&existing); err != nil {
			Fail(c, err, "保存通知渠道失败")
			return
		}
		OK(c, h.notify.View(existing))
		return
	}
	channelType := req.Type
	if channelType == "" {
		channelType = existing.Type
	}
	if _, ok := notify.TypeSpecOf(channelType); !ok {
		BadRequest(c, "不支持的通知渠道类型")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		BadRequest(c, "请填写渠道名称")
		return
	}
	configJSON, err := h.notify.PrepareConfig(channelType, encodeConfig(req.Config), &existing)
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	existing.Name = name
	existing.Type = channelType
	existing.ConfigJSON = configJSON
	existing.Enabled = req.Enabled
	if err := h.notify.Store().SaveChannel(&existing); err != nil {
		Fail(c, err, "保存通知渠道失败")
		return
	}
	OK(c, h.notify.View(existing))
}

// Delete 处理 DELETE /api/v1/monitor/alert-channels/:id：删除渠道。
//
// 面板渠道不允许删除：告警必须在系统里留痕，删掉它等于允许「静默告警」。
func (h *NotifyAPI) Delete(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		BadRequest(c, "渠道 ID 无效")
		return
	}
	channel, err := h.notify.Store().GetChannel(uint(id))
	if err != nil {
		if errors.Is(err, notify.ErrChannelNotFound) {
			NotFound(c, "通知渠道不存在")
			return
		}
		Fail(c, err, "查询通知渠道失败")
		return
	}
	if channel.Type == notify.ChannelPanel {
		BadRequest(c, "内置面板渠道不可删除（告警需保留可视记录）")
		return
	}
	if err := h.notify.Store().DeleteChannel(uint(id)); err != nil {
		Fail(c, err, "删除通知渠道失败")
		return
	}
	OK(c, nil)
}

// Test 处理 POST /api/v1/monitor/alert-channels/:id/test：向指定渠道发一条测试消息。
func (h *NotifyAPI) Test(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		BadRequest(c, "渠道 ID 无效")
		return
	}
	if err := h.notify.Test(uint(id)); err != nil {
		if errors.Is(err, notify.ErrChannelNotFound) {
			NotFound(c, "通知渠道不存在")
			return
		}
		// 发送失败属于「配置问题」，用 400 而不是 500：用户需要看到平台原始返回。
		BadRequest(c, "测试发送失败："+err.Error())
		return
	}
	OK(c, nil)
}

// Notifications 处理 GET /api/v1/monitor/alert-notifications：返回最近的发送记录。
func (h *NotifyAPI) Notifications(c *gin.Context) {
	limit := 100
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	records, err := h.notify.Store().RecentNotifications(limit)
	if err != nil {
		Fail(c, err, "查询通知发送记录失败")
		return
	}
	OK(c, records)
}

// RuleChannels 处理 GET /api/v1/monitor/alert-rules/:id/channels：查询规则绑定的渠道。
func (h *NotifyAPI) RuleChannels(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		BadRequest(c, "规则 ID 无效")
		return
	}
	channelIDs, err := h.notify.Store().BindingsByRule([]uint{uint(id)})
	if err != nil {
		Fail(c, err, "查询规则通知渠道失败")
		return
	}
	bound := channelIDs[uint(id)]
	if bound == nil {
		bound = []uint{}
	}
	OK(c, gin.H{"ruleId": uint(id), "channelIds": bound})
}

// bindChannelsPayload 是规则渠道绑定的请求体。
type bindChannelsPayload struct {
	// ChannelIDs 渠道主键列表；空数组表示解除全部外部渠道绑定（只剩面板）。
	ChannelIDs []uint `json:"channelIds"`
}

// BindRuleChannels 处理 PUT /api/v1/monitor/alert-rules/:id/channels：覆盖式设置规则渠道绑定。
func (h *NotifyAPI) BindRuleChannels(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		BadRequest(c, "规则 ID 无效")
		return
	}
	var req bindChannelsPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请求参数格式错误")
		return
	}
	// 校验渠道存在：静默忽略非法 ID 会让「绑定成功但收不到」极难排查。
	known := make(map[uint]bool, 8)
	channels, err := h.notify.Store().ListChannels()
	if err != nil {
		Fail(c, err, "查询通知渠道失败")
		return
	}
	for _, channel := range channels {
		known[channel.ID] = true
	}
	for _, channelID := range req.ChannelIDs {
		if !known[channelID] {
			Fail(c, apperr.Invalid("通知渠道不存在："+strconv.FormatUint(uint64(channelID), 10)), "保存规则通知渠道失败")
			return
		}
	}
	if err := h.notify.Store().BindChannels(uint(id), req.ChannelIDs); err != nil {
		Fail(c, err, "保存规则通知渠道失败")
		return
	}
	OK(c, nil)
}

// encodeConfig 把前端提交的配置映射编码为 JSON 文本。
//
// 参数 Parameters:
//   - config (map[string]any): 配置。
//
// 返回 Returns:
//   - text (string): JSON 文本；编码失败时返回 "{}"（后续校验会因缺必填项而拒绝）。
func encodeConfig(config map[string]any) string {
	if len(config) == 0 {
		return "{}"
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}
