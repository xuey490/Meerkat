package state

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"
)

// PerceptionSignalRow 对应 ec_signal_queue 表：monitor-agent 感知信号的落地队列。
//
// 与 webserver 侧 eventcenter.PerceptionQueueRow 是同一张表的两端视角：
// Collector 负责写入（本文件），webserver 的事件中心负责拉干（读后删除）并进入
// 去重 → 聚合 → 策略管线。表结构必须与 eventcenter 的定义保持一致，字段名两边同步改。
type PerceptionSignalRow struct {
	// ID 自增主键（消费水位）。
	ID uint64 `gorm:"primaryKey;autoIncrement" json:"id"`
	// AgentID 上报主机。
	AgentID string `gorm:"column:agent_id;size:128;not null;index" json:"agentId"`
	// SignalID 客户机生成的信号 ID（32 位十六进制）。
	SignalID string `gorm:"column:signal_id;size:32;not null" json:"signalId"`
	// Kind 信号大类：change / auth / file / proc / net / log。
	Kind string `gorm:"column:kind;size:16;not null" json:"kind"`
	// Family 事件场景：change / auth.anomaly / proc.anomaly / net.anomaly / log_growth。
	Family string `gorm:"column:family;size:64;not null" json:"family"`
	// Fingerprint 稳定指纹。
	Fingerprint string `gorm:"column:fingerprint;size:128;not null" json:"fingerprint"`
	// Subject 信号对象（文件路径 / IP / unit 名 / 包名）。
	Subject string `gorm:"column:subject;size:256;not null" json:"subject"`
	// Severity 等级：info / low / medium / high / critical。
	Severity string `gorm:"column:severity;size:16;not null" json:"severity"`
	// Message 人类可读描述。
	Message string `gorm:"column:message;size:512" json:"message"`
	// EvidenceJSON 证据元数据 JSON（diff 摘要 / 哈希；不含敏感正文）。
	EvidenceJSON string `gorm:"column:evidence_json;type:text" json:"evidenceJson"`
	// Tags 逗号分隔标签。
	Tags string `gorm:"column:tags;size:256" json:"tags"`
	// ObservedAt 客户机观测时间。
	ObservedAt time.Time `gorm:"column:observed_at;index" json:"observedAt"`
	// CreatedAt 落库时间（即队列入队时间）。
	CreatedAt time.Time `gorm:"column:create_time;index" json:"createdAt"`
}

// TableName 返回队列表名（webserver 事件中心按同名表拉干）。
func (PerceptionSignalRow) TableName() string { return "ec_signal_queue" }

// maxPerceptionBatch 是单条 INSERT 语句写入的行数上限（防异常 Agent 刷库，
// 同时避免超长 VALUES 列表超过 SQL 参数上限）。超过时按块分批写，不再截断——
// 截断即永久丢失：Agent 在 RPC 成功后已提交本地队列，被截断的信号无从补传。
const maxPerceptionBatch = 500

// SavePerceptionSignals 把一批感知信号写入队列表。
//
// 超过 maxPerceptionBatch 的批次按块循环写入（每块一条 INSERT），保证全部落库。
//
// 参数 Parameters:
//   - ctx (context.Context): 写入超时与取消控制。
//   - rows ([]*PerceptionSignalRow): 待写入行；CreatedAt 为零值自动补 UTC 时间。
//
// 返回 Returns:
//   - err (error): 任一块写库失败时返回非 nil（已写块不回滚，重试由 Agent 侧
//     队列提交语义保证不丢）。
func (s *Store) SavePerceptionSignals(ctx context.Context, rows []*PerceptionSignalRow) error {
	if len(rows) == 0 {
		return nil
	}
	now := time.Now().UTC()
	for _, row := range rows {
		if row.CreatedAt.IsZero() {
			row.CreatedAt = now
		}
		if row.ObservedAt.IsZero() {
			row.ObservedAt = now
		}
		// P1-8：evidence_json 是 Agent 直通上报的证据元数据。非法 JSON 一旦
		// 入库，webserver 事件中心按 jsonb/text 解析时会整批失败；这里按
		// json.Valid 校验，非法记 WARN 并置空丢弃该字段，不拒绝整批信号。
		// 空串在 text 列安全，下游 ingest 对空证据按 TrimSpace 判空跳过。
		if strings.TrimSpace(row.EvidenceJSON) != "" && !json.Valid([]byte(row.EvidenceJSON)) {
			slog.Warn("perception evidence json invalid, dropped",
				"agent_id", row.AgentID, "signal_id", row.SignalID, "bytes", len(row.EvidenceJSON))
			row.EvidenceJSON = ""
		}
	}
	for start := 0; start < len(rows); start += maxPerceptionBatch {
		end := start + maxPerceptionBatch
		if end > len(rows) {
			end = len(rows)
		}
		chunk := rows[start:end]
		if err := s.db.WithContext(ctx).Create(&chunk).Error; err != nil {
			return err
		}
	}
	return nil
}
