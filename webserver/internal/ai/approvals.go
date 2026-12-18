package ai

import (
	"time"
)

// 审批记录状态。
const (
	// ApprovalPending 待决定。
	ApprovalPending = "pending"
	// ApprovalApproved 已批准。
	ApprovalApproved = "approved"
	// ApprovalRejected 已拒绝。
	ApprovalRejected = "rejected"
	// ApprovalExpired 超时过期（默认 10 分钟无人处理）。
	ApprovalExpired = "expired"
)

// ApprovalTTL 是待审批记录的过期时长（同 OpsMini：10 分钟无人处理即过期）。
const ApprovalTTL = 10 * time.Minute

// Approval 对应 sa_ai_approvals 表：一次待人工确认的 AI 工具调用。
//
// 审批全程留痕是分级授权的组成部分：批准与拒绝都落库（含操作人），
// 平台重启后仍能回查「当时 AI 想做什么、谁批的」。进行中的运行重启后会中断，
// 未决定的记录由 Sweep 标记过期。
type Approval struct {
	// ID 主键：运行 ID + 序号（一次运行可有多条待审批）。
	ID string `gorm:"column:id;primaryKey;size:128" json:"id"`
	// RunID 所属运行。
	RunID string `gorm:"column:run_id;size:64;not null;default:'';index" json:"runId"`
	// Tool 工具名。
	Tool string `gorm:"column:tool;size:128;not null" json:"tool"`
	// Command 执行类工具的具体命令（读类为空）。
	Command string `gorm:"column:command;size:1024;not null;default:''" json:"command"`
	// Summary 动作摘要（审批卡片正文）。
	Summary string `gorm:"column:summary;size:1024;not null;default:''" json:"summary"`
	// Target 目标会话（ssh:42 / vnc:7）。
	Target string `gorm:"column:target;size:128;not null;default:''" json:"target"`
	// Level 风险等级（low / medium / high / critical）。
	Level string `gorm:"column:level;size:16;not null;default:''" json:"level"`
	// ReasonsJSON 风险原因列表（JSON 数组文本）。
	ReasonsJSON string `gorm:"column:reasons_json;type:text" json:"reasonsJson"`
	// Status 状态：pending / approved / rejected / expired。
	Status string `gorm:"column:status;size:16;not null;default:'pending';index" json:"status"`
	// Operator 决定人（批准/拒绝时记录）。
	Operator string `gorm:"column:operator;size:64;not null;default:''" json:"operator"`
	// ExpiresAt 过期时间。
	ExpiresAt time.Time `gorm:"column:expires_at" json:"expiresAt"`
	// DecidedAt 决定时间。
	DecidedAt *time.Time `gorm:"column:decided_at" json:"decidedAt"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
}

// TableName 返回 sa_ai_approvals 表名。
func (Approval) TableName() string { return "sa_ai_approvals" }

// 审批记录各文本列的宽度上限（与 Approval 的 gorm size 标签保持一致）。
// PostgreSQL 的 varchar(n) 按字符计数，超长会整条 INSERT 失败（SQLSTATE 22001）。
const (
	approvalIDMax       = 128
	approvalRunIDMax    = 64
	approvalToolMax     = 128
	approvalCommandMax  = 1024
	approvalSummaryMax  = 1024
	approvalTargetMax   = 128
	approvalLevelMax    = 16
	approvalOperatorMax = 64
)

// clipApprovalField 按字符数截断文本到列宽以内；超长时保留前缀并以 "…" 结尾。
func clipApprovalField(value string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	if max == 1 {
		return string(runes[:1])
	}
	return string(runes[:max-1]) + "…"
}

// normalizeApproval 在落库前按列宽截断字段，避免超长命令/摘要导致审批记录
// 写库失败（SQLSTATE 22001）。
func normalizeApproval(a *Approval) {
	if a == nil {
		return
	}
	a.ID = clipApprovalField(a.ID, approvalIDMax)
	a.RunID = clipApprovalField(a.RunID, approvalRunIDMax)
	a.Tool = clipApprovalField(a.Tool, approvalToolMax)
	a.Command = clipApprovalField(a.Command, approvalCommandMax)
	a.Summary = clipApprovalField(a.Summary, approvalSummaryMax)
	a.Target = clipApprovalField(a.Target, approvalTargetMax)
	a.Level = clipApprovalField(a.Level, approvalLevelMax)
	a.Operator = clipApprovalField(a.Operator, approvalOperatorMax)
}

// RecordApproval 落一条待审批记录（状态 pending，10 分钟过期）。
//
// 参数 Parameters:
//   - a (*Approval): 审批记录；ID、RunID、Tool 必填，Status/ExpiresAt/CreatedAt 自动补齐。
//
// 返回 Returns:
//   - err (error): 写库失败时返回非 nil。
func (s *Service) RecordApproval(a *Approval) error {
	now := time.Now()
	normalizeApproval(a)
	a.Status = ApprovalPending
	a.ExpiresAt = now.Add(ApprovalTTL)
	a.CreatedAt = now
	return s.db.Save(a).Error
}

// ResolveApproval 回填一次审批决定并留痕。
//
// 参数 Parameters:
//   - id (string): 审批记录 ID。
//   - approved (bool): 是否批准。
//   - operator (string): 决定人（操作日志的用户名）。
//
// 返回 Returns:
//   - err (error): 记录不存在或写库失败时返回非 nil。
func (s *Service) ResolveApproval(id string, approved bool, operator string) error {
	now := time.Now()
	status := ApprovalRejected
	if approved {
		status = ApprovalApproved
	}
	result := s.db.Model(&Approval{}).Where("id = ? AND status = ?", id, ApprovalPending).
		Updates(map[string]any{
			"status":     status,
			"operator":   clipApprovalField(operator, approvalOperatorMax),
			"decided_at": now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		// 已决定或已过期：不覆盖既有结论（审计不可变）。
		var count int64
		if err := s.db.Model(&Approval{}).Where("id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return ErrApprovalNotFound
		}
		return ErrApprovalAlreadyDecided
	}
	return nil
}

// ListApprovals 返回最近的审批记录（审计页展示，倒序）。
//
// 参数 Parameters:
//   - limit (int): 返回条数上限；<=0 或 >200 时按 50 处理。
func (s *Service) ListApprovals(limit int) ([]Approval, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows := []Approval{}
	err := s.db.Order("id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// SweepApprovals 把超时未决定的审批标记为过期（后台定期调用）。
//
// 返回 Returns:
//   - affected (int64): 本次过期的条数。
//   - err (error): 写库失败时返回非 nil。
func (s *Service) SweepApprovals() (int64, error) {
	result := s.db.Model(&Approval{}).
		Where("status = ? AND expires_at < ?", ApprovalPending, time.Now()).
		Update("status", ApprovalExpired)
	return result.RowsAffected, result.Error
}

// 审批操作哨兵错误（errors.Is 判定；导出供控制器把拒绝原因透传给前端）。
var (
	// ErrApprovalNotFound 审批记录不存在。
	ErrApprovalNotFound = &settingError{msg: "审批记录不存在"}
	// ErrApprovalAlreadyDecided 审批记录已被决定或已过期。
	ErrApprovalAlreadyDecided = &settingError{msg: "该审批已决定或已过期"}
)
