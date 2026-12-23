// 手动补分析：对没有报告的事件按需跑一次只读分析并归档报告。
//
// 对齐 OpsMini「报告按钮」的兜底路径（归档报告缺失时按会话即时生成）：
// 自动运行可能因冷却/预算/挂起而没有产出报告，管理员在详情页点「生成报告」
// 时走这里——恒为 shadow 语义（ModeAsk 门控，不动手），运行记入 ec_runs
// （policy_name=manual），报告路径写回事件。
package eventcenter

import (
	"context"
	"errors"
	"strings"
	"time"
)

// manualReportBudget 是手动补分析的默认预算（步数/超时独立于策略，够做一次
// 只读取证即可；OpsMini 的 change-review 实测 12 步内可以完成取证+结论）。
const (
	manualReportMaxSteps   = 12
	manualReportMaxSeconds = 240
)

// manualReportPrompt 是手动补分析的提示词（只读取证与判定，对齐 change-review 结论格式）。
const manualReportPrompt = "请对事件「{title}」做只读深度分析，不要执行任何写操作：\n" +
	"1) 梳理关联信号与同期证据，判断这是真实风险还是误报；\n" +
	"2) 取证：对象当前状态、操作者/来源、是否与其它事件构成攻击链；\n" +
	"3) 结论格式：【判定】正常运维 / 需人工确认 / 高度可疑；【依据】不超过 5 条；【建议】下一步（给出可复制命令）。"

// ManualRunnerName 是手动补分析在运行记录里的策略名。
const ManualRunnerName = "manual"

// RunManualReport 手动触发一次事件的只读分析并归档报告。
//
// 返回 Returns:
//   - run (*Run): 本次运行的运行记录（含 summary/report_rel）。
//   - err (error): 事件不存在或 Runner 未接入时返回非 nil。
func (s *Service) RunManualReport(incidentID string) (*Run, error) {
	var inc Incident
	if err := s.db.First(&inc, "id = ?", incidentID).Error; err != nil {
		return nil, err
	}
	if s.Engine == nil || s.Engine.Runner == nil {
		return nil, errors.New("自主处置 Runner 未接入")
	}
	var signals []Signal
	s.db.Where("incident_id = ?", inc.ID).Order("observed_at").Limit(50).Find(&signals)

	req := RunRequest{
		Incident:       inc,
		Policy:         TriggerPolicy{Name: ManualRunnerName, Mode: ModeShadow},
		Mode:           ModeShadow,
		Prompt:         strings.ReplaceAll(manualReportPrompt, "{title}", inc.Title),
		Signals:        signals,
		MaxSteps:       manualReportMaxSteps,
		MaxSeconds:     manualReportMaxSeconds,
		DeniedTools:    append([]string(nil), changeDeniedTools...),
		NoAutoRollback: true,
	}
	if s.Engine.RelatedChanges != nil {
		req.RelatedChanges = s.Engine.RelatedChanges(inc)
	}

	runRow := &Run{
		IncidentID: inc.ID, PolicyName: ManualRunnerName, Mode: ModeShadow,
		Status: "running", StartedAt: time.Now(), Attempt: 1,
	}
	if err := s.db.Create(runRow).Error; err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(manualReportMaxSeconds+30)*time.Second)
	defer cancel()

	res, runErr := s.Engine.Runner.RunIncident(ctx, req)
	fin := time.Now()
	upd := map[string]any{
		"status":      "success",
		"session_id":  res.SessionID,
		"steps":       res.Steps,
		"tools":       res.Tools,
		"writes":      res.Writes,
		"tokens":      res.Tokens,
		"summary":     res.Summary,
		"finished_at": fin,
	}
	if res.ReportRel != "" {
		upd["report_rel"] = res.ReportRel
	}
	status := "success"
	if runErr != nil {
		upd["status"] = "failed"
		upd["error"] = runErr.Error()
		status = "failed"
	} else if len(res.Summary) < 20 {
		upd["status"] = "failed"
		upd["error"] = "empty-report"
		status = "failed"
	}
	if res.NoModel {
		upd["status"] = "failed"
		upd["error"] = "no-model"
		status = "failed"
	}
	s.db.Model(&Run{}).Where("id = ?", runRow.ID).Updates(upd)
	runRow.Status = status

	incUpd := map[string]any{"session_id": res.SessionID, "updated_at": time.Now()}
	if res.Summary != "" {
		incUpd["summary"] = res.Summary
	}
	if res.ReportRel != "" {
		incUpd["report_rel"] = res.ReportRel
	}
	s.db.Model(&Incident{}).Where("id = ?", inc.ID).Updates(incUpd)

	if status == "failed" {
		if res.NoModel {
			return runRow, errors.New("尚未配置 AI 服务商与模型，无法生成报告")
		}
		if runErr != nil {
			return runRow, runErr
		}
		return runRow, errors.New("分析未产出有效结论，请稍后重试或检查模型配置")
	}
	return runRow, nil
}
