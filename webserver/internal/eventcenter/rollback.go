// 处置事务回滚：把一个事件（或一次运行会话）执行过的可逆动作按逆序撤销。
//
// 对齐 OpsMini safety/journal.go 的 RollbackSessions：
//   - 只撤销记录为可逆且已成功执行的动作（隔离 / 封禁 / 冻结）；
//   - 逆序撤销（最新动作先撤），任何一步失败只记 undo_error 不中断其余步骤；
//   - 撤销成功后把动作标记 undone，后续自动/人工回滚不会重复处理；
//   - 不可逆动作（命令执行、截断日志等）不在本函数范围，报告会如实说明无法撤销。
//
// 自动回滚（验证失败）与人工回滚（事件详情按钮）共用同一实现，避免两套口径。
package eventcenter

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"
)

// revertibleTools 是验证失败/人工回滚时可撤销的动作。
var revertibleTools = map[string]bool{
	"quarantine_file": true,
	"block_ip":        true,
	"freeze_process":  true,
}

// RollbackStep 是一次撤销尝试的结果。
type RollbackStep struct {
	// ActionID 对应的动作审计主键。
	ActionID uint `json:"actionId"`
	// Op 动作工具名。
	Op string `json:"op"`
	// Target 动作目标（文件路径 / IP / 进程匹配串）。
	Target string `json:"target"`
	// OK 是否撤销成功。
	OK bool `json:"ok"`
	// Skipped 是否无需撤销（目标已恢复 / 无对应记录）。
	Skipped bool `json:"skipped"`
	// Detail 结果说明。
	Detail string `json:"detail"`
}

// RollbackReport 是一次回滚的汇总。
type RollbackReport struct {
	// Steps 每一步的撤销结果。
	Steps []RollbackStep `json:"steps"`
	// Undone 成功撤销数。
	Undone int `json:"undone"`
	// Skipped 跳过数（已恢复/无需撤销）。
	Skipped int `json:"skipped"`
	// Failed 失败数。
	Failed int `json:"failed"`
	// Message 汇总说明。
	Message string `json:"message"`
}

// rollbackActions 撤销满足条件的可逆动作（逆序）。
//
// 参数 Parameters:
//   - db (*gorm.DB): 监控库。
//   - exec (*SSHExecutor): 执行通道；nil 时直接返回空步骤。
//   - scope (string): 附加 WHERE 条件（如 "incident_id = ?" 或 "session_id = ?"）。
//   - args (...any): 条件参数。
//
// 返回 Returns:
//   - report (RollbackReport): 回滚结果。
func rollbackActions(db *gorm.DB, exec *SSHExecutor, scope string, args ...any) RollbackReport {
	report := RollbackReport{Steps: []RollbackStep{}}
	if db == nil || exec == nil {
		return report
	}
	var actions []ActionLog
	q := db.Where("undone = ? AND reversible = ? AND tool IN ? AND verdict IN ?",
		false, true, []string{"quarantine_file", "block_ip", "freeze_process"},
		[]string{ActionConfirm, ActionAllow})
	if strings.TrimSpace(scope) != "" {
		q = q.Where(scope, args...)
	}
	if err := q.Order("id DESC").Find(&actions).Error; err != nil {
		return report
	}
	for _, action := range actions {
		step := undoAction(db, exec, action)
		report.Steps = append(report.Steps, step)
		now := time.Now()
		switch {
		case step.OK:
			report.Undone++
			db.Model(&ActionLog{}).Where("id = ?", action.ID).
				Updates(map[string]any{"undone": true, "undone_at": now, "undo_error": ""})
		case step.Skipped:
			report.Skipped++
			// 目标已恢复/不存在：标记为已处理，避免后续回滚反复尝试。
			db.Model(&ActionLog{}).Where("id = ?", action.ID).
				Updates(map[string]any{"undone": true, "undone_at": now, "undo_error": step.Detail})
		default:
			report.Failed++
			db.Model(&ActionLog{}).Where("id = ?", action.ID).
				Update("undo_error", clipUndoError(step.Detail))
		}
	}
	if len(report.Steps) == 0 {
		report.Message = "没有可回滚的操作"
	} else {
		report.Message = fmt.Sprintf("已撤销 %d 项，%d 项无需撤销，%d 项失败",
			report.Undone, report.Skipped, report.Failed)
	}
	return report
}

// undoAction 撤销单条可逆动作。
func undoAction(db *gorm.DB, exec *SSHExecutor, action ActionLog) RollbackStep {
	step := RollbackStep{ActionID: action.ID, Op: action.Tool, Target: strings.TrimSpace(action.Args)}
	target := step.Target
	if target == "" {
		step.Detail = "动作参数缺失，无法撤销"
		return step
	}
	switch action.Tool {
	case "quarantine_file":
		var item QuarantineItem
		err := db.Where("incident_id = ? AND original_path = ? AND restored_at IS NULL", action.IncidentID, target).
			Order("id DESC").First(&item).Error
		if err != nil {
			step.Skipped = true
			step.Detail = "没有待还原的隔离记录"
			return step
		}
		if err := exec.RestoreQuarantine(&item); err != nil {
			step.Detail = err.Error()
			return step
		}
		db.Model(&QuarantineItem{}).Where("id = ?", item.ID).Update("restored_at", time.Now())
		step.OK = true
		step.Detail = "已还原 " + target
	case "block_ip":
		var block BlockedIP
		err := db.Where("incident_id = ? AND ip = ? AND released_at IS NULL", action.IncidentID, target).
			Order("id DESC").First(&block).Error
		if err != nil {
			step.Skipped = true
			step.Detail = "没有生效中的封禁记录"
			return step
		}
		if err := exec.UnblockIP(block.AgentID, block.IP); err != nil {
			step.Detail = err.Error()
			return step
		}
		db.Model(&BlockedIP{}).Where("id = ?", block.ID).Update("released_at", time.Now())
		step.OK = true
		step.Detail = "已解封 " + target
	case "freeze_process":
		agentID := action.AgentID
		if agentID == "" && action.IncidentID != "" {
			var inc Incident
			if db.First(&inc, "id = ?", action.IncidentID).Error == nil {
				agentID = inc.AgentID
			}
		}
		if agentID == "" {
			step.Detail = "动作缺少主机信息，无法恢复进程"
			return step
		}
		out, err := exec.ResumeProcess(agentID, target)
		if err != nil {
			step.Detail = err.Error()
			return step
		}
		if strings.Contains(out, "no-match") {
			step.Skipped = true
			step.Detail = "进程已不存在，无需恢复"
			return step
		}
		step.OK = true
		step.Detail = "已恢复进程 " + target
	default:
		step.Skipped = true
		step.Detail = "该操作不可撤销，需人工处理"
	}
	return step
}

// clipUndoError 截断回滚失败原因到列宽以内。
func clipUndoError(s string) string {
	if len(s) <= 512 {
		return s
	}
	return s[:512]
}

// RollbackIncident 人工回滚一个事件执行过的可逆动作。
//
// 对齐 OpsMini POST /sentinel/incidents/:id/rollback：自动回滚只在验证失败时
// 触发，人工看到已结束的事件不认同它的改动时，由本方法按逆序撤销。
//
// 参数 Parameters:
//   - incidentID (string): 事件 ID。
//   - operator (string): 操作人（写审计用）。
//
// 返回 Returns:
//   - report (RollbackReport): 回滚结果。
//   - err (error): 事件不存在、急停中或通道不可用时返回非 nil。
func (s *Service) RollbackIncident(incidentID, operator string) (RollbackReport, error) {
	if s == nil || s.db == nil {
		return RollbackReport{}, errors.New("事件中心不可用")
	}
	if err := s.requireActive(); err != nil {
		return RollbackReport{}, err
	}
	var inc Incident
	if err := s.db.First(&inc, "id = ?", incidentID).Error; err != nil {
		return RollbackReport{}, err
	}
	if s.Exec == nil {
		return RollbackReport{}, errors.New("SSH 处置通道不可用")
	}
	report := rollbackActions(s.db, s.Exec, "incident_id = ?", incidentID)
	if len(report.Steps) > 0 {
		s.recordAction(inc, "rollback", incidentID, "low", ActionConfirm, report.Message, operator, false, 0)
	}
	return report, nil
}

// rollbackReversibleActions 回滚本次运行产生的可逆动作。
//
// 按 incident 范围撤销未回滚的可逆动作：AI 响应工具经 Service.Do* 落库时
// session_id 为空（人工/自动共用的动作审计口径），按 session 过滤会漏掉全部
// 真实动作；同一事件未回滚的可逆动作本就应当作为一个事务整体撤销。
func (e *Engine) rollbackReversibleActions(inc Incident, sessionID string) {
	if e == nil || e.Exec == nil || inc.ID == "" {
		return
	}
	_ = sessionID
	report := rollbackActions(e.DB, e.Exec, "incident_id = ?", inc.ID)
	if report.Undone > 0 || report.Failed > 0 {
		slog.Info("eventcenter: rolled back reversible actions",
			"incident", inc.ID, "undone", report.Undone, "skipped", report.Skipped, "failed", report.Failed)
	}
}
