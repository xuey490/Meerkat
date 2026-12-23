package eventcenter

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

// PerceptionQueueRow 对应 ec_signal_queue 表：monitor-agent 感知信号的落地队列。
//
// 与 collector 侧 state.PerceptionSignalRow 是同一张表的两端视角：
// Collector 负责写入，本包负责拉干（读后删除）并送入 Bus 管线
// （去重 → 聚合 → 策略引擎 → 事件/攻击链）。表结构必须与 collector 的
// 定义保持一致，字段名两边同步改。
type PerceptionQueueRow struct {
	// ID 自增主键（消费顺序）。
	ID uint64 `gorm:"primaryKey;autoIncrement" json:"id"`
	// AgentID 上报主机。
	AgentID string `gorm:"column:agent_id;size:128;not null;index" json:"agentId"`
	// SignalID 客户机生成的信号 ID。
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
	// EvidenceJSON 证据元数据 JSON。
	EvidenceJSON string `gorm:"column:evidence_json;type:text" json:"evidenceJson"`
	// Tags 逗号分隔标签。
	Tags string `gorm:"column:tags;size:256" json:"tags"`
	// ObservedAt 客户机观测时间。
	ObservedAt time.Time `gorm:"column:observed_at;index" json:"observedAt"`
	// CreatedAt 落库时间。
	CreatedAt time.Time `gorm:"column:create_time;index" json:"createdAt"`
}

// TableName 返回队列表名。
func (PerceptionQueueRow) TableName() string { return "ec_signal_queue" }

// queueDrainInterval 是拉干队列的节奏。
//
// 对齐 OpsMini 的 2s 信号轮询：队列拉干是纯索引扫描 + 批量读写，2s 一轮的
// 开销可忽略；更快拉干意味着感知信号从落库到进管线的平均延迟从 ~2.5s 降到 ~1s，
// 端到端（Agent 采集 → 事件呈现）的「延迟感」显著缩小。
const queueDrainInterval = 2 * time.Second

// queueDrainBatch 是单轮拉干上限。
const queueDrainBatch = 500

// startQueueDrain 启动队列拉干循环（2s 一轮，读后删除）。
func (s *Service) startQueueDrain(ctx context.Context) {
	go func() {
		t := time.NewTicker(queueDrainInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.drainQueue()
			}
		}
	}()
}

// drainQueue 取一批队列信号送入管线并删除已消费行。
//
// 读后删除是单实例 webserver 的约定（与 SSE hub 等既有组件一致）：Publish 进
// Bus 后即使聚合失败也只是丢一条日志，不回滚删除——信号的价值在于进管线，
// 不是在队列里常驻。
func (s *Service) drainQueue() {
	var rows []PerceptionQueueRow
	if err := s.db.Order("id ASC").Limit(queueDrainBatch).Find(&rows).Error; err != nil {
		return
	}
	if len(rows) == 0 {
		return
	}
	ids := make([]uint64, 0, len(rows))
	for i := range rows {
		severity := rows[i].Severity
		evidence := rows[i].EvidenceJSON
		ignored := false
		if IsChangeSignalRow(rows[i]) {
			// 变更事实层订阅：先落库并做规则复核（唯一复核引擎 change/review.go）。
			// 放在 Publish 之前：事实先落库，事件再聚合，避免事件引用了不存在的变更。
			// 可疑变更必须升 high（对标 OpsMini）：升级发生在进聚合之前，
			// 否则事件以 info 建好，change-review 策略永远匹配不上。
			if s.changeSink != nil {
				result := s.changeSink(rows[i], evidence)
				if result.Verdict == "ignored" {
					ignored = true
				} else if result.Verdict != "" {
					if result.Verdict == ChangeVerdictSuspicious {
						severity = SeverityHigh
					}
					evidence = mergeReviewEvidence(evidence, result)
				} else {
					severity, evidence = s.applyChangeReview(rows[i])
				}
			} else {
				severity, evidence = s.applyChangeReview(rows[i])
			}
		}
		if ignored {
			ids = append(ids, rows[i].ID)
			continue
		}
		s.Publish(Signal{
			ID:          rows[i].SignalID,
			AgentID:     rows[i].AgentID,
			AgentName:   s.agentNameCached(rows[i].AgentID),
			Kind:        rows[i].Kind,
			Source:      "agent/perception",
			Subject:     rows[i].Subject,
			Family:      rows[i].Family,
			Fingerprint: rows[i].Fingerprint,
			Severity:    severity,
			Message:     rows[i].Message,
			Evidence:    evidence,
			Tags:        rows[i].Tags,
			ObservedAt:  rows[i].ObservedAt,
			CreatedAt:   rows[i].CreatedAt,
		})
		ids = append(ids, rows[i].ID)
	}
	if err := s.db.Where("id IN ?", ids).Delete(&PerceptionQueueRow{}).Error; err != nil {
		slog.Warn("eventcenter: 感知队列删除已消费行失败", "error", err)
	}
}

// --- 主机名缓存（信号与事件冗余主机名用） --------------------------------------

const agentNameTTL = 5 * time.Minute

// agentNameCached 查询主机名，带 5 分钟缓存（agents 表由 Collector 维护，
// webserver 只读；不缓存的查询会随信号频率放大）。
func (s *Service) agentNameCached(agentID string) string {
	if agentID == "" {
		return ""
	}
	s.nameMu.Lock()
	if name, ok := s.nameCache[agentID]; ok && time.Since(s.nameCacheAt[agentID]) < agentNameTTL {
		s.nameMu.Unlock()
		return name
	}
	s.nameMu.Unlock()
	name := s.agentName(agentID)
	s.nameMu.Lock()
	s.nameCache[agentID] = name
	s.nameCacheAt[agentID] = time.Now()
	s.nameMu.Unlock()
	return name
}

// IsChangeSignalRow 判断队列行是否属于变更类信号。
//
// 同时看 family 与 kind：采集器可能把变更报成 family=change、kind=change，
// 也可能用更具体的 kind（file）。只认 family 会漏掉后一种。
//
// 参数 Parameters:
//   - row (PerceptionQueueRow): 队列行。
//
// 返回 Returns:
//   - isChange (bool): 是否变更类。
func IsChangeSignalRow(row PerceptionQueueRow) bool {
	return strings.EqualFold(strings.TrimSpace(row.Family), "change") ||
		strings.EqualFold(strings.TrimSpace(row.Kind), "change")
}
