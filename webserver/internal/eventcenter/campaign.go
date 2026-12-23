package eventcenter

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Campaign correlation: "these separate incidents look like one intrusion".
//
// The rules are deliberately few and readable. A black box that says "these three
// events are related" is unfalsifiable, and correlation output is exactly where an
// operator needs to be able to argue with the machine.
//
// What this is NOT: causation, or permission. A campaign only groups incidents for
// reading. It does not widen any budget, does not bypass the write limits, and does
// not change which tools are callable. 与 OpsMini 的差异：链按主机隔离，
// 跨主机的相似事件不并链（那是中心侧态势的职责，不是单机事件中心）。

// chainOrder defines the kill-chain sequence used for adjacency and for rendering.
var chainOrder = []string{"initial_access", "execution", "persistence", "c2", "impact"}

// stageOfFamily maps an incident family onto its chain stage.
var stageOfFamily = map[string]string{
	"auth.anomaly":   "initial_access",
	"webshell":       "execution",
	"proc.anomaly":   "execution",
	"file.integrity": "persistence",
	"net.anomaly":    "c2",
}

// chainSeeds are the stages that may open a campaign. A brute-force burst alone is
// routine background noise; it only becomes the start of a story once something
// else follows it.
var chainSeeds = map[string]bool{
	"webshell":     true,
	"proc.anomaly": true,
	"net.anomaly":  true,
}

// DefaultCampaignWindow is the look-back for attaching a new incident.
const DefaultCampaignWindow = 2 * time.Hour

// Campaigner folds incidents into campaigns.
type Campaigner struct {
	DB *gorm.DB
	// Window is how far back a campaign still accepts new stages.
	Window time.Duration
	// ChangeStage 判断一条变更类事件能否作为攻击链阶段并入。
	//
	// 由上层注入（app 层查 change_events + change_reviews → change.ChainStage），
	// 避免 eventcenter 反向依赖 change 包。只有「复核判定 suspicious 且对象是
	// 持久化机制」时返回 stage；其余返回 false，变更保持独立事件。
	ChangeStage func(inc Incident) (string, bool)
	// Notify 攻击链升级为 critical 时的通知钩子（app 层注入通知服务；nil 表示不通知）。
	Notify func(camp Campaign, incidents []Incident)
}

// NewCampaigner builds a correlator.
func NewCampaigner(db *gorm.DB) *Campaigner {
	return &Campaigner{DB: db, Window: DefaultCampaignWindow}
}

// stageLabel renders a stage for humans.
func stageLabel(stage string) string {
	switch stage {
	case "initial_access":
		return "初始访问"
	case "execution":
		return "执行落地"
	case "persistence":
		return "持久化"
	case "c2":
		return "外联控制"
	case "impact":
		return "影响"
	}
	return stage
}

func stageIndex(stage string) int {
	for i, s := range chainOrder {
		if s == stage {
			return i
		}
	}
	return -1
}

// StageOfFamily is the read-only view of stageOfFamily for API callers.
func StageOfFamily(family string) (string, bool) {
	stage, ok := stageOfFamily[family]
	return stage, ok
}

// Attach links one incident into a campaign, creating one if needed.
//
// Idempotent: an incident already in a campaign is left alone, and it is called on
// every signal fold, so the first thing it does is the cheapest possible check.
func (c *Campaigner) Attach(inc Incident) bool {
	if c == nil || c.DB == nil || inc.ID == "" {
		return false
	}
	if inc.CampaignID != "" {
		return true
	}
	// 变更类事件走单独的更严格路径：不参与通用 stageOfFamily 映射，
	// 也不能作为攻击链的起点（「有人改了 nginx.conf」是运维事实，不是入侵）。
	if inc.Family == FamilyChange {
		return c.attachChange(inc)
	}
	stage, ok := stageOfFamily[inc.Family]
	if !ok {
		return false
	}
	// Sub-threshold observations are not evidence of anything.
	if SeverityRank(inc.Severity) < SeverityRank(SeverityMedium) {
		return false
	}
	window := c.Window
	if window <= 0 {
		window = DefaultCampaignWindow
	}
	anchor := inc.FirstSeen
	if anchor.IsZero() {
		anchor = inc.LastSeen
	}
	if anchor.IsZero() {
		anchor = time.Now()
	}

	var open []Campaign
	c.DB.Where("status = ? AND agent_id = ? AND last_seen > ?",
		CampaignOpen, inc.AgentID, anchor.Add(-window)).
		Order("last_seen DESC").Limit(20).Find(&open)

	best, bestScore := -1, 0.0
	var bestReasons []string
	for i, camp := range open {
		score, reasons := campaignAffinity(camp, inc, stage)
		if score > bestScore {
			best, bestScore, bestReasons = i, score, reasons
		}
	}

	// 0.45 is intentionally above "same time window" alone: proximity in time is
	// the weakest thing two events can share.
	const attachThreshold = 0.45

	// Tolerance, not >=: float sums with exact equality are a bug waiting for the
	// first person who tunes a weight.
	if best >= 0 && bestScore >= attachThreshold-1e-9 {
		camp := open[best]
		c.link(&camp, inc, stage, bestScore, bestReasons)
		return true
	}

	// No campaign fits. Only a strong seed opens a new one; otherwise the incident
	// stays standalone, which is the honest answer for most of them.
	if !chainSeeds[inc.Family] {
		return false
	}
	c.create(inc, stage, time.Now())
	return true
}

// Backfill correlates recent incidents that are not yet part of a chain (e.g.
// recorded while the correlator was down). It walks oldest first so the opening
// stage creates the chain and later stages join it.
func (c *Campaigner) Backfill(window time.Duration) int {
	if c == nil || c.DB == nil {
		return 0
	}
	if window <= 0 {
		window = 24 * time.Hour
	}
	var list []Incident
	c.DB.Where("(campaign_id = '' OR campaign_id IS NULL) AND last_seen > ?", time.Now().Add(-window)).
		Order("first_seen asc").Limit(300).Find(&list)
	n := 0
	for _, inc := range list {
		if c.Attach(inc) {
			n++
		}
	}
	return n
}

// campaignAffinity measures how well an incident fits an open campaign.
// Everything is measured against the incident's own timestamp, not "now": during
// a backfill, "now" is hours later than the events.
func campaignAffinity(camp Campaign, inc Incident, stage string) (float64, []string) {
	var reasons []string
	score := 0.0

	anchor := inc.FirstSeen
	if anchor.IsZero() {
		anchor = inc.LastSeen
	}
	gap := anchor.Sub(camp.LastSeen)
	// Out-of-order arrival: the chain already contains something newer than this
	// incident. Attaching would rewrite history, so refuse.
	if gap < -5*time.Minute {
		return 0, nil
	}

	stages := decodeStrings(camp.Stages)
	subjects := decodeStrings(camp.Subjects)
	stageKnown := contains(stages, stage)

	// Shared indicator: same subject string, or an address/path token that appears
	// on both sides. This is the strongest evidence available.
	shared := ""
	incTokens := tokensOf(inc.Subject)
	campTokens := tokensOf(strings.Join(subjects, " "))
	for _, sub := range subjects {
		if sub != "" && sub == inc.Subject {
			shared = sub
			break
		}
	}
	if shared == "" {
		for tok := range incTokens {
			if campTokens[tok] {
				shared = tok
				break
			}
		}
	}
	if shared != "" {
		score += 0.5
		reasons = append(reasons, "共享指标："+shared)
	} else if inc.Subject != "" {
		for _, sub := range subjects {
			if a, b := pathRoot(sub), pathRoot(inc.Subject); a != "" && a == b {
				shared = a
				score += 0.35
				reasons = append(reasons, "同一路径根："+a)
				break
			}
		}
	}

	// Stage regression: a later incident sitting at an earlier kill-chain stage is
	// usually an unrelated scan. Only strong evidence justifies folding it back.
	maxIdx := -1
	for _, st := range stages {
		if i := stageIndex(st); i > maxIdx {
			maxIdx = i
		}
	}
	idx := stageIndex(stage)
	if !stageKnown && idx < maxIdx && shared == "" {
		return 0, nil
	}

	newStage := !stageKnown
	if newStage {
		score += 0.25
		reasons = append(reasons, "新增环节："+stageLabel(stage))
		// Nearby stages read like one intrusion; two apart still counts, because
		// real intrusions skip steps.
		near := false
		for _, st := range stages {
			if d := idx - stageIndex(st); d >= -2 && d <= 2 && d != 0 {
				near = true
				break
			}
		}
		if near {
			score += 0.15
			reasons = append(reasons, "与已有环节接近")
		}
	} else if chainSeeds[inc.Family] && gap <= 15*time.Minute {
		// Two execution-stage events four minutes apart on one host are one
		// intrusion, not two.
		score += 0.35
		reasons = append(reasons, "同一环节的并发事件")
	}

	// Recency: the tighter the gap, the more likely it is one story.
	switch {
	case gap <= 15*time.Minute:
		score += 0.1
		reasons = append(reasons, fmt.Sprintf("%d 分钟内的后续事件", int(gap.Minutes())))
	case gap <= time.Hour:
		score += 0.05
	}

	if score > 1 {
		score = 1
	}
	return score, reasons
}

// link appends the incident to an existing campaign.
func (c *Campaigner) link(camp *Campaign, inc Incident, stage string, score float64, reasons []string) {
	stages := decodeStrings(camp.Stages)
	if !contains(stages, stage) {
		stages = append(stages, stage)
		stages = orderStages(stages)
	}
	subjects := decodeStrings(camp.Subjects)
	if inc.Subject != "" && !contains(subjects, inc.Subject) {
		subjects = append(subjects, inc.Subject)
		if len(subjects) > 12 {
			subjects = subjects[:12]
		}
	}

	prevSev := camp.Severity
	sev := camp.Severity
	if SeverityRank(inc.Severity) > SeverityRank(sev) {
		sev = inc.Severity
	}
	if escalated(stages) {
		sev = SeverityCritical
	}

	// Rolling confidence: keep the best evidence seen rather than an average.
	if score > camp.Score {
		camp.Score = score
	}
	camp.Stages = encodeStrings(stages)
	camp.Subjects = encodeStrings(subjects)
	camp.StageCount = len(stages)
	camp.Severity = sev
	camp.LastSeen = latest(camp.LastSeen, inc.LastSeen)
	camp.Title = campaignTitle(stages, camp.IncidentCount+1)
	camp.UpdatedAt = time.Now()

	var count int64
	c.DB.Model(&Incident{}).Where("campaign_id = ?", camp.ID).Count(&count)
	camp.IncidentCount = int(count) + 1
	camp.Narrative = campaignNarrative(*camp)

	if err := c.DB.Model(&Campaign{}).Where("id = ?", camp.ID).Updates(map[string]any{
		"title":          camp.Title,
		"severity":       camp.Severity,
		"score":          camp.Score,
		"stages":         camp.Stages,
		"subjects":       camp.Subjects,
		"stage_count":    camp.StageCount,
		"incident_count": camp.IncidentCount,
		"narrative":      camp.Narrative,
		"last_seen":      camp.LastSeen,
		"updated_at":     camp.UpdatedAt,
	}).Error; err != nil {
		slog.Warn("eventcenter: link campaign failed", "campaign", camp.ID, "error", err)
		return
	}
	c.DB.Model(&Incident{}).Where("id = ?", inc.ID).Update("campaign_id", camp.ID)
	if prevSev != SeverityCritical && camp.Severity == SeverityCritical && c.Notify != nil {
		var list []Incident
		c.DB.Where("campaign_id = ?", camp.ID).Order("first_seen").Find(&list)
		c.Notify(*camp, list)
	}
}

// create opens a new campaign from a seed incident.
func (c *Campaigner) create(inc Incident, stage string, now time.Time) {
	stages := []string{stage}
	camp := Campaign{
		ID:            newCampaignID(inc.ID),
		AgentID:       inc.AgentID,
		Title:         campaignTitle(stages, 1),
		Severity:      inc.Severity,
		Status:        CampaignOpen,
		Score:         0.3,
		StageCount:    1,
		IncidentCount: 1,
		Stages:        encodeStrings(stages),
		Subjects:      encodeStrings([]string{inc.Subject}),
		FirstSeen:     inc.FirstSeen,
		LastSeen:      inc.LastSeen,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	camp.Narrative = campaignNarrative(camp)
	if err := c.DB.Create(&camp).Error; err != nil {
		slog.Warn("eventcenter: create campaign failed", "error", err)
		return
	}
	c.DB.Model(&Incident{}).Where("id = ?", inc.ID).Update("campaign_id", camp.ID)
}

// Sweep closes campaigns that have been quiet long enough that no further stage
// is plausibly coming.
func (c *Campaigner) Sweep(quiet time.Duration) int {
	if c == nil || c.DB == nil {
		return 0
	}
	if quiet <= 0 {
		quiet = 12 * time.Hour
	}
	res := c.DB.Model(&Campaign{}).
		Where("status = ? AND last_seen < ?", CampaignOpen, time.Now().Add(-quiet)).
		Update("status", CampaignClosed)
	return int(res.RowsAffected)
}

// escalated reports whether the covered stages justify raising the chain to
// critical.
func escalated(stages []string) bool {
	if len(stages) >= 3 {
		return true
	}
	return contains(stages, "execution") && contains(stages, "c2")
}

func campaignTitle(stages []string, count int) string {
	labels := make([]string, 0, len(stages))
	for _, s := range orderStages(stages) {
		labels = append(labels, stageLabel(s))
	}
	title := "疑似攻击链：" + strings.Join(labels, " → ")
	if count > 1 {
		title += fmt.Sprintf("（%d 个事件）", count)
	}
	if len(title) > 180 {
		title = title[:180]
	}
	return title
}

// campaignNarrative is the human-readable summary. It states what was seen and
// explicitly says the link is correlational.
func campaignNarrative(camp Campaign) string {
	stages := orderStages(decodeStrings(camp.Stages))
	var b strings.Builder
	b.WriteString("以下事件按时间与指标关联，构成一条疑似攻击链（关联推断，非因果定论）：\n")
	for _, s := range stages {
		b.WriteString("  · " + stageLabel(s) + "\n")
	}
	if subs := decodeStrings(camp.Subjects); len(subs) > 0 {
		limit := subs
		if len(limit) > 6 {
			limit = limit[:6]
		}
		b.WriteString("关联指标：" + strings.Join(limit, "、") + "\n")
	}
	b.WriteString(fmt.Sprintf("覆盖 %d 个环节、%d 个事件，置信度 %.2f。",
		camp.StageCount, camp.IncidentCount, camp.Score))
	return b.String()
}

func orderStages(in []string) []string {
	out := append([]string{}, in...)
	sort.SliceStable(out, func(i, j int) bool {
		return stageIndex(out[i]) < stageIndex(out[j])
	})
	return out
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// pathRoot returns the first two path segments.
func pathRoot(p string) string {
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") {
		return ""
	}
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) < 2 {
		if len(parts) == 1 {
			return "/" + parts[0]
		}
		return ""
	}
	return "/" + parts[0] + "/" + parts[1]
}

// tokensOf extracts comparable indicator tokens (addresses, paths) from free
// text so two incidents can be matched without exact subject equality.
func tokensOf(s string) map[string]bool {
	out := map[string]bool{}
	add := func(tok string) {
		tok = strings.Trim(strings.TrimSpace(tok), "/")
		if len(tok) < 4 || isDigits(tok) {
			// Pure numbers are ports and counters; matching on them would tie any
			// two incidents that happen to mention 8080.
			return
		}
		out[tok] = true
	}
	for _, f := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == ',' || r == ';' || r == '|' || r == '(' || r == ')' ||
			r == '[' || r == ']' || r == '"' || r == '\'' || r == '\n' || r == '\t' ||
			r == '：' || r == '，' || r == '、' || r == '→'
	}) {
		add(f)
		// host:port — the host is the identifying half.
		if i := strings.LastIndex(f, ":"); i > 0 {
			add(f[:i])
		}
	}
	return out
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func encodeStrings(v []string) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeStrings(raw string) []string {
	var out []string
	if strings.TrimSpace(raw) == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func newCampaignID(seed string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	suffix := hex.EncodeToString(b)
	if len(seed) >= 18 {
		return "cp" + seed[:18] + suffix
	}
	return "cp" + seed + suffix
}

// attachChange 尝试把一条变更事件并入已有攻击链。
//
// 比通用路径严格三处（与 OpsMini 一致）：
//  1. 阶段由注入的 ChangeStage 决定 —— 只有复核判 suspicious 且对象是持久化机制才进入考虑；
//  2. 目标链必须已经包含 execution 或 c2 阶段 —— 持久化只有在已有立足点之后才有意义；
//  3. 窗口只有 1 小时（通用是 2 小时）—— 「某天有人改了 sudoers」与「昨晚的 webshell」
//     不是同一个故事。
//
// 它**永远不会新建攻击链**：链必须由真实观测（webshell / 进程异常 / 外联）开启，
// 一条可疑配置改动单独存在时只产生一个事件，不会拉起惊悚横幅。
//
// 参数 Parameters:
//   - inc (Incident): 变更类事件。
//
// 返回 Returns:
//   - attached (bool): 是否已并入某条攻击链。
func (c *Campaigner) attachChange(inc Incident) bool {
	if c == nil || c.DB == nil || c.ChangeStage == nil || inc.ID == "" {
		return false
	}
	stage, ok := c.ChangeStage(inc)
	if !ok || stage == "" {
		return false
	}
	if SeverityRank(inc.Severity) < SeverityRank(SeverityMedium) {
		return false
	}
	anchor := inc.FirstSeen
	if anchor.IsZero() {
		anchor = inc.LastSeen
	}
	if anchor.IsZero() {
		anchor = time.Now()
	}
	// 变更类事件的关联窗口固定 1 小时（不跟随通用 Window=2h）。
	const changeWindow = time.Hour
	var open []Campaign
	c.DB.Where("status = ? AND agent_id = ? AND last_seen > ? AND last_seen <= ?",
		CampaignOpen, inc.AgentID, anchor.Add(-changeWindow), anchor.Add(5*time.Minute)).
		Order("last_seen DESC").Limit(20).Find(&open)

	best, bestScore := -1, 0.0
	var bestReasons []string
	for i, camp := range open {
		stages := decodeStrings(camp.Stages)
		// 持久化只有在链上已经出现「落地执行」或「外联」之后才并入。
		if !contains(stages, "execution") && !contains(stages, "c2") {
			continue
		}
		score, reasons := changeAffinity(camp, inc)
		if score > bestScore {
			best, bestScore, bestReasons = i, score, reasons
		}
	}
	if best < 0 || bestScore < 0.45-1e-9 {
		return false
	}
	camp := open[best]
	c.link(&camp, inc, stage, bestScore, bestReasons)
	return true
}

// changeAffinity 给「可疑持久化变更」对某条已有攻击链的契合度打分。
//
// 基础权重 0.4 刻意低于并入阈值 0.45：「执行之后出现了一次持久化变更」本身不够，
// 还必须时间接近或共享指标。90 分钟后的变更更可能是运维在收尾，而不是入侵者在扎根。
//
// 参数 Parameters:
//   - camp (Campaign): 已有攻击链。
//   - inc (Incident): 变更类事件。
//
// 返回 Returns:
//   - score (float64): 契合度 0~1。
//   - reasons ([]string): 可解释理由。
func changeAffinity(camp Campaign, inc Incident) (float64, []string) {
	var reasons []string
	anchor := inc.FirstSeen
	if anchor.IsZero() {
		anchor = inc.LastSeen
	}
	gap := anchor.Sub(camp.LastSeen)
	if gap < -5*time.Minute {
		return 0, nil
	}
	score := 0.4
	reasons = append(reasons, "已在链上确认落地/外联环节之后出现该变更")
	switch {
	case gap <= 15*time.Minute:
		score += 0.2
		reasons = append(reasons, fmt.Sprintf("%d 分钟内的后续变更", int(gap.Minutes())))
	case gap <= time.Hour:
		score += 0.1
		reasons = append(reasons, fmt.Sprintf("%d 分钟内的后续变更", int(gap.Minutes())))
	}
	if shared := sharedIndicator(camp, inc.Subject); shared != "" {
		score += 0.2
		reasons = append(reasons, "共享指标："+shared)
	}
	if score > 1 {
		score = 1
	}
	return score, reasons
}

// sharedIndicator 找出攻击链与这条变更共享的指标（同对象 / 同 token / 同路径根）。
//
// 参数 Parameters:
//   - camp (Campaign): 已有攻击链。
//   - subject (string): 变更对象。
//
// 返回 Returns:
//   - shared (string): 共享指标；没有时返回空。
func sharedIndicator(camp Campaign, subject string) string {
	if subject == "" {
		return ""
	}
	subjects := decodeStrings(camp.Subjects)
	for _, sub := range subjects {
		if sub != "" && sub == subject {
			return sub
		}
	}
	incTokens := tokensOf(subject)
	if len(incTokens) == 0 {
		return ""
	}
	campTokens := tokensOf(strings.Join(subjects, " "))
	for token := range incTokens {
		if campTokens[token] {
			return token
		}
	}
	root := pathRoot(subject)
	if root == "" {
		return ""
	}
	for _, sub := range subjects {
		if pathRoot(sub) == root {
			return root
		}
	}
	return ""
}
