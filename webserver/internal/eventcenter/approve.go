// 挂起运行的审批续跑：回答「待确认动作」的批准/拒绝，并继续一次被挂起的处置。
//
// 对齐 OpsMini POST /sentinel/incidents/:id/approve + incidentRunner.ResumeIncident：
//   - 只有 status=awaiting_approval 且带 approval_id 的事件可以审批；
//   - 审批记录从 pending 原子地改为 approved/rejected（防双击重复续跑）；
//   - 批准：执行待确认动作并继续推理；拒绝：取消动作并让模型基于现状收尾；
//   - 续跑中再次需要确认：保持挂起并生成新的 approval_id；
//   - 批准执行的动作同样要复核：复核未通过事件进入 resolved_unverified。
package eventcenter

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PendingApproval 是事件详情里展示的待确认动作（来自 sa_ai_approvals）。
type PendingApproval struct {
	ID          string    `json:"id"`
	Tool        string    `json:"tool"`
	Command     string    `json:"command"`
	Summary     string    `json:"summary"`
	Target      string    `json:"target"`
	Level       string    `json:"level"`
	ReasonsJSON string    `json:"reasonsJson"`
	Status      string    `json:"status"`
	ExpiresAt   time.Time `json:"expiresAt"`
	CreatedAt   time.Time `json:"createdAt"`
}

// ApproveResult 是一次审批续跑的结果。
type ApproveResult struct {
	Approved bool   `json:"approved"`
	Summary  string `json:"summary"`
	Status   string `json:"status"`
}

// clipOperator 截断操作人字段到列宽以内。
func clipOperator(s string) string {
	runes := []rune(s)
	if len(runes) <= 64 {
		return s
	}
	return string(runes[:64])
}

// ApproveIncident 回答挂起运行的待确认动作，并在决定后继续执行。
//
// 参数 Parameters:
//   - incidentID (string): 事件 ID。
//   - approved (bool): true=批准执行待确认动作；false=拒绝并取消。
//   - operator (string): 决定人（审批留痕与动作审计用）。
//
// 返回 Returns:
//   - result (*ApproveResult): 续跑后的摘要与事件状态。
//   - err (error): 事件状态不允许审批、审批记录已被决定或 Runner 不支持续跑时返回非 nil。
func (s *Service) ApproveIncident(incidentID string, approved bool, operator string) (*ApproveResult, error) {
	if s == nil || s.db == nil || s.Engine == nil {
		return nil, errors.New("事件中心不可用")
	}
	var inc Incident
	if err := s.db.First(&inc, "id = ?", incidentID).Error; err != nil {
		return nil, err
	}
	if inc.Status != IncidentAwaitingApproval || inc.ApprovalID == "" {
		return nil, fmt.Errorf("该事件当前没有待确认的操作（status=%s）", inc.Status)
	}
	resumer, ok := s.Engine.Runner.(ResumeRunner)
	if !ok {
		return nil, errors.New("自主处置 Runner 不支持续跑")
	}
	// 原子占用审批记录：只有 pending 能改终态，双击/陈旧页面不会重复续跑。
	if s.webDB != nil {
		now := time.Now()
		next := "rejected"
		if approved {
			next = "approved"
		}
		res := s.webDB.Table("sa_ai_approvals").
			Where("id = ? AND status = ?", inc.ApprovalID, "pending").
			Updates(map[string]any{"status": next, "operator": clipOperator(operator), "decided_at": now})
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected == 0 {
			var cur string
			_ = s.webDB.Table("sa_ai_approvals").Select("status").
				Where("id = ?", inc.ApprovalID).Scan(&cur).Error
			if cur == "" {
				cur = "已过期"
			}
			return nil, fmt.Errorf("审批记录当前状态为 %s，无法重复决定", cur)
		}
	}

	var susp Suspension
	if err := s.db.First(&susp, "approval_id = ?", inc.ApprovalID).Error; err != nil {
		// 审批已落终态但续跑现场丢失：如实置失败，避免页面一直挂着可点按钮。
		s.db.Model(&Incident{}).Where("id = ?", inc.ID).Updates(map[string]any{
			"status":      IncidentFailed,
			"approval_id": "",
			"summary":     "续跑失败：挂起现场已过期或不存在，请人工处置。",
			"updated_at":  time.Now(),
		})
		return nil, errors.New("挂起现场已过期或不存在，无法续跑")
	}

	var p TriggerPolicy
	if inc.PolicyID != 0 {
		s.db.First(&p, "id = ?", inc.PolicyID)
	}
	var signals []Signal
	s.db.Where("incident_id = ?", inc.ID).Order("observed_at").Limit(50).Find(&signals)
	mode := inc.Mode
	if mode == "" {
		mode = p.Mode
	}
	req := RunRequest{
		Incident:       inc,
		Policy:         p,
		Mode:           mode,
		Prompt:         strings.ReplaceAll(p.Prompt, "{title}", inc.Title),
		AllowedTools:   splitJSON(p.AllowTools),
		DeniedTools:    splitJSON(p.DenyTools),
		MaxWrites:      p.MaxWrites,
		AutoTools:      splitJSON(p.AutoTools),
		MaxSteps:       p.MaxSteps,
		MaxSeconds:     p.MaxSeconds,
		MaxTokens:      p.MaxTokens,
		Verify:         p.Verify,
		NoAutoRollback: p.NoAutoRollback,
		Signals:        signals,
	}
	if s.Engine.RelatedChanges != nil {
		req.RelatedChanges = s.Engine.RelatedChanges(inc)
	}

	// 续跑会重放推理循环，耗时可能数分钟；保持有界（10 分钟）。
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	res, runErr := resumer.ResumeIncident(ctx, ResumeRequest{
		RunRequest:      req,
		ApprovalID:      inc.ApprovalID,
		Approved:        approved,
		SuspensionState: susp.StateJSON,
	})

	var runRow Run
	_ = s.db.Where("incident_id = ? AND status = ?", inc.ID, "suspended").Order("id DESC").First(&runRow).Error

	// 续跑中再次遇到需确认动作：保持挂起并落新的现场。
	if res.Suspended {
		if runRow.ID != 0 {
			s.db.Model(&Run{}).Where("id = ?", runRow.ID).Updates(map[string]any{
				"status": "suspended", "session_id": res.SessionID,
				"steps": res.Steps, "tools": res.Tools, "writes": res.Writes,
				"tokens": res.Tokens, "summary": res.Summary,
			})
		}
		if res.ApprovalID != "" {
			s.Engine.saveSuspension(res.ApprovalID, inc.ID, runRow.ID, res.SuspensionState)
		}
		s.db.Model(&Incident{}).Where("id = ?", inc.ID).Updates(map[string]any{
			"status":      IncidentAwaitingApproval,
			"approval_id": res.ApprovalID,
			"session_id":  res.SessionID,
			"summary":     res.Summary,
			"updated_at":  time.Now(),
		})
		s.db.Where("approval_id = ?", inc.ApprovalID).Delete(&Suspension{})
		return &ApproveResult{Approved: approved, Summary: res.Summary, Status: IncidentAwaitingApproval}, nil
	}

	s.db.Where("approval_id = ?", inc.ApprovalID).Delete(&Suspension{})

	summary := strings.TrimSpace(res.Summary)
	status := IncidentResolved
	verifyState := ""
	switch {
	case runErr != nil:
		status = IncidentFailed
		summary = "续跑失败：" + runErr.Error()
	case res.NoModel:
		status = IncidentFailed
		if summary == "" {
			summary = "尚未配置可用的 AI 服务商与模型，无法继续处置。"
		}
	case !approved:
		status = IncidentSkipped
		if summary == "" {
			summary = "人工拒绝了待确认的操作"
		}
	default:
		// 批准只代表「允许做」，不代表「做成了」：执行后仍要跑策略断言复核。
		assertions := parseVerifyAssertions(req.Verify)
		if len(assertions) > 0 {
			ok, checks := s.Engine.runVerifyAssertions(inc, assertions)
			res.ActionChecks = checks
			if !ok {
				status = IncidentUnverified
				verifyState = "action-unverified"
				if summary != "" {
					summary += "\n\n动作执行后复核未通过：\n" + checks
				}
			}
		}
	}

	now := time.Now()
	runStatus := "success"
	switch {
	case runErr != nil || res.NoModel:
		runStatus = "failed"
	case status == IncidentSkipped:
		runStatus = "skipped"
	}
	if runRow.ID != 0 {
		upd := map[string]any{
			"status": runStatus, "session_id": res.SessionID,
			"steps": res.Steps, "tools": res.Tools, "writes": res.Writes,
			"tokens": res.Tokens, "summary": summary, "finished_at": now,
		}
		if res.ReportRel != "" {
			upd["report_rel"] = res.ReportRel
		}
		if res.ActionChecks != "" {
			upd["action_checks"] = res.ActionChecks
		}
		if runErr != nil {
			upd["error"] = runErr.Error()
		}
		s.db.Model(&Run{}).Where("id = ?", runRow.ID).Updates(upd)
	}
	incUpd := map[string]any{
		"status":       status,
		"approval_id":  "",
		"summary":      summary,
		"session_id":   res.SessionID,
		"verify_state": verifyState,
		"updated_at":   now,
		"closed_at":    now,
	}
	if res.ReportRel != "" {
		incUpd["report_rel"] = res.ReportRel
	}
	if res.ActionChecks != "" {
		incUpd["action_checks"] = res.ActionChecks
	}
	s.db.Model(&Incident{}).Where("id = ?", inc.ID).Updates(incUpd)

	if s.Engine.Notify != nil {
		decision := "拒绝"
		if approved {
			decision = "批准"
		}
		s.Engine.Notify(inc, fmt.Sprintf("【%s】%s — 人工%s后续跑\n%s",
			strings.ToUpper(inc.Severity), inc.Title, decision, truncateText(summary, 400)))
	}
	return &ApproveResult{Approved: approved, Summary: summary, Status: status}, nil
}
