package collector

import (
	"context"
	"fmt"
	"log/slog"
	"time"
	"unicode/utf8"

	collectorv1 "monitor-server/api/proto/collector/v1"
	"monitor-server/internal/state"
)

// maxPerceptionEvidence 是单条感知信号证据字段的大小上限（与 OpsMini 64KB diff 正文口径对齐；
// 客户机侧已做安全裁剪保证合法 JSON，这里再校验一次，防止异常 Agent 把库当对象存储用）。
const maxPerceptionEvidence = 64 << 10

// handlePerception 落一批感知信号：客户机本地快照 diff / 登录日志解析的产物。
//
// 只做校验与转写，不做去重/聚合——那是 webserver 事件中心（Bus）的职责，
// 队列表只是两侧解耦的传输层（Collector 写、webserver 拉干）。
//
// 参数 Parameters:
//   - batch (*collectorv1.PerceptionBatch): Agent 上报的感知批次。
//
// 返回 Returns:
//   - err (error): 校验失败或写库失败时返回非 nil（调用方会终止该流会话）。
func (s *Service) handlePerception(batch *collectorv1.PerceptionBatch) error {
	if batch.GetAgentId() == "" {
		return fmt.Errorf("agent_id is required")
	}
	signals := batch.GetSignals()
	if len(signals) == 0 {
		return nil
	}
	rows := make([]*state.PerceptionSignalRow, 0, len(signals))
	for _, sig := range signals {
		if sig == nil || sig.GetId() == "" || sig.GetFamily() == "" || sig.GetSubject() == "" {
			continue
		}
		evidence := sig.GetEvidenceJson()
		if len(evidence) > maxPerceptionEvidence {
			evidence = evidence[:maxPerceptionEvidence]
		}
		rows = append(rows, &state.PerceptionSignalRow{
			AgentID:  batch.GetAgentId(),
			SignalID: truncateID(sig.GetId()),
			Kind:     truncateBytes(sig.GetKind(), 16),
			Family:   truncateBytes(sig.GetFamily(), 64),
			// 按列宽截断：Windows 计划任务的完整路径（\Microsoft\Windows\...）
			// 会让 fingerprint 超过 128 —— 不截断的话整批 INSERT 失败
			// （SQLSTATE 22001），Agent 重试死循环，队列无限积压。
			Fingerprint:  truncateBytes(sig.GetFingerprint(), 128),
			Subject:      truncateBytes(sig.GetSubject(), 256),
			Severity:     truncateBytes(sig.GetSeverity(), 16),
			Message:      truncateBytes(sig.GetMessage(), 512),
			EvidenceJSON: evidence,
			Tags:         truncateBytes(sig.GetTags(), 256),
			ObservedAt:   time.Unix(0, sig.GetObservedAtUnixNano()).UTC(),
		})
	}
	if len(rows) == 0 {
		return nil
	}
	if err := s.store.SavePerceptionSignals(context.Background(), rows); err != nil {
		slog.Warn("save perception signals failed", "agent_id", batch.GetAgentId(),
			"count", len(rows), "error", err)
		return err
	}
	slog.Info("perception signals queued", "agent_id", batch.GetAgentId(), "count", len(rows))
	return nil
}

// truncateID 信号 ID 统一截到 32 字符（与事件中心 Signal.ID 列宽一致）。
func truncateID(id string) string {
	if len(id) > 32 {
		return id[:32]
	}
	return id
}

// truncateBytes 按列宽截断字符串（在 UTF-8 字符边界上截，不切坏多字节字符）。
//
// 参数 Parameters:
//   - value (string): 原始字符串。
//   - max (int): 最大字节数。
//
// 返回 Returns:
//   - truncated (string): 截断后的字符串。
func truncateBytes(value string, max int) string {
	if len(value) <= max {
		return value
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}
