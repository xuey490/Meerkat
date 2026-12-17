// 触发引擎：决定哪些事件唤起处置 Runner、以哪种模式、带多少预算。
// 策略是数据（数据库行），不是代码，管理员可以按场景随时调整自主程度。
// 移植自 OpsMini internal/trigger/engine.go，Runner 先落地为
// 「记录 + 等人工处置」，接口留给将来的 AI Agent 接入。
package eventcenter

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

// RunRequest is what the engine hands to the handling runner.
type RunRequest struct {
	Incident     Incident
	Policy       TriggerPolicy
	Mode         string
	Prompt       string
	AllowedTools []string
	DeniedTools  []string
	MaxWrites    int
	AutoTools    []string
	MaxSteps     int
	MaxSeconds   int
	Signals      []Signal
	// RelatedChanges 与本次事件时间上接近的变更摘要（仅元数据，不含正文）。
	// 由引擎经 RelatedChanges 钩子注入（对齐 OpsMini 把相关变更 Brief 注入证据）。
	RelatedChanges []string
}

// RunResult is the outcome of one triggered run.
type RunResult struct {
	SessionID string
	Summary   string
	Steps     int
	Tools     int
	Writes    int
	Skipped   []string
	Error     string
	// Suspended is true when the run stopped at a confirm-level action and is
	// waiting for a human. The engine then keeps the incident in
	// awaiting_approval until Resume finishes it.
	Suspended bool
	// ApprovalID links the incident to the pending approval row.
	ApprovalID string
	// BudgetExceeded is true when the run stopped because a cap was hit.
	BudgetExceeded bool
	// NoRunner is true when the run could not start because no handling runner
	// is configured. Like BudgetExceeded, this is "we never ran", not "we
	// failed" — a fresh install would otherwise turn every detected anomaly
	// into a red failed incident.
	NoRunner bool
}

// Runner is implemented by the handling layer (AI agent, playbook executor…).
// The default implementation records intent and hands the incident to a human.
type Runner interface {
	RunIncident(ctx context.Context, req RunRequest) (RunResult, error)
}

// Engine matches incidents against policies and runs them one at a time.
type Engine struct {
	DB     *gorm.DB
	Runner Runner
	// Learning 学习期：只记录信号与事件，不触发 Runner。
	Learning bool

	// MaintenanceStart/End delimit a daily window ("02:00"/"04:00") during which
	// incidents are still recorded but no policy wakes the runner.
	MaintenanceStart string
	MaintenanceEnd   string
	// DailyLimit caps how many runs a single policy may start per day (0 =
	// unlimited). Counted from ec_runs, so it survives restarts.
	DailyLimit int
	// RelatedChanges 返回与事件相关的变更摘要（app 层注入；nil 表示不注入）。
	RelatedChanges func(inc Incident) []string

	mu    sync.Mutex
	sem   chan struct{}
	queue chan queued
	once  sync.Once
	last  map[string]time.Time
}

// queued is one incident waiting for its turn.
type queued struct {
	inc    Incident
	policy TriggerPolicy
}

// NewEngine creates the trigger engine.
func NewEngine(db *gorm.DB) *Engine {
	return &Engine{
		DB:    db,
		sem:   make(chan struct{}, 1),
		queue: make(chan queued, 32),
		last:  map[string]time.Time{},
	}
}

// --- policy storage ----------------------------------------------------------

// SeedDefaults inserts the shipped policies when missing by name.
func (e *Engine) SeedDefaults() error {
	if e.DB == nil {
		return nil
	}
	// Per-name, not "only when the table is empty": a new default policy must
	// reach existing installations too.
	for _, p := range defaultPolicies() {
		var n int64
		e.DB.Model(&TriggerPolicy{}).Where("name = ?", p.Name).Count(&n)
		if n > 0 {
			continue
		}
		if err := e.DB.Create(&p).Error; err != nil {
			return err
		}
	}
	return nil
}

// List returns all policies.
func (e *Engine) List() ([]TriggerPolicy, error) {
	var out []TriggerPolicy
	err := e.DB.Order("id").Find(&out).Error
	return out, err
}

// Update changes the mutable fields of a policy.
func (e *Engine) Update(id uint, in TriggerPolicy) (*TriggerPolicy, error) {
	var p TriggerPolicy
	if err := e.DB.First(&p, id).Error; err != nil {
		return nil, err
	}
	if in.Mode != "" {
		p.Mode = in.Mode
	}
	if in.MinSeverity != "" {
		p.MinSeverity = in.MinSeverity
	}
	if in.Family != "" {
		p.Family = in.Family
	}
	if in.Description != "" {
		p.Description = in.Description
	}
	if in.Prompt != "" {
		p.Prompt = in.Prompt
	}
	if in.Verify != "" {
		p.Verify = in.Verify
	}
	if in.AllowTools != "" {
		p.AllowTools = in.AllowTools
	}
	if in.DenyTools != "" {
		p.DenyTools = in.DenyTools
	}
	if in.AutoTools != "" {
		p.AutoTools = in.AutoTools
	}
	if in.Notify != "" {
		p.Notify = in.Notify
	}
	p.Enabled = in.Enabled
	if in.CooldownSec > 0 {
		p.CooldownSec = in.CooldownSec
	}
	if in.MaxWrites > 0 {
		p.MaxWrites = in.MaxWrites
	}
	if in.MaxSteps > 0 {
		p.MaxSteps = in.MaxSteps
	}
	if in.MaxSeconds > 0 {
		p.MaxSeconds = in.MaxSeconds
	}
	if err := ValidatePolicy(&p); err != nil {
		return nil, err
	}
	p.UpdatedAt = time.Now()
	if err := e.DB.Save(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// Create adds a new policy.
func (e *Engine) Create(in TriggerPolicy) (*TriggerPolicy, error) {
	p := in
	if p.CooldownSec == 0 {
		p.CooldownSec = 1800
	}
	if p.MaxWrites == 0 {
		p.MaxWrites = 1
	}
	if p.MaxSteps == 0 {
		p.MaxSteps = 12
	}
	if p.MaxSeconds == 0 {
		p.MaxSeconds = 300
	}
	if p.MinSeverity == "" {
		p.MinSeverity = SeverityHigh
	}
	if p.Mode == "" {
		p.Mode = ModeShadow
	}
	if err := ValidatePolicy(&p); err != nil {
		return nil, err
	}
	var n int64
	e.DB.Model(&TriggerPolicy{}).Where("name = ?", p.Name).Count(&n)
	if n > 0 {
		return nil, fmt.Errorf("策略名 %q 已存在", p.Name)
	}
	if err := e.DB.Create(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// Delete removes a policy. Incidents already produced by it keep their policy
// name for the record.
func (e *Engine) Delete(id uint) error {
	var p TriggerPolicy
	if err := e.DB.First(&p, id).Error; err != nil {
		return err
	}
	return e.DB.Delete(&TriggerPolicy{}, id).Error
}

// knownFamilies are the scenario keys signal sources actually emit.
var knownFamilies = []string{
	"webshell", familyAuthAnomaly, "proc.anomaly", "net.anomaly", familyLogGrowth, familyMetric,
	FamilySecurity,
}

// KnownFamilies returns the scenario keys a policy can target.
func KnownFamilies() []string { return append([]string(nil), knownFamilies...) }

// ResponseTools are the reversible primitives a policy may whitelist.
var ResponseTools = []string{
	"quarantine_file", "restore_quarantine",
	"freeze_process", "resume_process",
	"block_ip", "unblock_ip",
	"truncate_log",
	"snapshot_path",
}

// ValidatePolicy rejects configurations that would silently do nothing.
func ValidatePolicy(p *TriggerPolicy) error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("策略名不能为空")
	}
	if len(p.Name) > 96 {
		return fmt.Errorf("策略名过长（最多 96 字符）")
	}
	if strings.TrimSpace(p.Family) == "" {
		return fmt.Errorf("必须选择适用场景（family）")
	}
	ok := false
	for _, f := range knownFamilies {
		if f == p.Family {
			ok = true
			break
		}
	}
	if !ok {
		return fmt.Errorf("未知场景 %q，可选：%s", p.Family, strings.Join(knownFamilies, " / "))
	}
	switch p.Mode {
	case ModeShadow, ModeAssist, ModeAuto:
	default:
		return fmt.Errorf("非法的运行模式 %q（可选 shadow / assist / auto）", p.Mode)
	}
	switch p.MinSeverity {
	case SeverityInfo, SeverityLow, SeverityMedium, SeverityHigh, SeverityCritical:
	default:
		return fmt.Errorf("非法的等级 %q", p.MinSeverity)
	}
	if p.CooldownSec < 0 || p.CooldownSec > 86400 {
		return fmt.Errorf("冷却时间需在 0~86400 秒之间")
	}
	if p.MaxWrites < 0 || p.MaxWrites > 20 {
		return fmt.Errorf("写动作上限需在 0~20 之间")
	}
	if p.MaxSteps < 1 || p.MaxSteps > 50 {
		return fmt.Errorf("最大步数需在 1~50 之间")
	}
	if p.MaxSeconds < 30 || p.MaxSeconds > 3600 {
		return fmt.Errorf("最长运行时间需在 30~3600 秒之间")
	}
	for _, f := range []struct {
		name string
		val  string
	}{{"allowTools", p.AllowTools}, {"denyTools", p.DenyTools},
		{"autoTools", p.AutoTools}, {"verify", p.Verify}} {
		if strings.TrimSpace(f.val) == "" {
			continue
		}
		var arr []json.RawMessage
		if err := json.Unmarshal([]byte(f.val), &arr); err != nil {
			return fmt.Errorf("%s 必须是 JSON 数组，例如 [\"block_ip\"]", f.name)
		}
	}
	return nil
}

// --- dispatch ----------------------------------------------------------------

// Match returns the first enabled policy that covers the incident severity.
func (e *Engine) Match(inc Incident) *TriggerPolicy {
	var list []TriggerPolicy
	e.DB.Where("enabled = ? AND family = ?", true, inc.Family).Find(&list)
	for i := range list {
		p := &list[i]
		if SeverityRank(inc.Severity) >= SeverityRank(p.MinSeverity) {
			return p
		}
	}
	return nil
}

// OnIncident is called by the aggregator for every signal fold.
func (e *Engine) OnIncident(inc Incident, sig Signal) {
	if e.Runner == nil || e.DB == nil {
		return
	}
	if e.Learning {
		e.DB.Model(&Incident{}).Where("id = ?", inc.ID).
			Update("summary", "学习期：仅记录信号，不触发处置")
		return
	}
	p := e.Match(inc)
	if p == nil {
		return
	}

	// 持续型聚合事件（例如一直在爆破的 SSH）在第一次处置之后只累加计数。
	if inc.SessionID != "" && IsOngoingGroup(inc.GroupKey) {
		return
	}

	e.mu.Lock()
	last := e.last[p.Name]
	if p.CooldownSec > 0 && time.Since(last) < time.Duration(p.CooldownSec)*time.Second {
		remain := time.Duration(p.CooldownSec)*time.Second - time.Since(last)
		e.mu.Unlock()
		// Say so instead of silently doing nothing.
		e.DB.Model(&Incident{}).Where("id = ? AND (summary = '' OR summary IS NULL)", inc.ID).
			Updates(map[string]any{
				"policy_id":   p.ID,
				"policy_name": p.Name,
				"summary": fmt.Sprintf("已匹配策略「%s」，但该策略在冷却中（剩余 %s），本次不做自动处置，请人工判断。",
					p.Name, remain.Round(time.Second)),
			})
		return
	}
	e.last[p.Name] = time.Now()
	e.mu.Unlock()

	e.once.Do(func() { go e.worker() })
	select {
	case e.queue <- queued{inc: inc, policy: *p}:
	default:
		slog.Warn("eventcenter: trigger queue full, incident dropped", "incident", inc.ID)
	}
}

// worker consumes queued incidents one at a time.
func (e *Engine) worker() {
	for q := range e.queue {
		// The incident may have been resolved, ignored or taken over while it was
		// waiting: re-read the authoritative row before spending budget.
		var cur Incident
		if err := e.DB.First(&cur, "id = ?", q.inc.ID).Error; err != nil {
			continue
		}
		switch cur.Status {
		case IncidentIgnored, IncidentTakenOver, IncidentResolved, IncidentFailed:
			continue
		}
		e.sem <- struct{}{}
		e.run(cur, q.policy)
		<-e.sem
	}
}

// updateBreaker maintains the per-policy failure streak and trips the breaker.
func (e *Engine) updateBreaker(p TriggerPolicy, status string, noRunner bool) {
	if e.DB == nil || p.ID == 0 {
		return
	}
	if noRunner {
		e.DB.Model(&TriggerPolicy{}).Where("id = ?", p.ID).
			Update("consecutive_failures", 0)
		res := e.DB.Model(&TriggerPolicy{}).
			Where("id = ? AND enabled = ? AND disabled_reason <> ?", p.ID, false, "").
			Updates(map[string]any{"enabled": true, "disabled_reason": ""})
		if res.RowsAffected > 0 {
			slog.Info("eventcenter: policy re-enabled — 之前的失败是因为处置 Runner 未启用", "policy", p.Name)
		}
		return
	}
	if status == IncidentResolved {
		if p.ConsecutiveFailures != 0 || p.DisabledReason != "" {
			e.DB.Model(&TriggerPolicy{}).Where("id = ?", p.ID).
				Updates(map[string]any{"consecutive_failures": 0, "disabled_reason": ""})
		}
		return
	}
	if status != IncidentFailed {
		return
	}
	n := p.ConsecutiveFailures + 1
	upd := map[string]any{"consecutive_failures": n}
	if n >= breakerThreshold {
		upd["enabled"] = false
		upd["disabled_reason"] = fmt.Sprintf("连续 %d 次运行失败，已自动停用；确认剧本无误后手动启用", n)
		slog.Warn("eventcenter: policy disabled by breaker", "policy", p.Name, "failures", n)
	}
	e.DB.Model(&TriggerPolicy{}).Where("id = ?", p.ID).Updates(upd)
}

// breakerThreshold is how many failures in a row disable a policy.
// Two, not three: the first failure is a bad day, the second is a playbook that
// does not work.
const breakerThreshold = 2

// suppressWindow is how far back a human "ignore" still counts.
const suppressWindow = 7 * 24 * time.Hour

// suppressHits is how many ignores of the same group make us stop waking the
// runner. Two is deliberate: one ignore can be a one-off, two is a pattern.
const suppressHits = 2

func (e *Engine) run(inc Incident, p TriggerPolicy) {
	if reason, quiet := e.suppressed(inc); quiet {
		e.recordSuppressed(inc, p, reason)
		return
	}
	if reason, quiet := e.noiseSuppressed(p, time.Now()); quiet {
		e.recordSuppressed(inc, p, reason)
		return
	}

	var signals []Signal
	e.DB.Where("incident_id = ?", inc.ID).Order("observed_at").Limit(50).Find(&signals)

	mode := p.Mode
	// Critical incidents never run unattended, whatever the policy says.
	if inc.Severity == SeverityCritical && mode == ModeAuto {
		mode = ModeAssist
		slog.Info("eventcenter: incident is critical, downgrading auto to assist", "incident", inc.ID)
	}

	req := RunRequest{
		Incident:     inc,
		Policy:       p,
		Mode:         mode,
		Prompt:       strings.ReplaceAll(p.Prompt, "{title}", inc.Title),
		AllowedTools: splitJSON(p.AllowTools),
		DeniedTools:  splitJSON(p.DenyTools),
		MaxWrites:    p.MaxWrites,
		AutoTools:    splitJSON(p.AutoTools),
		MaxSteps:     p.MaxSteps,
		MaxSeconds:   p.MaxSeconds,
		Signals:      signals,
	}
	if e.RelatedChanges != nil {
		req.RelatedChanges = e.RelatedChanges(inc)
	}

	// 安全红线：变更类事件只能引起「调查」，永远不能引起「动作」。
	// 如果写一个被监控的配置文件就能触发自动处置，等于新增一条远程触发路径。
	if inc.Family == FamilyChange {
		req.Mode = ModeShadow
		req.MaxWrites = 0
		req.AutoTools = nil
		// 光靠 Mode=shadow 不够：执行器是外部组件，一旦它没有正确解读 mode，
		// 「改一个配置文件」就变成了一条远程触发写操作的路径。这里把写类工具
		// 显式加入拒绝清单，形成与 mode 无关的第二道闸门。
		// 硬编码在代码里、不读 ec_policies：这条约束不允许被配置绕过。
		for _, tool := range changeDeniedTools {
			req.DeniedTools = appendUnique(req.DeniedTools, tool)
		}
		if req.MaxSteps <= 0 || req.MaxSteps > 8 {
			req.MaxSteps = 8
		}
	}

	e.DB.Model(&Incident{}).Where("id = ?", inc.ID).Updates(map[string]any{
		"status":      IncidentTriggered,
		"policy_id":   p.ID,
		"policy_name": p.Name,
		"mode":        req.Mode,
	})
	now := time.Now()
	e.DB.Model(&TriggerPolicy{}).Where("id = ?", p.ID).Update("last_run_at", now)

	runRow := Run{
		IncidentID: inc.ID, PolicyName: p.Name, Mode: req.Mode,
		Status: "running", StartedAt: now, Attempt: 1,
	}
	e.DB.Create(&runRow)

	ctx := context.Background()
	cancel := func() {}
	if req.MaxSeconds > 0 {
		var c context.CancelFunc
		ctx, c = context.WithTimeout(ctx, time.Duration(req.MaxSeconds)*time.Second)
		cancel = c
	}
	defer cancel()

	e.DB.Model(&Incident{}).Where("id = ?", inc.ID).Update("status", IncidentRunning)

	res, runErr := e.Runner.RunIncident(ctx, req)
	fin := time.Now()

	// Suspended: the run stopped at a confirm-level action and is waiting for a
	// human decision.
	if res.Suspended {
		e.DB.Model(&Run{}).Where("id = ?", runRow.ID).Updates(map[string]any{
			"status":     "suspended",
			"session_id": res.SessionID,
			"steps":      res.Steps,
			"tools":      res.Tools,
			"writes":     res.Writes,
			"summary":    res.Summary,
		})
		e.DB.Model(&Incident{}).Where("id = ?", inc.ID).Updates(map[string]any{
			"status":      IncidentAwaitingApproval,
			"session_id":  res.SessionID,
			"approval_id": res.ApprovalID,
			"summary":     res.Summary,
			"updated_at":  time.Now(),
		})
		return
	}

	upd := map[string]any{
		"status":      "success",
		"session_id":  res.SessionID,
		"steps":       res.Steps,
		"tools":       res.Tools,
		"writes":      res.Writes,
		"summary":     res.Summary,
		"finished_at": fin,
		"attempt":     1,
	}
	if len(res.Skipped) > 0 {
		if b, jerr := json.Marshal(res.Skipped); jerr == nil {
			upd["skipped"] = string(b)
		}
	}
	status := IncidentResolved
	verifyState := ""
	if runErr != nil {
		upd["status"] = "failed"
		upd["error"] = runErr.Error()
		status = IncidentFailed
	}
	e.DB.Model(&Run{}).Where("id = ?", runRow.ID).Updates(upd)

	// Quality gate: a run that produced no usable conclusion is a failure.
	if runErr == nil && len(strings.TrimSpace(res.Summary)) < 20 {
		status = IncidentFailed
		verifyState = "empty-report"
	}

	// Budget exhaustion is its own outcome, not a failure of the playbook.
	if res.BudgetExceeded {
		verifyState = "budget_exceeded"
		if res.Steps == 0 && res.Tools == 0 {
			status = IncidentSkipped
		} else {
			status = IncidentFailed
		}
	}

	// 未接入处置 Runner 同样是「没跑」，不是「跑失败」。
	if res.NoRunner {
		verifyState = "no-runner"
		status = IncidentOpen
		res.Summary = "已感知到该异常，自主处置 Runner 未接入，本次只记录并等待人工处置。\n\n" +
			"可在事件详情里执行处置动作（隔离/封禁/冻结），或标记误报。"
		delete(upd, "error")
	}

	incUpd := map[string]any{
		"status":       status,
		"session_id":   res.SessionID,
		"summary":      res.Summary,
		"verify_state": verifyState,
		"updated_at":   time.Now(),
	}
	// 攻击仍在继续、而且这次调查没动过任何东西：事件保持待处置。
	if status == IncidentResolved && res.Writes == 0 && IsOngoingGroup(inc.GroupKey) {
		status = IncidentOpen
		incUpd["status"] = status
	}
	if status == IncidentResolved || status == IncidentFailed || status == IncidentUnverified {
		incUpd["closed_at"] = fin
	}
	e.DB.Model(&Incident{}).Where("id = ?", inc.ID).Updates(incUpd)
	e.updateBreaker(p, status, res.NoRunner)
}

// --- feedback-driven suppression ---------------------------------------------

// suppressed reports whether this group has been ignored by a human often enough
// that waking the runner again would just be noise.
func (e *Engine) suppressed(inc Incident) (string, bool) {
	if e.DB == nil || inc.GroupKey == "" {
		return "", false
	}
	var n int64
	e.DB.Model(&Incident{}).
		Where("group_key = ? AND status = ? AND updated_at > ?",
			inc.GroupKey, IncidentIgnored, time.Now().Add(-suppressWindow)).
		Count(&n)
	if n < suppressHits {
		return "", false
	}
	return fmt.Sprintf("同类事件近 7 天已被人工忽略 %d 次，本次只记录不自动处置", n), true
}

// noiseSuppressed covers the two throttles that protect the budget over time.
func (e *Engine) noiseSuppressed(p TriggerPolicy, now time.Time) (string, bool) {
	if inWindow(now, e.MaintenanceStart, e.MaintenanceEnd) {
		return fmt.Sprintf("处于维护窗口（%s–%s），只记录不自动处置", e.MaintenanceStart, e.MaintenanceEnd), true
	}
	if e.DailyLimit > 0 && e.DB != nil {
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		var n int64
		e.DB.Model(&Run{}).
			Where("policy_name = ? AND started_at >= ?", p.Name, start).
			Count(&n)
		if int(n) >= e.DailyLimit {
			return fmt.Sprintf("该策略今日已运行 %d 次，达到上限 %d，只记录不自动处置", n, e.DailyLimit), true
		}
	}
	return "", false
}

// inWindow reports whether now falls inside the daily [start, end) window. A
// window that wraps midnight (22:00–02:00) is supported.
func inWindow(now time.Time, start, end string) bool {
	if start == "" || end == "" || start == end {
		return false
	}
	s, err1 := parseClock(start)
	f, err2 := parseClock(end)
	if err1 != nil || err2 != nil {
		return false
	}
	cur := now.Hour()*60 + now.Minute()
	if s <= f {
		return cur >= s && cur < f
	}
	return cur >= s || cur < f
}

func parseClock(s string) (int, error) {
	parts := strings.SplitN(strings.TrimSpace(s), ":", 2)
	if len(parts) != 2 {
		return 0, fmt.Errorf("bad clock %q", s)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, err
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, err
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, fmt.Errorf("clock out of range %q", s)
	}
	return h*60 + m, nil
}

// recordSuppressed logs a skipped run so the decision is auditable.
func (e *Engine) recordSuppressed(inc Incident, p TriggerPolicy, reason string) {
	now := time.Now()
	e.DB.Create(&Run{
		IncidentID: inc.ID, PolicyName: p.Name, Mode: p.Mode,
		Status: "skipped", Error: reason,
		StartedAt: now, FinishedAt: &now, Attempt: 0,
	})
	e.DB.Model(&Incident{}).Where("id = ?", inc.ID).Updates(map[string]any{
		"policy_id":   p.ID,
		"policy_name": p.Name,
		"summary":     reason,
		"updated_at":  now,
	})
}

// --- defaults ----------------------------------------------------------------

func defaultPolicies() []TriggerPolicy {
	readTools := `["sys_overview","list_processes","list_ports","list_disks","list_services","read_file","search_logs","list_network"]`
	return []TriggerPolicy{
		{
			Name: "auth-anomaly", Enabled: true, Family: familyAuthAnomaly,
			MinSeverity: SeverityHigh, Mode: ModeAssist,
			CooldownSec: 1800, MaxWrites: 2, MaxSteps: 10, MaxSeconds: 240,
			AllowTools:  readTools + `,"block_ip"`,
			AutoTools:   `["block_ip"]`,
			DenyTools:   `["exec_command","write_file","delete_path","modify_sshd"]`,
			Notify:      "panel",
			Description: "登录行为异常：取证登录来源与现场，必要时临时封禁 IP",
			Prompt: "事件「{title}」已确认，请按 playbook 处置：\n" +
				"1) 只读取证：谁在什么时候从哪里登录、认证方式、当前会话；\n" +
				"2) 判断是正常运维、误报还是入侵，说明依据；\n" +
				"3) 若高度可疑：block_ip 临时封禁来源 IP（带 TTL）；不要修改 sshd 配置；\n" +
				"4) 列出需人工确认的深处置项。",
		},
		{
			Name: "proc-anomaly", Enabled: true, Family: "proc.anomaly",
			MinSeverity: SeverityCritical, Mode: ModeAssist,
			CooldownSec: 1800, MaxWrites: 3, MaxSteps: 10, MaxSeconds: 240,
			AllowTools:  readTools + `,"freeze_process"`,
			DenyTools:   `["exec_command","delete_path"]`,
			Notify:      "panel",
			Description: "可疑进程（挖矿/反弹 shell/web 用户派生 shell）：冻结而非杀",
			Prompt: "事件「{title}」已确认，请处置：\n1) 只读取证进程 cmdline、父子链、打开的文件、网络连接；\n" +
				"2) 判断是否恶意，说明依据；\n3) 若确认恶意：freeze_process 冻结（不要 kill）；\n" +
				"4) 列出需人工确认的清理与持久化排查项。",
		},
		{
			Name: "net-anomaly", Enabled: false, Family: "net.anomaly",
			MinSeverity: SeverityHigh, Mode: ModeShadow,
			CooldownSec: 1800, MaxWrites: 1, MaxSteps: 8, MaxSeconds: 180,
			AllowTools: readTools, DenyTools: `["exec_command"]`,
			Notify:      "panel",
			Description: "异常外联（默认关闭）：仅观察",
			Prompt:      "事件「{title}」：请只读排查该外联的发起进程、目标与是否为已知业务，不要做任何写操作。",
		},
		{
			Name: "log-growth", Enabled: true, Family: familyLogGrowth,
			MinSeverity: SeverityHigh, Mode: ModeShadow,
			CooldownSec: 1800, MaxWrites: 1, MaxSteps: 8, MaxSeconds: 180,
			AllowTools:  readTools + `,"truncate_log"`,
			AutoTools:   `["truncate_log"]`,
			DenyTools:   `["exec_command","delete_path"]`,
			Notify:      "panel",
			Description: "日志暴涨（影子模式）：找出持有进程与原因，只记录打算怎么做",
			Prompt: "事件「{title}」：请只读排查是哪个进程在写、写了什么模板、是否日志轮转失效；" +
				"给出处置建议（轮转/截断/重启应用），影子模式下不要执行任何写操作。",
		},
		{
			Name: "change-review", Enabled: true, Family: FamilyChange,
			MinSeverity: SeverityHigh, Mode: ModeShadow,
			CooldownSec: 600, MaxWrites: 0, MaxSteps: 12, MaxSeconds: 240,
			AllowTools:  readTools,
			DenyTools:   `["exec_command","write_file","delete_path","modify_sshd","service_control","kill_process","firewall_rule"]`,
			Notify:      "panel",
			Description: "可疑变更：判断这次修改是否恶意，给出回滚或放行建议（只读）",
			Prompt: "主机上发生了一次被规则判为可疑的配置变更，事件「{title}」。请做深度分析，不要修改任何东西。\n" +
				"1) 先看这次变更本身：改了什么、语义上是否危险；\n" +
				"2) 再核对操作者：近期登录日志、该账号是否常用；\n" +
				"3) 判断这是孤立运维操作，还是攻击链的一环（参考同期事件）。\n" +
				"结论格式：【判定】正常运维 / 需人工确认 / 高度可疑；【依据】；【建议】。",
		},
		{
			Name: "security-response", Enabled: true, Family: FamilySecurity,
			MinSeverity: SeverityHigh, Mode: ModeAssist,
			CooldownSec: 1800, MaxWrites: 2, MaxSteps: 10, MaxSeconds: 300,
			AllowTools:  readTools + `,"quarantine_file","snapshot_path"`,
			AutoTools:   `["quarantine_file"]`,
			DenyTools:   `["exec_command","delete_path","modify_sshd","firewall_rule"]`,
			Notify:      "panel",
			Description: "文件完整性变更或主机威胁被发现时，先取证再隔离",
			Prompt: "主机安全模块发现：{title}。请先核实这条发现是否真实，不要假设它一定是攻击。\n" +
				"确认为恶意的，用 quarantine_file 隔离相关文件并说明理由；只是正常运维改动的，说明判断依据即可。",
		},
	}
}

func splitJSON(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil
	}
	return out
}

// changeDeniedTools 是变更类事件永久禁止调用的工具。
//
// 变更事件来自「主机上发生了修改」这一事实，它的可信度取决于采集侧，
// 而采集侧读的是文件系统 —— 一个能写文件的攻击者理论上可以构造出让 Agent
// 去「处置」的变更。因此这类事件只允许读，任何有副作用的工具都必须拒绝，
// 且这份清单**不读数据库**，运维无法通过策略把它改回来。
var changeDeniedTools = []string{
	"exec_command",
	"block_ip",
	"freeze_process",
	"quarantine_file",
	"restore_quarantine",
	"delete_quarantine_copy",
	"truncate_log",
	"write_file",
	"delete_file",
	"restart_service",
	"kill_process",
}

// appendUnique 向列表追加不重复的元素。
//
// 参数 Parameters:
//   - list ([]string): 原列表。
//   - item (string): 待追加元素。
//
// 返回 Returns:
//   - result ([]string): 追加后的列表。
func appendUnique(list []string, item string) []string {
	for _, existing := range list {
		if existing == item {
			return list
		}
	}
	return append(list, item)
}
