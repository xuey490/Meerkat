package monitor

import (
	"fmt"
	"log/slog"
	"strings"

	"gorm.io/gorm"
)

// PurgeAgentDataResult 是一次「删除服务器及其全部关联数据」的结果（数据库部分）。
type PurgeAgentDataResult struct {
	// AgentID 被删除的主机标识。
	AgentID string `json:"agentId"`
	// InfluxCleared 时序库中该主机的指标是否已清理（由调用方在删库前完成并回填）。
	InfluxCleared bool `json:"influxCleared"`
	// Deleted 各表实际删除的行数（键为表名）。
	Deleted map[string]int64 `json:"deleted"`
	// Total 各表删除行数合计。
	Total int64 `json:"total"`
	// RecordingPaths 需要一并删除的会话录像相对路径（不直接下发给前端）。
	RecordingPaths []string `json:"-"`
}

// PurgeAgentData 在单个事务里删除某台主机在 PostgreSQL 中的全部关联数据。
//
// 覆盖范围（按模块）：
//   - 服务器自身：agents（含进程/温度/事件指标等序列化 JSON 列）、agent_ip_histories、
//     config_documents、service_probe_states、docker_container_states、metric_receipts、
//     outbox_events（key = agent_id）；
//   - 告警：alerts、alert_events、alert_notifications，以及该主机的单机告警规则
//     （alert_rules scope='agent' target=agent_id）与其渠道绑定；
//   - 维护窗口 maintenance_windows；
//   - 事件中心：ec_signals / ec_incidents / ec_runs / ec_actions / ec_quarantines /
//     ec_blocks / ec_campaigns / ec_signal_queue / ec_feedbacks；
//   - 变更：change_events / change_diffs / change_reviews / change_snapshots /
//     change_offsets / change_ignore / change_settings / change_chain_meta；
//   - 主机安全：sec_agent_scans / sec_baseline_results / sec_fim_changes / sec_threat_findings；
//   - AI 助手：sa_ai_chat_messages / sa_ai_reports / sa_ai_approvals；
//   - 远程运维：ssh_sessions / ssh_commands / rdp_sessions / remote_endpoints。
//
// 时序库指标由调用方先通过 DeleteAgentMetrics 清理；本方法不触碰 Influx。
//
// 参数 Parameters:
//   - agentID (string): 主机标识。
//
// 返回 Returns:
//   - result (*PurgeAgentDataResult): 各表删除行数与待删录像路径。
//   - err (error): 事务失败时返回非 nil（全部回滚）。
func (s *Service) PurgeAgentData(agentID string) (*PurgeAgentDataResult, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, fmt.Errorf("主机标识不能为空")
	}
	if s.db == nil {
		return nil, ErrMonitorDBDeleteFailed
	}
	result := &PurgeAgentDataResult{AgentID: agentID, Deleted: map[string]int64{}}

	// 删除前先收集会话录像路径，行删掉后就查不到了。
	var paths []string
	if err := s.db.Table("ssh_sessions").Where("agent_id = ? AND recording_path <> ''", agentID).
		Pluck("recording_path", &paths).Error; err == nil {
		result.RecordingPaths = append(result.RecordingPaths, paths...)
	}
	paths = nil
	if err := s.db.Table("rdp_sessions").Where("agent_id = ? AND recording_path <> ''", agentID).
		Pluck("recording_path", &paths).Error; err == nil {
		result.RecordingPaths = append(result.RecordingPaths, paths...)
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		// 各表删除语句：按依赖顺序（先子表后主表）。表不存在（42P01）视为该模块未启用，跳过。
		steps := []struct {
			table string
			query string
			args  []any
		}{
			// --- AI 助手（含按告警关联的会话，必须在删 alerts 之前执行子查询） ---
			{"sa_ai_chat_messages", `DELETE FROM sa_ai_chat_messages WHERE agent_id = ?
				OR (session_kind = 'alert' AND session_key IN (SELECT 'alert:' || id::text FROM alerts WHERE agent_id = ?))`,
				[]any{agentID, agentID}},
			{"sa_ai_reports", `DELETE FROM sa_ai_reports WHERE agent_id = ?`, []any{agentID}},
			{"sa_ai_approvals", `DELETE FROM sa_ai_approvals WHERE target = ?`, []any{agentID}},

			// --- 告警：通知 → 事件 → 记录 → 单机规则 ---
			{"alert_notifications", `DELETE FROM alert_notifications WHERE alert_id IN (SELECT id FROM alerts WHERE agent_id = ?)
				OR rule_id IN (SELECT id FROM alert_rules WHERE scope = 'agent' AND target = ?)`, []any{agentID, agentID}},
			{"alert_rule_channels", `DELETE FROM alert_rule_channels WHERE rule_id IN (SELECT id FROM alert_rules WHERE scope = 'agent' AND target = ?)`,
				[]any{agentID}},
			{"alert_events", `DELETE FROM alert_events WHERE agent_id = ?
				OR alert_id IN (SELECT id FROM alerts WHERE agent_id = ?)`, []any{agentID, agentID}},
			{"alerts", `DELETE FROM alerts WHERE agent_id = ?`, []any{agentID}},
			{"alert_rules", `DELETE FROM alert_rules WHERE scope = 'agent' AND target = ?`, []any{agentID}},
			{"maintenance_windows", `DELETE FROM maintenance_windows WHERE agent_id = ?`, []any{agentID}},

			// --- 事件中心 ---
			{"ec_feedbacks", `DELETE FROM ec_feedbacks WHERE signal_id IN (SELECT id FROM ec_signals WHERE agent_id = ?)`,
				[]any{agentID}},
			{"ec_runs", `DELETE FROM ec_runs WHERE incident_id IN (SELECT id FROM ec_incidents WHERE agent_id = ?)
				OR (session_id <> '' AND session_id IN (SELECT session_id FROM ec_incidents WHERE agent_id = ?))`,
				[]any{agentID, agentID}},
			{"ec_actions", `DELETE FROM ec_actions WHERE agent_id = ?
				OR incident_id IN (SELECT id FROM ec_incidents WHERE agent_id = ?)`, []any{agentID, agentID}},
			{"ec_quarantines", `DELETE FROM ec_quarantines WHERE agent_id = ?
				OR incident_id IN (SELECT id FROM ec_incidents WHERE agent_id = ?)`, []any{agentID, agentID}},
			{"ec_blocks", `DELETE FROM ec_blocks WHERE agent_id = ?`, []any{agentID}},
			{"ec_signals", `DELETE FROM ec_signals WHERE agent_id = ?
				OR incident_id IN (SELECT id FROM ec_incidents WHERE agent_id = ?)`, []any{agentID, agentID}},
			{"ec_incidents", `DELETE FROM ec_incidents WHERE agent_id = ?`, []any{agentID}},
			{"ec_campaigns", `DELETE FROM ec_campaigns WHERE agent_id = ?`, []any{agentID}},
			{"ec_signal_queue", `DELETE FROM ec_signal_queue WHERE agent_id = ?`, []any{agentID}},

			// --- 变更管理 ---
			{"change_diffs", `DELETE FROM change_diffs WHERE agent_id = ?`, []any{agentID}},
			{"change_reviews", `DELETE FROM change_reviews WHERE agent_id = ?`, []any{agentID}},
			{"change_snapshots", `DELETE FROM change_snapshots WHERE agent_id = ?`, []any{agentID}},
			{"change_events", `DELETE FROM change_events WHERE agent_id = ?`, []any{agentID}},
			{"change_offsets", `DELETE FROM change_offsets WHERE agent_id = ?`, []any{agentID}},
			{"change_ignore", `DELETE FROM change_ignore WHERE agent_id = ?`, []any{agentID}},
			{"change_settings", `DELETE FROM change_settings WHERE agent_id = ?`, []any{agentID}},
			{"change_chain_meta", `DELETE FROM change_chain_meta WHERE agent_id = ?`, []any{agentID}},

			// --- 主机安全 ---
			{"sec_agent_scans", `DELETE FROM sec_agent_scans WHERE agent_id = ?`, []any{agentID}},
			{"sec_baseline_results", `DELETE FROM sec_baseline_results WHERE agent_id = ?`, []any{agentID}},
			{"sec_fim_changes", `DELETE FROM sec_fim_changes WHERE agent_id = ?`, []any{agentID}},
			{"sec_threat_findings", `DELETE FROM sec_threat_findings WHERE agent_id = ?`, []any{agentID}},

			// --- 远程运维 ---
			{"ssh_commands", `DELETE FROM ssh_commands WHERE session_id IN (SELECT id FROM ssh_sessions WHERE agent_id = ?)`,
				[]any{agentID}},
			{"ssh_sessions", `DELETE FROM ssh_sessions WHERE agent_id = ?`, []any{agentID}},
			{"rdp_sessions", `DELETE FROM rdp_sessions WHERE agent_id = ?`, []any{agentID}},
			{"remote_endpoints", `DELETE FROM remote_endpoints WHERE agent_id = ?`, []any{agentID}},

			// --- 采集与服务器自身 ---
			{"agent_ip_histories", `DELETE FROM agent_ip_histories WHERE agent_id = ?`, []any{agentID}},
			{"metric_receipts", `DELETE FROM metric_receipts WHERE agent_id = ?`, []any{agentID}},
			{"outbox_events", `DELETE FROM outbox_events WHERE key = ?`, []any{agentID}},
			{"config_documents", `DELETE FROM config_documents WHERE agent_id = ?`, []any{agentID}},
			{"service_probe_states", `DELETE FROM service_probe_states WHERE agent_id = ?`, []any{agentID}},
			{"docker_container_states", `DELETE FROM docker_container_states WHERE agent_id = ?`, []any{agentID}},
			{"agents", `DELETE FROM agents WHERE id = ?`, []any{agentID}},
		}
		for _, step := range steps {
			res := tx.Exec(step.query, step.args...)
			if res.Error != nil {
				if isUndefinedTable(res.Error) {
					continue
				}
				slog.Error("删除主机关联数据失败", "agent_id", agentID, "table", step.table, "error", res.Error)
				return fmt.Errorf("删除 %s 失败: %w", step.table, res.Error)
			}
			if res.RowsAffected > 0 {
				result.Deleted[step.table] += res.RowsAffected
				result.Total += res.RowsAffected
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
