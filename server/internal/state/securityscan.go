package state

import (
	"context"
	"time"
)

// SecurityScan 对应 sec_agent_scans 表：一次来自 monitor-agent 的远程安全检查结果。
//
// 与 webserver 侧 securitysvc.SecAgentScan 是同一张表的两端视角：
// Collector 负责写入（本文件），webserver 负责读取与展示。
// 表结构必须与 securitysvc 的定义保持一致，字段名两边同步改。
type SecurityScan struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// AgentID 上报主机。
	AgentID string `gorm:"column:agent_id;size:128;not null;index" json:"agentId"`
	// ScanID 扫描批次（中心生成的纳秒时间戳，Agent 原样回传）。
	ScanID int64 `gorm:"column:scan_id;not null" json:"scanId"`
	// Kind 结果类型：baseline / threat。
	Kind string `gorm:"column:kind;size:16;not null" json:"kind"`
	// Score 基线得分（threat 类为 0）。
	Score int `gorm:"column:score;not null;default:0" json:"score"`
	// PayloadJSON 自包含结果 JSON（items / findings 数组）。
	PayloadJSON string `gorm:"column:payload_json;type:text" json:"payloadJson"`
	// CreatedAt 上报时间。
	CreatedAt time.Time `gorm:"column:create_time;index" json:"createdAt"`
}

// TableName 返回表名。
func (SecurityScan) TableName() string { return "sec_agent_scans" }

// SaveSecurityScan 落一条远程安全检查结果（幂等：同 agent+scan+kind 只留一条）。
//
// 参数 Parameters:
//   - ctx (context.Context): 写入超时与取消控制。
//   - row (*SecurityScan): 待写入的行；CreatedAt 为零值时自动补当前 UTC 时间。
//
// 返回 Returns:
//   - err (error): PostgreSQL 不可用或写库失败时返回非 nil。
func (s *Store) SaveSecurityScan(ctx context.Context, row *SecurityScan) error {
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now().UTC()
	}
	return s.db.WithContext(ctx).Where(SecurityScan{
		AgentID: row.AgentID, ScanID: row.ScanID, Kind: row.Kind,
	}).Assign(*row).FirstOrCreate(row).Error
}
