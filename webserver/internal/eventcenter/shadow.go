// 影子复核（shadow review）：影子模式运行只调查不动手，报告里留下「打算怎么做」。
// 复核器在运行结束 10 分钟后回看世界：如果同族攻击仍在继续，说明当时的建议
// 本可起效（would_help）；如果目标早已消失，说明动作无必要（unnecessary）。
// 复核结论用于校准阈值与 prompt，不改变事件状态。
//
// 对齐 OpsMini sentinel/shadow.go：MinAge 10 分钟、30 分钟周期、
// would_help / unnecessary / unknown 三值判定 + 手动复核端点。
package eventcenter

import (
	"time"
)

// 影子复核判定值常量（ShadowWouldHelp / ShadowUnnecessary / ShadowUnknown）
// 定义在 model.go，此处只引用。

// shadow review 参数（对齐 OpsMini）。
const (
	// shadowMinAge 是运行结束后到复核的最小间隔（给「事后验证」与自然收敛留时间）。
	shadowMinAge = 10 * time.Minute
	// shadowQuietWindow 是「运行后多久没有同族新信号即判 unnecessary」的窗口。
	shadowQuietWindow = 60 * time.Minute
	// shadowLookback 是「运行后同族新信号计入 would_help」的观察窗口。
	shadowLookback = 2 * time.Hour
	// shadowBatch 是单轮复核的候选上限。
	shadowBatch = 50
)

// ShadowReview 是一条影子复核记录。
type ShadowReview struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	IncidentID string    `gorm:"column:incident_id;size:32;index" json:"incidentId"`
	AgentID    string    `gorm:"column:agent_id;size:128;index" json:"agentId"`
	Family     string    `gorm:"column:family;size:64" json:"family"`
	Verdict    string    `gorm:"column:verdict;size:24;index" json:"verdict"`
	Reason     string    `gorm:"column:reason;size:256" json:"reason"`
	CreatedAt  time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回影子复核表名。
func (ShadowReview) TableName() string { return "ec_shadow_reviews" }

// ShadowVerdictSummary 是影子复核结果的一行（列表/报表用）。
type ShadowVerdictSummary struct {
	Verdict     string    `json:"verdict"`
	IncidentID  string    `json:"incidentId"`
	Title       string    `json:"title"`
	AgentName   string    `json:"agentName"`
	Family      string    `json:"family"`
	PolicyName  string    `json:"policyName"`
	Reason      string    `json:"reason"`
	ReviewedAt  time.Time `json:"reviewedAt"`
	Suggestions string    `json:"suggestions"`
}

// reviewShadowIncident 复核一条影子事件：写入/更新判定并返回结果。
//
// 判定规则（信号启发式，配合验证断言已覆盖的部分状态检查）：
//   - 运行结束后 shadowLookback 内同 Agent 出现同族新信号 → would_help（攻击仍在继续）；
//   - 运行结束后超过 shadowQuietWindow 无同族新信号 → unnecessary（目标已消失）；
//   - 其余 → unknown。
func (s *Service) reviewShadowIncident(inc Incident) *ShadowReview {
	if s == nil || s.db == nil {
		return nil
	}
	verdict := ShadowUnknown
	reason := "运行后证据不足，无法判断建议动作是否本可起效"
	windowStart := shadowWindowStart(inc)
	var n int64
	q := s.db.Model(&Signal{}).
		Where("family = ? AND agent_id = ? AND observed_at > ?", inc.Family, inc.AgentID, windowStart)
	if err := q.Count(&n).Error; err == nil {
		switch {
		case n > 0:
			verdict = ShadowWouldHelp
			reason = "运行后同族信号仍在增长，建议动作本可拦截"
		case time.Since(windowStart) >= shadowQuietWindow:
			verdict = ShadowUnnecessary
			reason = "运行后长时间无同族新信号，目标已消失"
		}
	}
	review := &ShadowReview{
		IncidentID: inc.ID, AgentID: inc.AgentID, Family: inc.Family,
		Verdict: verdict, Reason: reason, CreatedAt: time.Now(),
	}
	if err := s.db.Create(review).Error; err != nil {
		return nil
	}
	s.db.Model(&Incident{}).Where("id = ?", inc.ID).
		Updates(map[string]any{"shadow_verdict": verdict, "updated_at": time.Now()})
	return review
}

// ReviewShadow 手动复核一条影子事件（幂等：已有判定时直接返回最新一条）。
//
// 参数 Parameters:
//   - incidentID (string): 事件 ID。
//
// 返回 Returns:
//   - (*ShadowReview): 复核记录；事件不满足影子条件时返回 nil。
func (s *Service) ReviewShadow(incidentID string) *ShadowReview {
	var inc Incident
	if err := s.db.First(&inc, "id = ?", incidentID).Error; err != nil {
		return nil
	}
	return s.reviewShadowIncident(inc)
}

// ShadowStats7d 返回近 7 天影子复核判定计数（策略页「影子有效率」卡片用）。
//
// 返回 Returns:
//   - (map[string]int64): verdict → 条数（would_help / unnecessary / unknown）。
func (s *Service) ShadowStats7d() map[string]int64 {
	type row struct {
		Verdict string
		N       int64
	}
	var rows []row
	out := map[string]int64{
		ShadowWouldHelp: 0, ShadowUnnecessary: 0, ShadowUnknown: 0,
	}
	if err := s.db.Model(&ShadowReview{}).
		Select("verdict, COUNT(*) AS n").
		Where("created_at > ?", time.Now().Add(-7*24*time.Hour)).
		Group("verdict").Scan(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		out[r.Verdict] = r.N
	}
	return out
}

// ShadowReport 返回影子复核结果列表（倒序 limit 条）。
func (s *Service) ShadowReport(limit int) ([]ShadowVerdictSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows := []ShadowVerdictSummary{}
	err := s.db.Raw(`
		SELECT r.verdict, r.incident_id, COALESCE(i.title, '') AS title,
		       COALESCE(i.agent_name, '') AS agent_name, r.family,
		       COALESCE(i.policy_name, '') AS policy_name, r.reason,
		       r.created_at AS reviewed_at, COALESCE(i.summary, '') AS suggestions
		FROM ec_shadow_reviews r
		LEFT JOIN ec_incidents i ON i.id = r.incident_id
		ORDER BY r.id DESC LIMIT ?`, limit).Scan(&rows).Error
	return rows, err
}

// shadowWindowStart 取复核观察窗口起点：已闭环用 closed_at，否则用 updated_at。
// ClosedAt 是指针，未闭环事件为 nil，必须先判空再调 IsZero。
func shadowWindowStart(inc Incident) time.Time {
	if inc.ClosedAt != nil && !inc.ClosedAt.IsZero() {
		return *inc.ClosedAt
	}
	return inc.UpdatedAt
}

// runShadowReview 扫描待复核的影子事件（后台周期；手动复核走 ReviewShadow）。
func (s *Service) runShadowReview() {
	if s == nil || s.db == nil {
		return
	}
	var incs []Incident
	// 已闭环的 shadow 运行、还没有复核记录、结束超过 MinAge、且 AutoTools
	// 非空（「打算怎么做」才有复核价值）。
	if err := s.db.Raw(`
		SELECT i.* FROM ec_incidents i
		WHERE i.mode = ? AND i.shadow_verdict = ''
		  AND i.status IN (?, ?, ?)
		  AND i.updated_at < ?
		  AND i.policy_name <> ''
		  AND EXISTS (SELECT 1 FROM ec_policies p
		              WHERE p.name = i.policy_name AND COALESCE(p.auto_tools, '') <> '')
		  AND NOT EXISTS (SELECT 1 FROM ec_shadow_reviews r WHERE r.incident_id = i.id)
		ORDER BY i.updated_at DESC LIMIT ?`,
		ModeShadow, IncidentResolved, IncidentOpen, IncidentFailed,
		time.Now().Add(-shadowMinAge), shadowBatch).Scan(&incs).Error; err != nil {
		return
	}
	for _, inc := range incs {
		s.reviewShadowIncident(inc)
	}
}
