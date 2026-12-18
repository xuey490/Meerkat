// Package securitysvc 是主机安全中心的持久化与调度层：把 internal/security
// 的纯检查结果落库、计算安全评分、维护 FIM 基线与威胁台账，并驱动后台巡检循环。
package securitysvc

import (
	"time"

	"gorm.io/gorm"
)

// SecBaselineResult 对应 sec_baseline_results 表：一次基线扫描中的一项结果。
// 按 scan_id 分批，永不覆盖历史，支持「上周 vs 本周」对比。
type SecBaselineResult struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// ScanID 扫描批次（纳秒时间戳）。
	ScanID int64 `gorm:"column:scan_id;not null;index" json:"scanId"`
	// AgentID 归属主机：空串表示中心本机。
	AgentID string `gorm:"column:agent_id;size:128;not null;default:'';index" json:"agentId"`
	// Category 分类（ssh/password/account/file_perm/network/malware/patch/firewall/cron）。
	Category string `gorm:"column:category;size:32;not null" json:"category"`
	// ItemKey 检查项键。
	ItemKey string `gorm:"column:item_key;size:64;not null" json:"itemKey"`
	// Title 检查项名称。
	Title string `gorm:"column:title;size:256;not null" json:"title"`
	// Status 结果：pass / warn / fail。
	Status string `gorm:"column:status;size:8;not null" json:"status"`
	// Detail 实测详情。
	Detail string `gorm:"column:detail;size:1024;not null;default:''" json:"detail"`
	// Suggestion 整改建议。
	Suggestion string `gorm:"column:suggestion;size:1024;not null;default:''" json:"suggestion"`
	// Weight 权重。
	Weight int `gorm:"column:weight;not null;default:1" json:"weight"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
}

// TableName 返回表名。
func (SecBaselineResult) TableName() string { return "sec_baseline_results" }

// SecFimBaseline 对应 sec_fim_baselines 表：一个被监控文件的当前基准。
type SecFimBaseline struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// Path 文件路径（唯一）。
	Path string `gorm:"column:path;size:512;not null;uniqueIndex" json:"path"`
	// SHA256 当前基准哈希。
	SHA256 string `gorm:"column:sha256;size:64;not null" json:"sha256"`
	// Size 文件大小。
	Size int64 `gorm:"column:size;not null;default:0" json:"size"`
	// ModTime 修改时间。
	ModTime time.Time `gorm:"column:mod_time" json:"modTime"`
	// Enabled 是否启用监控。
	Enabled bool `gorm:"column:enabled;not null;default:true" json:"enabled"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:update_time" json:"updatedAt"`
}

// TableName 返回表名。
func (SecFimBaseline) TableName() string { return "sec_fim_baselines" }

// SecFimChange 对应 sec_fim_changes 表：一次文件变更事件。
type SecFimChange struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// AgentID 归属主机：空串表示中心本机。
	AgentID string `gorm:"column:agent_id;size:128;not null;default:'';index" json:"agentId"`
	// Path 文件路径。
	Path string `gorm:"column:path;size:512;not null" json:"path"`
	// OldSHA256 旧哈希（新增事件为空）。
	OldSHA256 string `gorm:"column:old_sha256;size:64;not null;default:''" json:"oldSha256"`
	// NewSHA256 新哈希（删除事件为空）。
	NewSHA256 string `gorm:"column:new_sha256;size:64;not null;default:''" json:"newSha256"`
	// Level 级别：warning / critical。
	Level string `gorm:"column:level;size:16;not null" json:"level"`
	// Message 描述（删除/修改/新增）。
	Message string `gorm:"column:message;size:512;not null" json:"message"`
	// CreatedAt 变更时间。
	CreatedAt time.Time `gorm:"column:create_time;index" json:"createdAt"`
}

// TableName 返回表名。
func (SecFimChange) TableName() string { return "sec_fim_changes" }

// SecThreatFinding 对应 sec_threat_findings 表：一个威胁条目。
// 按 kind+name 去重；进程被消灭前每轮扫描都会刷新 last_seen，
// 只有「本轮没再看到」或「人工标记」才会 resolved。
type SecThreatFinding struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// AgentID 归属主机：空串表示中心本机。
	AgentID string `gorm:"column:agent_id;size:128;not null;default:'';index" json:"agentId"`
	// Kind 类别：process / cron / startup / config。
	Kind string `gorm:"column:kind;size:16;not null;uniqueIndex:uniq_sec_threat" json:"kind"`
	// Name 威胁名（进程名/路径/注册表项等，去重键）。
	Name string `gorm:"column:name;size:512;not null;uniqueIndex:uniq_sec_threat" json:"name"`
	// Detail 详情。
	Detail string `gorm:"column:detail;size:1024;not null;default:''" json:"detail"`
	// Severity 严重度：info / warning / critical。
	Severity string `gorm:"column:severity;size:16;not null" json:"severity"`
	// Status 状态：active / resolved。
	Status string `gorm:"column:status;size:16;not null;default:'active';index" json:"status"`
	// FirstSeen 首次发现。
	FirstSeen time.Time `gorm:"column:first_seen" json:"firstSeen"`
	// LastSeen 最近一次发现。
	LastSeen time.Time `gorm:"column:last_seen" json:"lastSeen"`
	// ResolvedAt 处理时间。
	ResolvedAt *time.Time `gorm:"column:resolved_at" json:"resolvedAt"`
}

// TableName 返回表名。
func (SecThreatFinding) TableName() string { return "sec_threat_findings" }

// SecAgentScan 对应 sec_agent_scans 表：一次来自 monitor-agent 的远程检查结果。
// PayloadJSON 是检查包的自包含 JSON（结构随 kind 不同：baseline / threat / fim）。
type SecAgentScan struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// AgentID 归属主机。
	AgentID string `gorm:"column:agent_id;size:128;not null;index" json:"agentId"`
	// ScanID 扫描批次。
	ScanID int64 `gorm:"column:scan_id;not null" json:"scanId"`
	// Kind 检查类型：baseline / threat。
	Kind string `gorm:"column:kind;size:16;not null" json:"kind"`
	// Score 该批次的计算得分（baseline 类有效；threat 类为 0）。
	Score int `gorm:"column:score;not null;default:0" json:"score"`
	// PayloadJSON 原始结果 JSON。
	PayloadJSON string `gorm:"column:payload_json;type:text" json:"payloadJson"`
	// CreatedAt 上报时间。
	CreatedAt time.Time `gorm:"column:create_time;index" json:"createdAt"`
}

// TableName 返回表名。
func (SecAgentScan) TableName() string { return "sec_agent_scans" }

// Migrate 创建安全中心全部表（幂等）。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(
		&SecBaselineResult{}, &SecFimBaseline{}, &SecFimChange{},
		&SecThreatFinding{}, &SecAgentScan{},
	)
}
