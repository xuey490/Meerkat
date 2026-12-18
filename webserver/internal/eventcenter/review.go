package eventcenter

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/change"
)

// 变更类信号的规则复核。
//
// 单一口径：权重、阈值、理由文案全部复用 change.ScoreChange（与变更列表
// 展示的判定完全一致）。事件中心只在「变更模块未装配（changeSink == nil）」
// 时作为兜底调用这里，正常链路由 ChangeSink 落库复核后把结论回传。

// ChangeVerdict 兼容常量（与 change 包判定字符串一致）。
const (
	ChangeVerdictNormal     = change.VerdictNormal
	ChangeVerdictUnclear    = change.VerdictUnclear
	ChangeVerdictSuspicious = change.VerdictSuspicious
)

// mergeReviewEvidence 把复核结论合并进证据 JSON（供事件详情与历史调用方读取）。
func mergeReviewEvidence(evidenceJSON string, result ChangeReviewResult) string {
	evidence := map[string]any{}
	if strings.TrimSpace(evidenceJSON) != "" {
		_ = json.Unmarshal([]byte(evidenceJSON), &evidence)
	}
	evidence["review"] = map[string]any{
		"verdict": result.Verdict,
		"score":   result.Score,
		"reasons": result.Reasons,
	}
	merged, err := json.Marshal(evidence)
	if err != nil {
		return evidenceJSON
	}
	return string(merged)
}

// actorFromEvidence 从证据 JSON 解析操作者归因。
type reviewActor struct {
	Kind       string `json:"kind"`
	User       string `json:"user"`
	IP         string `json:"ip"`
	How        string `json:"how"`
	Confidence string `json:"confidence"`
}

func actorFromEvidence(evidenceJSON string) reviewActor {
	var actor reviewActor
	if strings.TrimSpace(evidenceJSON) == "" {
		return actor
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(evidenceJSON), &m); err != nil {
		return actor
	}
	raw, ok := m["actor"].(map[string]any)
	if !ok {
		return actor
	}
	if v, ok := raw["kind"].(string); ok {
		actor.Kind = v
	}
	if v, ok := raw["user"].(string); ok {
		actor.User = v
	}
	if v, ok := raw["ip"].(string); ok {
		actor.IP = v
	}
	if v, ok := raw["how"].(string); ok {
		actor.How = v
	}
	if v, ok := raw["confidence"].(string); ok {
		actor.Confidence = v
	}
	return actor
}

// evidenceString 从证据 JSON 取字符串字段。
func evidenceString(evidenceJSON, key string) string {
	if strings.TrimSpace(evidenceJSON) == "" {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(evidenceJSON), &m); err != nil {
		return ""
	}
	value, _ := m[key].(string)
	return value
}

// changeKindFromRow 推导变更类型（evidence.changeKind > fingerprint 前缀 > 默认 config）。
func changeKindFromRow(row PerceptionQueueRow) string {
	if kind := evidenceString(row.EvidenceJSON, "changeKind"); kind != "" && change.KindLabels[kind] != "" {
		return kind
	}
	if strings.HasPrefix(row.Fingerprint, "change.") {
		rest := strings.TrimPrefix(row.Fingerprint, "change.")
		if idx := strings.IndexByte(rest, ':'); idx > 0 && change.KindLabels[rest[:idx]] != "" {
			return rest[:idx]
		}
	}
	if row.Kind == "change" {
		return change.KindConfig
	}
	return change.KindConfig
}

// applyChangeReview 是变更模块未装配时的兜底复核：使用 change.ScoreChange 同一套规则。
func (s *Service) applyChangeReview(row PerceptionQueueRow) (string, string) {
	if row.Family != FamilyChange {
		return row.Severity, row.EvidenceJSON
	}
	kind := changeKindFromRow(row)
	source := evidenceString(row.EvidenceJSON, "source")
	actor := actorFromEvidence(row.EvidenceJSON)
	ev := change.Event{
		AgentID: row.AgentID,
		Kind:    kind,
		Source:  source,
		Object:  change.Object{Key: row.Subject},
		Actor: change.Actor{
			Kind: actor.Kind, User: actor.User, IP: actor.IP, How: actor.How,
			Confidence: actor.Confidence,
		},
		At: row.ObservedAt,
	}
	var recent int64
	s.db.Model(&Signal{}).
		Where("agent_id = ? AND subject = ? AND observed_at > ?", row.AgentID, row.Subject, row.ObservedAt.Add(-time.Hour)).
		Count(&recent)
	var nearby int64
	s.db.Model(&Incident{}).
		Where("agent_id = ? AND family <> ? AND severity IN ? AND last_seen > ?",
			row.AgentID, FamilyChange, []string{SeverityHigh, SeverityCritical}, row.ObservedAt.Add(-30*time.Minute)).
		Count(&nearby)
	review, reasons := change.ScoreChange(ev, change.ReviewContext{
		RecentSame: int(recent), NearbyIncidents: int(nearby),
	}, row.ObservedAt)
	severity := row.Severity
	if review.Verdict == ChangeVerdictSuspicious {
		severity = SeverityHigh
	}
	evidence := mergeReviewEvidence(row.EvidenceJSON, ChangeReviewResult{
		Verdict: review.Verdict, Score: review.Score, Reasons: reasons,
	})
	return severity, evidence
}
