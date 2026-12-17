package eventcenter

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

// Aggregation policy (ported from OpsMini).
//
// Two shapes of noise motivated this:
//
//   - one object changing over and over (a service stuck in a restart loop),
//   - one scenario coming from many sources (an SSH brute force from a dozen
//     addresses).
//
// Both must collapse into a single incident that grows a counter instead of a
// wall of rows. The group key decides what "the same thing" means and the
// window decides how long a closed loop keeps folding. Group keys carry the
// agent id so two servers never share an incident.
type aggGroup struct {
	// Key is persisted on the incident and is the only join condition.
	Key string
	// Window is how far back an incident may have been last seen and still
	// accept a new signal. Zero means "fold for as long as it stays active".
	Window time.Duration
	// Collect lists distinct subjects as members. Only useful when the group is
	// broader than one subject.
	Collect bool
	// Label is the aggregated subject name, empty to keep the signal's own.
	Label string
}

const (
	familyAuthAnomaly = "auth.anomaly"
	familyMetric      = "metric"
	familyLogGrowth   = "log_growth"
	// authBruteGroupKey folds every failed-login burst on this host into one
	// incident, whatever address it came from.
	authBruteGroupKey = "auth.anomaly|bruteforce"
	// memberCap bounds the stored member list so one row cannot grow without
	// limit; MemberTotal still reports the real number.
	memberCap = 50
	// authLoginWindow keeps successful-login anomalies per address per half day.
	authLoginWindow = 12 * time.Hour
)

// foldWhileOpen are the families whose signal means "a condition still holds"
// rather than "something just happened": a CPU alert, a log file still growing.
//
// An alert nobody has handled is ONE alert, not one per window — nine separate
// "指标告警 · CPU 使用率" rows is exactly how a real alert becomes noise the
// operator learns to scroll past.
var foldWhileOpen = map[string]bool{
	familyMetric:    true,
	familyLogGrowth: true,
}

// ongoingFamilies is the narrower set that also changes how the incident is
// treated after a run: investigate once, and do not close it when the
// investigation ends (see IsOngoingGroup).
var ongoingFamilies = map[string]bool{
	familyMetric: true,
}

// IsOngoingGroup reports whether an incident covers a condition that is still
// happening (an attack in progress, or a threshold still exceeded) rather than a
// single finished event.
func IsOngoingGroup(groupKey string) bool {
	if groupKey == authBruteGroupKey {
		return true
	}
	family, _, _ := strings.Cut(groupKey, "|")
	return ongoingFamilies[family]
}

// groupOf decides how a signal is clustered. defWindow is the fallback window
// for families that keep the classic "same subject, short window" behaviour.
func groupOf(s Signal, defWindow time.Duration) aggGroup {
	hostKey := s.AgentID
	switch s.Family {
	case FamilyChange:
		// Per object, and for as long as the incident is active.
		return aggGroup{Key: hostKey + "|change|" + s.Subject}
	case familyMetric, familyLogGrowth:
		// Window 0 = fold while the incident stays active.
		return aggGroup{Key: hostKey + "|" + s.Family + "|" + s.Subject}
	case familyAuthAnomaly:
		if s.Fingerprint == "auth.failed_burst" {
			return aggGroup{Key: hostKey + "|" + authBruteGroupKey, Collect: true, Label: "SSH 爆破"}
		}
		// Successful logins stay per-address: "root logged in from somewhere new"
		// must never be diluted into a bucket.
		return aggGroup{Key: hostKey + "|" + s.Family + "|" + s.Subject, Window: authLoginWindow}
	}
	return aggGroup{Key: hostKey + "|" + s.Family + "|" + s.Subject, Window: defWindow}
}

// titleForGroup renders the incident title, which for a collected group has to
// be rebuilt as the member set grows ("涉及 13 个源 IP").
func (g aggGroup) titleForGroup(s Signal, total int) string {
	if g.Label != "" {
		if g.Collect && total > 1 {
			return fmt.Sprintf("%s · 涉及 %d 个源 IP", g.Label, total)
		}
		return g.Label
	}
	return titleFor(s)
}

// memberJSON encodes the first member of a group.
func memberJSON(subject string) string {
	if subject == "" {
		return ""
	}
	b, err := json.Marshal([]string{subject})
	if err != nil {
		return ""
	}
	return string(b)
}

// mergeMember folds subject into the stored member list. It returns the encoded
// list and the new total.
func mergeMember(stored string, total int, subject string) (string, int) {
	if subject == "" {
		return stored, total
	}
	var list []string
	if stored != "" {
		_ = json.Unmarshal([]byte(stored), &list)
	}
	for _, m := range list {
		if m == subject {
			if total < len(list) {
				total = len(list)
			}
			return stored, total
		}
	}
	if len(list) >= memberCap {
		// Keep counting, stop storing: the tail of a 5000-address attack is not
		// worth a row update per address.
		if total < len(list)+1 {
			total = len(list) + 1
		}
		return stored, total
	}
	list = append(list, subject)
	b, err := json.Marshal(list)
	if err != nil {
		return stored, total
	}
	if total < len(list) {
		total = len(list)
	}
	return string(b), total
}

// Aggregator folds signals that describe the same thing into one Incident,
// raising its severity and its counter instead of creating noise.
type Aggregator struct {
	db     *gorm.DB
	window time.Duration
	mu     sync.Mutex
	subs   []func(Incident, Signal)
}

// activeStatuses are the states in which an incident may still absorb signals.
var activeStatuses = []string{
	IncidentOpen, IncidentTriggered, IncidentRunning,
}

// NewAggregator creates an aggregator with the given grouping window.
func NewAggregator(db *gorm.DB, window time.Duration) *Aggregator {
	if window <= 0 {
		window = 10 * time.Minute
	}
	return &Aggregator{db: db, window: window}
}

// OnIncident registers a handler called whenever an incident is created or updated.
func (a *Aggregator) OnIncident(fn func(Incident, Signal)) {
	a.mu.Lock()
	a.subs = append(a.subs, fn)
	a.mu.Unlock()
}

// Add folds one signal into an incident and returns it. The boolean reports
// whether the incident was created by this call.
func (a *Aggregator) Add(s Signal) (Incident, bool) {
	if a.db == nil {
		return Incident{}, false
	}
	g := groupOf(s, a.window)
	// 分组键含主机与对象（变更类还含完整 subject），可能超过 group_key 的
	// 256 字符列宽；压缩时保留前缀并追加哈希，保证同一对象仍折叠到同一事件。
	g.Key = compactKey(g.Key, incidentGroupKeyMax)
	now := time.Now()

	var inc Incident
	q := a.db.Where("group_key = ? AND status IN ?", g.Key, activeStatuses)
	if g.Window > 0 {
		q = q.Where("last_seen > ?", now.Add(-g.Window))
	}
	err := q.Order("last_seen DESC").First(&inc).Error
	if err != nil {
		created := false
		subject := s.Subject
		if g.Label != "" {
			subject = g.Label
		}
		inc = Incident{
			ID:          newIncidentID(s.ID),
			AgentID:     clipRunes(s.AgentID, signalAgentIDMax),
			AgentName:   clipRunes(s.AgentName, incidentAgentNameMax),
			Title:       clipRunes(g.titleForGroup(s, 1), incidentTitleMax),
			Family:      clipRunes(s.Family, signalFamilyMax),
			Subject:     clipRunes(subject, incidentSubjectMax),
			GroupKey:    g.Key,
			Members:     memberJSON(s.Subject),
			MemberTotal: 1,
			Severity:    s.Severity,
			Status:      IncidentOpen,
			Count:       1,
			FirstSeen:   s.ObservedAt,
			LastSeen:    s.ObservedAt,
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
		}
		if err := a.db.Create(&inc).Error; err != nil {
			slog.Warn("eventcenter: create incident failed", "error", err)
			return inc, false
		}
		created = true
		// Link the signal to the incident.
		a.db.Model(&Signal{}).Where("id = ?", s.ID).Update("incident_id", inc.ID)
		a.notify(inc, s)
		return inc, created
	}

	inc.Count++
	inc.LastSeen = s.ObservedAt
	if SeverityRank(s.Severity) > SeverityRank(inc.Severity) {
		inc.Severity = s.Severity
	}
	if g.Collect {
		inc.Members, inc.MemberTotal = mergeMember(inc.Members, inc.MemberTotal, s.Subject)
	} else if inc.MemberTotal == 0 {
		inc.MemberTotal = 1
	}
	inc.Title = clipRunes(g.titleForGroup(s, inc.MemberTotal), incidentTitleMax)
	inc.UpdatedAt = time.Now()
	if err := a.db.Model(&Incident{}).Where("id = ?", inc.ID).
		Updates(map[string]any{
			"count":        inc.Count,
			"last_seen":    inc.LastSeen,
			"severity":     inc.Severity,
			"title":        inc.Title,
			"members":      inc.Members,
			"member_total": inc.MemberTotal,
			"updated_at":   inc.UpdatedAt,
		}).Error; err != nil {
		slog.Warn("eventcenter: update incident failed", "error", err)
	}

	// Link the signal to the incident.
	a.db.Model(&Signal{}).Where("id = ?", s.ID).Update("incident_id", inc.ID)
	a.notify(inc, s)
	return inc, false
}

func (a *Aggregator) notify(inc Incident, s Signal) {
	a.mu.Lock()
	subs := append([]func(Incident, Signal){}, a.subs...)
	a.mu.Unlock()
	for _, fn := range subs {
		fn(inc, s)
	}
}

func newIncidentID(seed string) string {
	if len(seed) >= 32 {
		return seed[:32]
	}
	return seed + strings.Repeat("0", 32-len(seed))
}

// titleFor renders the incident title for a standalone signal.
func titleFor(s Signal) string {
	switch s.Family {
	case familyLogGrowth:
		return "日志异常增长 · " + s.Subject
	case familyAuthAnomaly:
		return "登录行为异常 · " + s.Subject
	case "webshell":
		return "疑似 WebShell · " + s.Subject
	case "file.integrity":
		return "关键文件变更 · " + s.Subject
	case "proc.anomaly":
		return "可疑进程 · " + s.Subject
	case "net.anomaly":
		return "异常外联 · " + s.Subject
	case familyMetric:
		return "指标告警 · " + s.Subject
	case FamilyChange:
		if SeverityRank(s.Severity) >= SeverityRank(SeverityHigh) {
			return "可疑变更 · " + s.Subject
		}
		return "变更 · " + s.Subject
	}
	return s.Family + " · " + s.Subject
}

// FamilyName 把场景标识翻译成中文标签（列表与详情展示用）。
func FamilyName(family string) string {
	switch family {
	case "webshell":
		return "WebShell"
	case familyAuthAnomaly:
		return "登录异常"
	case "proc.anomaly":
		return "可疑进程"
	case "net.anomaly":
		return "异常外联"
	case familyLogGrowth:
		return "日志暴涨"
	case familyMetric:
		return "指标告警"
	case FamilyChange:
		return "变更"
	case FamilySecurity:
		return "主机安全"
	}
	return family
}
