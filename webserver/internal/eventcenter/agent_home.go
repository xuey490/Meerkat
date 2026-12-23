// 自主运行概览（对齐 OpsMini GET /sentinel/agent-home）。
//
// 一次调用回答四个问题：今天发生了什么、有什么在等我决定、当前授了多少自主权、
// 预算与影子复核还有多少余量。前端「运行概览」与运维值班首屏都直接用它。
package eventcenter

import (
	"strings"
	"time"
)

// AgentHomeAwaiting 是概览页里一条待人工确认的动作。
type AgentHomeAwaiting struct {
	IncidentID string    `json:"incidentId"`
	Title      string    `json:"title"`
	Severity   string    `json:"severity"`
	Mode       string    `json:"mode"`
	Tool       string    `json:"tool"`
	Preview    string    `json:"preview"`
	Risk       string    `json:"risk"`
	ExpiresAt  time.Time `json:"expiresAt"`
	CreatedAt  time.Time `json:"createdAt"`
}

// AgentHomeToday 是今日计数。
type AgentHomeToday struct {
	Incidents   int64 `json:"incidents"`
	AutoHandled int64 `json:"autoHandled"`
	Awaiting    int64 `json:"awaiting"`
	Signals     int64 `json:"signals"`
}

// AgentHomeBudget 是预算用量。
type AgentHomeBudget struct {
	TokensUsed  int64 `json:"tokensUsed"`
	TokensLimit int   `json:"tokensLimit"`
	RunsToday   int64 `json:"runsToday"`
	RunsLimit   int   `json:"runsLimit"`
}

// AgentHomeShadow 是近 7 天影子复核的有用率。
type AgentHomeShadow struct {
	HelpfulRate float64 `json:"helpfulRate"`
	Helpful     int64   `json:"helpful"`
	Unnecessary int64   `json:"unnecessary"`
	Unknown     int64   `json:"unknown"`
}

// AgentHome 是自主运行概览。
type AgentHome struct {
	Today    AgentHomeToday      `json:"today"`
	Awaiting []AgentHomeAwaiting `json:"awaiting"`
	Modes    map[string]int      `json:"modes"`
	Disabled []map[string]string `json:"disabled"`
	Budget   AgentHomeBudget     `json:"budget"`
	Shadow   AgentHomeShadow     `json:"shadow"`
}

// AgentHome 汇总自主运行概览（可按主机过滤）。
//
// 参数 Parameters:
//   - agentID (string): 主机过滤；空表示全部主机。
//
// 返回 Returns:
//   - home (*AgentHome): 概览数据。
//   - err (error): 查询失败时返回非 nil。
func (s *Service) AgentHome(agentID string) (*AgentHome, error) {
	now := time.Now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	home := &AgentHome{
		Awaiting: []AgentHomeAwaiting{},
		Modes:    map[string]int{},
		Disabled: []map[string]string{},
	}

	qInc := s.db.Model(&Incident{})
	if agentID != "" {
		qInc = qInc.Where("agent_id = ?", agentID)
	}
	qInc.Where("created_at >= ?", dayStart).Count(&home.Today.Incidents)

	qAuto := s.db.Model(&Incident{}).Where("created_at >= ? AND mode = ? AND status = ?", dayStart, ModeAuto, IncidentResolved)
	if agentID != "" {
		qAuto = qAuto.Where("agent_id = ?", agentID)
	}
	qAuto.Count(&home.Today.AutoHandled)

	qSig := s.db.Model(&Signal{}).Where("observed_at >= ?", dayStart)
	if agentID != "" {
		qSig = qSig.Where("agent_id = ?", agentID)
	}
	qSig.Count(&home.Today.Signals)

	qAwait := s.db.Where("status = ?", IncidentAwaitingApproval)
	if agentID != "" {
		qAwait = qAwait.Where("agent_id = ?", agentID)
	}
	var pendInc []Incident
	qAwait.Order("created_at desc").Limit(20).Find(&pendInc)
	for _, inc := range pendInc {
		item := AgentHomeAwaiting{
			IncidentID: inc.ID, Title: inc.Title, Severity: inc.Severity,
			Mode: inc.Mode, CreatedAt: inc.CreatedAt,
		}
		if inc.ApprovalID != "" && s.webDB != nil {
			var ap PendingApproval
			if err := s.webDB.Table("sa_ai_approvals").
				Select("id, tool, command, summary, target, level, reasons_json, status, expires_at, create_time as created_at").
				Where("id = ?", inc.ApprovalID).Limit(1).Scan(&ap).Error; err == nil && ap.ID != "" {
				item.Tool = ap.Tool
				item.Preview = ap.Summary
				if item.Preview == "" {
					item.Preview = ap.Command
				}
				item.Risk = ap.Level
				item.ExpiresAt = ap.ExpiresAt
			}
		}
		home.Awaiting = append(home.Awaiting, item)
	}
	home.Today.Awaiting = int64(len(home.Awaiting))

	var policies []TriggerPolicy
	s.db.Find(&policies)
	for _, p := range policies {
		if !p.Enabled {
			if strings.TrimSpace(p.DisabledReason) != "" {
				home.Disabled = append(home.Disabled, map[string]string{"name": p.Name, "reason": p.DisabledReason})
			}
			continue
		}
		home.Modes[p.Mode]++
	}

	home.Budget.TokensUsed = s.TokenUsageToday()
	home.Budget.TokensLimit = s.TokenDailyLimit()
	s.db.Model(&Run{}).Where("started_at >= ?", dayStart).Count(&home.Budget.RunsToday)
	if s.Engine != nil {
		home.Budget.RunsLimit = s.Engine.DailyLimit
	}

	stats := s.ShadowStats7d()
	home.Shadow.Helpful = stats[ShadowWouldHelp]
	home.Shadow.Unnecessary = stats[ShadowUnnecessary]
	home.Shadow.Unknown = stats[ShadowUnknown]
	home.Shadow.HelpfulRate = -1
	if total := home.Shadow.Helpful + home.Shadow.Unnecessary; total > 0 {
		home.Shadow.HelpfulRate = float64(home.Shadow.Helpful) / float64(total)
	}
	return home, nil
}
