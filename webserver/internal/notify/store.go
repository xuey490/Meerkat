// Package notify 实现告警通知渠道与分发。
//
// 渠道划分对齐 OpsMini：面板 / 邮件 / 企业微信 / 钉钉 / 飞书，另加通用 Webhook。
// 但比 OpsMini 多做三件事：
//   - 渠道是**表**而不是全局 settings 键，支持配置多个、可启停（OpsMini 每种 IM 只能配一个）；
//   - 每次发送落 `alert_notifications`，失败可排障、可重试（OpsMini 失败只打一行日志）；
//   - 钉钉/飞书支持加签（OpsMini 未实现，开启加签后直接发送失败）。
//
// 面板渠道始终保留：即使一个外部渠道都没配，告警也必须在告警中心可见可查。
package notify

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 渠道类型常量。
const (
	// ChannelPanel 面板（告警中心 + 站内铃铛）。
	ChannelPanel = "panel"
	// ChannelEmail 邮件（SMTP）。
	ChannelEmail = "email"
	// ChannelWeCom 企业微信群机器人。
	ChannelWeCom = "wecom"
	// ChannelDingTalk 钉钉群机器人。
	ChannelDingTalk = "dingtalk"
	// ChannelFeishu 飞书群机器人。
	ChannelFeishu = "feishu"
	// ChannelWebhook 通用 Webhook（POST JSON）。
	ChannelWebhook = "webhook"
)

// 发送状态常量。
const (
	// StatusSent 已送达。
	StatusSent = "sent"
	// StatusFailed 发送失败。
	StatusFailed = "failed"
	// StatusSkipped 未发送（渠道停用 / 未绑定）。
	StatusSkipped = "skipped"
)

// ErrChannelNotFound 表示渠道不存在。
var ErrChannelNotFound = errors.New("通知渠道不存在")

// ChannelTypes 返回全部可选的渠道类型（前端下拉用）。
//
// 返回 Returns:
//   - types ([]string): 渠道类型标识。
func ChannelTypes() []string {
	return []string{ChannelPanel, ChannelEmail, ChannelWeCom, ChannelDingTalk, ChannelFeishu, ChannelWebhook}
}

// ChannelTypeLabel 返回渠道类型的中文名。
//
// 参数 Parameters:
//   - channelType (string): 渠道类型。
//
// 返回 Returns:
//   - label (string): 中文名。
func ChannelTypeLabel(channelType string) string {
	switch channelType {
	case ChannelPanel:
		return "面板"
	case ChannelEmail:
		return "邮件"
	case ChannelWeCom:
		return "企业微信"
	case ChannelDingTalk:
		return "钉钉"
	case ChannelFeishu:
		return "飞书"
	case ChannelWebhook:
		return "Webhook"
	default:
		return channelType
	}
}

// Channel 对应 alert_channels 表。
type Channel struct {
	// ID 主键。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// Name 渠道名称（如「运维群」「值班邮箱」）。
	Name string `gorm:"column:name;size:128;not null" json:"name"`
	// Type 渠道类型：panel / email / wecom / dingtalk / feishu / webhook。
	Type string `gorm:"column:type;size:16;not null;index" json:"type"`
	// ConfigJSON 渠道配置（加密字段以 enc: 前缀存放密文）。
	ConfigJSON string `gorm:"column:config_json;type:jsonb;not null;default:'{}'" json:"-"`
	// Enabled 是否启用。
	Enabled bool `gorm:"column:enabled;not null;default:true" json:"enabled"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updatedAt"`
}

// TableName 返回 alert_channels 表名。
func (Channel) TableName() string { return "alert_channels" }

// BeforeSave 保证 jsonb 列始终是合法 JSON——Postgres 会拒绝把空字符串写进 jsonb 列。
func (c *Channel) BeforeSave(*gorm.DB) error {
	if strings.TrimSpace(c.ConfigJSON) == "" {
		c.ConfigJSON = "{}"
	}
	return nil
}

// RuleChannel 对应 alert_rule_channels 表：规则与渠道的多对多绑定。
type RuleChannel struct {
	// RuleID 规则主键（alert_rules.id）。
	RuleID uint `gorm:"column:rule_id;primaryKey" json:"ruleId"`
	// ChannelID 渠道主键。
	ChannelID uint `gorm:"column:channel_id;primaryKey" json:"channelId"`
}

// TableName 返回 alert_rule_channels 表名。
func (RuleChannel) TableName() string { return "alert_rule_channels" }

// Notification 对应 alert_notifications 表：每次发送尝试的留痕。
type Notification struct {
	// ID 主键。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// AlertID 告警主键。
	AlertID uint `gorm:"column:alert_id;index" json:"alertId"`
	// RuleID 规则主键。
	RuleID uint `gorm:"column:rule_id;index" json:"ruleId"`
	// ChannelID 渠道主键（0 表示面板渠道的内置记录）。
	ChannelID uint `gorm:"column:channel_id;index" json:"channelId"`
	// ChannelType 渠道类型。
	ChannelType string `gorm:"column:channel_type;size:16" json:"channelType"`
	// Event 触发的事件类型：fired / upgraded / recovered。
	Event string `gorm:"column:event;size:16" json:"event"`
	// Status 发送状态：sent / failed / skipped。
	Status string `gorm:"column:status;size:16;index" json:"status"`
	// ErrorMessage 失败原因。
	ErrorMessage string `gorm:"column:error_message;type:text" json:"errorMessage"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:created_at;index" json:"createdAt"`
}

// TableName 返回 alert_notifications 表名。
func (Notification) TableName() string { return "alert_notifications" }

// Store 是通知渠道的持久化入口。
type Store struct {
	// db 监控库连接。
	db *gorm.DB
}

// NewStore 创建通知渠道持久化入口。
//
// 参数 Parameters:
//   - db (*gorm.DB): 监控库连接（与告警同一库）。
//
// 返回 Returns:
//   - store (*Store): 持久化入口。
func NewStore(db *gorm.DB) *Store {
	return &Store{db: db}
}

// DB 返回底层数据库会话（供 API 层做统计查询）。
//
// 返回 Returns:
//   - db (*gorm.DB): 数据库会话。
func (s *Store) DB() *gorm.DB { return s.db }

// Migrate 幂等创建通知相关表，并写入内置「面板」渠道。
//
// 面板渠道不需要任何配置，但必须有这样一行，否则规则绑定界面里选不到它。
//
// 返回 Returns:
//   - err (error): 迁移失败时返回非 nil。
func (s *Store) Migrate() error {
	if err := s.db.AutoMigrate(&Channel{}, &RuleChannel{}, &Notification{}); err != nil {
		return err
	}
	var count int64
	if err := s.db.Model(&Channel{}).Where("type = ?", ChannelPanel).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return s.db.Create(&Channel{
		Name: "面板通知", Type: ChannelPanel, ConfigJSON: "{}", Enabled: true,
	}).Error
}

// ListChannels 返回全部渠道（按类型、名称排序）。
//
// 返回 Returns:
//   - channels ([]Channel): 渠道列表。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) ListChannels() ([]Channel, error) {
	channels := make([]Channel, 0, 8)
	err := s.db.Order("type, id").Find(&channels).Error
	return channels, err
}

// EnabledChannels 返回已启用的渠道。
//
// 返回 Returns:
//   - channels ([]Channel): 渠道列表。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) EnabledChannels() ([]Channel, error) {
	channels := make([]Channel, 0, 8)
	err := s.db.Where("enabled = ?", true).Order("type, id").Find(&channels).Error
	return channels, err
}

// GetChannel 按主键查询渠道。
//
// 参数 Parameters:
//   - id (uint): 渠道主键。
//
// 返回 Returns:
//   - channel (Channel): 渠道。
//   - err (error): 不存在时返回 ErrChannelNotFound。
func (s *Store) GetChannel(id uint) (Channel, error) {
	var channel Channel
	if err := s.db.Where("id = ?", id).First(&channel).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Channel{}, ErrChannelNotFound
		}
		return Channel{}, err
	}
	return channel, nil
}

// SaveChannel 新建或更新渠道。
//
// 参数 Parameters:
//   - channel (*Channel): 渠道内容（ID 为 0 时新建）。
//
// 返回 Returns:
//   - err (error): 写入失败时返回非 nil。
func (s *Store) SaveChannel(channel *Channel) error {
	if channel.ID == 0 {
		return s.db.Create(channel).Error
	}
	return s.db.Model(&Channel{}).Where("id = ?", channel.ID).Updates(map[string]any{
		"name": channel.Name, "type": channel.Type,
		"config_json": channel.ConfigJSON, "enabled": channel.Enabled,
	}).Error
}

// DeleteChannel 删除渠道，并清理其规则绑定。
//
// 参数 Parameters:
//   - id (uint): 渠道主键。
//
// 返回 Returns:
//   - err (error): 删除失败时返回非 nil。
func (s *Store) DeleteChannel(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("channel_id = ?", id).Delete(&RuleChannel{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&Channel{}).Error
	})
}

// ChannelsForRule 返回某条规则绑定的渠道（仅启用的）。
//
// 未绑定任何外部渠道时只返回面板渠道——这是刻意的安全默认：
// 新装平台不会因为「默认全渠道」而在管理员配好之前就开始往群里发消息。
//
// 参数 Parameters:
//   - ruleID (uint): 规则主键。
//
// 返回 Returns:
//   - channels ([]Channel): 渠道列表。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) ChannelsForRule(ruleID uint) ([]Channel, error) {
	channels := make([]Channel, 0, 4)
	if ruleID == 0 {
		return s.panelChannel()
	}
	bound := make([]uint, 0, 4)
	if err := s.db.Model(&RuleChannel{}).Where("rule_id = ?", ruleID).Pluck("channel_id", &bound).Error; err != nil {
		return nil, err
	}
	if len(bound) == 0 {
		return s.panelChannel()
	}
	if err := s.db.Where("id IN ? AND enabled = ?", bound, true).Order("type, id").Find(&channels).Error; err != nil {
		return nil, err
	}
	if len(channels) == 0 {
		// 绑定的渠道全被停用了：仍然保留面板，避免「告警彻底静默」。
		return s.panelChannel()
	}
	return channels, nil
}

// panelChannel 返回内置面板渠道。
//
// 返回 Returns:
//   - channels ([]Channel): 仅含面板渠道的列表。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) panelChannel() ([]Channel, error) {
	channels := make([]Channel, 0, 1)
	err := s.db.Where("type = ?", ChannelPanel).Limit(1).Find(&channels).Error
	return channels, err
}

// BindChannels 覆盖式设置某条规则绑定的渠道。
//
// 参数 Parameters:
//   - ruleID (uint): 规则主键。
//   - channelIDs ([]uint): 渠道主键列表；空表示解除全部外部渠道绑定（只剩面板）。
//
// 返回 Returns:
//   - err (error): 写入失败时返回非 nil。
func (s *Store) BindChannels(ruleID uint, channelIDs []uint) error {
	if ruleID == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("rule_id = ?", ruleID).Delete(&RuleChannel{}).Error; err != nil {
			return err
		}
		seen := make(map[uint]bool, len(channelIDs))
		rows := make([]RuleChannel, 0, len(channelIDs))
		for _, id := range channelIDs {
			if id == 0 || seen[id] {
				continue
			}
			seen[id] = true
			rows = append(rows, RuleChannel{RuleID: ruleID, ChannelID: id})
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Create(&rows).Error
	})
}

// BindingsByRule 批量返回规则到渠道主键的映射（规则列表页展示「通知方式」列用）。
//
// 参数 Parameters:
//   - ruleIDs ([]uint): 规则主键列表。
//
// 返回 Returns:
//   - bindings (map[uint][]uint): 规则主键到渠道主键列表的映射。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) BindingsByRule(ruleIDs []uint) (map[uint][]uint, error) {
	bindings := make(map[uint][]uint, len(ruleIDs))
	if len(ruleIDs) == 0 {
		return bindings, nil
	}
	rows := make([]RuleChannel, 0, len(ruleIDs)*2)
	if err := s.db.Where("rule_id IN ?", ruleIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		bindings[row.RuleID] = append(bindings[row.RuleID], row.ChannelID)
	}
	return bindings, nil
}

// LogNotification 记录一次发送尝试。
//
// 参数 Parameters:
//   - record (*Notification): 记录内容。
//
// 返回 Returns:
//   - err (error): 写入失败时返回非 nil。
func (s *Store) LogNotification(record *Notification) error {
	return s.db.Create(record).Error
}

// RecentNotifications 返回最近的发送记录（排障用）。
//
// 参数 Parameters:
//   - limit (int): 条数上限。
//
// 返回 Returns:
//   - records ([]Notification): 记录列表。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) RecentNotifications(limit int) ([]Notification, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	records := make([]Notification, 0, limit)
	err := s.db.Order("id DESC").Limit(limit).Find(&records).Error
	return records, err
}
