// 触发引擎：决定哪些事件唤起处置 Runner、以哪种模式、带多少预算。
// 策略是数据（数据库行），不是代码，管理员可以按场景随时调整自主程度。
// 移植自 OpsMini internal/trigger/engine.go，Runner 先落地为
// 「记录 + 等人工处置」，接口留给将来的 AI Agent 接入。
package eventcenter

import (
	"context"
	"encoding/json"
	"errors"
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
	// MaxTokens 是本次运行的 token 预算（0 = Runner 默认值，对齐 OpsMini）。
	MaxTokens int
	Signals   []Signal
	// Verify 是策略里的验证断言 JSON（运行结束后由引擎执行；空 = 不验证）。
	Verify string
	// NoAutoRollback 关闭验证失败后的自动回滚（默认回滚可逆动作）。
	NoAutoRollback bool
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
	// Tokens 是本次运行消耗的 token 总量（输入+输出；未统计为 0）。
	Tokens int
	// ReportRel 是归档报告相对 reports_dir 的路径（自主运行产出时非空）。
	ReportRel string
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
	// NoModel is true when the run could not start because no LLM provider is
	// configured（对齐 OpsMini NoModel：不算失败，事件回 open 并给出指引）。
	NoModel bool
	// ActionChecks 记录验证断言的执行结果（JSON 文本；空 = 未验证）。
	ActionChecks string
	// SuspensionState 挂起时的续跑现场（JSON 文本；仅 Suspended=true 时有值）。
	// 引擎把它落到 ec_suspensions，审批通过/拒绝后交回 Runner 续跑。
	SuspensionState string
}

// Runner is implemented by the handling layer (AI agent, playbook executor…).
// The default implementation records intent and hands the incident to a human.
type Runner interface {
	RunIncident(ctx context.Context, req RunRequest) (RunResult, error)
}

// ResumeRequest 是一次挂起运行的续跑请求（人工批准/拒绝待确认动作后）。
type ResumeRequest struct {
	RunRequest
	// ApprovalID 待决定的审批记录 ID。
	ApprovalID string
	// Approved true=批准执行待确认动作；false=拒绝并取消。
	Approved bool
	// SuspensionState 挂起时保存的续跑现场（Runner 自定义格式）。
	SuspensionState string
}

// ResumeRunner 是可选接口：支持在人工审批后续跑挂起运行的 Runner 实现它。
type ResumeRunner interface {
	ResumeIncident(ctx context.Context, req ResumeRequest) (RunResult, error)
}

// Engine matches incidents against policies and runs them one at a time.
type Engine struct {
	DB     *gorm.DB
	Runner Runner
	// Exec 处置执行通道（验证断言的 process_absent / disk_usage_lt 与回滚用）；
	// nil 时这两类断言记为「无法验证」，不据此判失败。
	Exec *SSHExecutor
	// Learning 学习期：只记录信号与事件，不触发 Runner。
	Learning bool

	// MaintenanceStart/End delimit a daily window ("02:00"/"04:00") during which
	// incidents are still recorded but no policy wakes the runner.
	MaintenanceStart string
	MaintenanceEnd   string
	// DailyLimit caps how many runs a single policy may start per day (0 =
	// unlimited). Counted from ec_runs, so it survives restarts.
	DailyLimit int
	// Paused 急停查询钩子（Service 注入）：急停期间的自动运行强制降级 shadow
	//（对齐 OpsMini kill-switch：事件照常记录，但 Runner 不做任何写动作）。
	Paused func() bool
	// RelatedChanges 返回与事件相关的变更摘要（app 层注入；nil 表示不注入）。
	RelatedChanges func(inc Incident) []string
	// Notify 事件处置完成/挂起时的通知钩子（app 层注入通知服务；nil 表示不通知）。
	Notify func(inc Incident, text string)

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
// Existing default policies whose allow/deny/auto JSON is invalid (the old
// string-concat bug produced `["read"],"block_ip"`) are repaired in place so
// the runner whitelist starts working again without wiping admin edits that
// already parse as JSON arrays.
func (e *Engine) SeedDefaults() error {
	if e.DB == nil {
		return nil
	}
	// Per-name, not "only when the table is empty": a new default policy must
	// reach existing installations too.
	for _, p := range defaultPolicies() {
		var existing TriggerPolicy
		err := e.DB.Where("name = ?", p.Name).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if err := e.DB.Create(&p).Error; err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		updates := map[string]any{}
		broken := !jsonToolArrayOK(existing.AllowTools) || !jsonToolArrayOK(existing.DenyTools) || !jsonToolArrayOK(existing.AutoTools)
		if broken {
			updates["allow_tools"] = p.AllowTools
			updates["deny_tools"] = p.DenyTools
			updates["auto_tools"] = p.AutoTools
		} else if strings.Contains(p.AllowTools, `"dir_usage"`) && !strings.Contains(existing.AllowTools, `"dir_usage"`) {
			// 旧默认白名单漏了 dir_usage；只补这一项，不覆盖管理员后来改过的清单。
			var arr []string
			if json.Unmarshal([]byte(existing.AllowTools), &arr) == nil {
				arr = append(arr, "dir_usage")
				if b, err := json.Marshal(arr); err == nil {
					updates["allow_tools"] = string(b)
				}
			}
		}
		if existing.MaxTokens <= 0 && p.MaxTokens > 0 {
			updates["max_tokens"] = p.MaxTokens
		}
		if strings.TrimSpace(existing.Verify) == "" && strings.TrimSpace(p.Verify) != "" {
			updates["verify"] = p.Verify
		}
		if len(updates) == 0 {
			continue
		}
		if err := e.DB.Model(&TriggerPolicy{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}

// jsonToolArrayOK reports whether s is empty or a JSON array (policy tool lists).
func jsonToolArrayOK(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	var arr []json.RawMessage
	return json.Unmarshal([]byte(s), &arr) == nil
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
//
// 变更（change）与 Windows 关键文件完整性（file.integrity）虽不触发自主处置
// 之外的写动作（引擎对 family=change 硬降级 shadow），但允许管理员为它们建
// 自定义策略（如调整 prompt / 通知方式），因此同样列为可选场景。
var knownFamilies = []string{
	"webshell", familyAuthAnomaly, "proc.anomaly", "net.anomaly", familyLogGrowth, familyMetric,
	FamilySecurity, FamilyChange, "file.integrity",
}

// KnownFamilies returns the scenario keys a policy can target.
func KnownFamilies() []string { return append([]string(nil), knownFamilies...) }

// ResponseTools are the reversible primitives a policy may whitelist.
var ResponseTools = []string{
	"quarantine_file", "restore_quarantine",
	"freeze_process", "resume_process",
	"block_ip", "unblock_ip",
	"truncate_log",
	"snapshot_path", "restore_snapshot",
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
	// 急停（kill-switch）：自动运行强制降级 shadow、清零写预算与自动工具——
	// 对齐 OpsMini「急停后只观察不动作」；人工处置动作由 requireActive 另行拦截。
	if mode != ModeShadow && e.Paused != nil && e.Paused() {
		mode = ModeShadow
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

	e.DB.Model(&Incident{}).Where("id = ?", inc.ID).Update("status", IncidentRunning)

	// attemptRun 执行一次 Runner 调用（带 MaxSeconds 超时）。验证失败的重试、
	// 断言执行与回滚都在外层完成，这里只负责「跑一轮」。
	attemptRun := func(r RunRequest, seconds int) (RunResult, error) {
		ctx := context.Background()
		cancel := func() {}
		if seconds > 0 {
			var c context.CancelFunc
			ctx, c = context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
			cancel = c
		}
		defer cancel()
		return e.Runner.RunIncident(ctx, r)
	}

	res, runErr := attemptRun(req, req.MaxSeconds)
	fin := time.Now()

	// 事后验证（对齐 OpsMini Safety.Verify）：断言失败重试一轮（半超时，≥60s），
	// 仍失败则事件判 failed 并回滚可逆动作。挂起（awaiting_approval）与运行
	// 出错不做验证——挂起要人决策、出错本身已是失败。
	verifyFailed := false
	if runErr == nil && !res.Suspended {
		assertions := parseVerifyAssertions(req.Verify)
		if len(assertions) > 0 {
			ok, checks := e.runVerifyAssertions(inc, assertions)
			res.ActionChecks = checks
			if !ok {
				verifyFailed = true
				{
					second := req.MaxSeconds / 2
					if second < 60 {
						second = 60
					}
					slog.Info("eventcenter: verification failed, retrying once",
						"incident", inc.ID, "attempt", 2)
					retryReq := req
					retryReq.Prompt += "\n\n上一轮处置未通过事后验证，请先复核已执行的动作是否真正生效，再补齐遗漏步骤；已完成的动作不要重复执行。"
					if res2, err2 := attemptRun(retryReq, second); err2 == nil && !res2.Suspended {
						ok2, checks2 := e.runVerifyAssertions(inc, assertions)
						res2.ActionChecks = checks2
						res = res2
						fin = time.Now()
						if ok2 {
							verifyFailed = false
						}
						e.DB.Model(&Run{}).Where("id = ?", runRow.ID).Update("attempt", 2)
					} else if err2 == nil && res2.Suspended {
						// 重试轮也挂起：交还给挂起分支处理（覆盖 res）。
						res = res2
						verifyFailed = false
						e.DB.Model(&Run{}).Where("id = ?", runRow.ID).Update("attempt", 2)
					}
				}
			}
		}
	}

	// Suspended: the run stopped at a confirm-level action and is waiting for a
	// human decision.
	if res.Suspended {
		e.DB.Model(&Run{}).Where("id = ?", runRow.ID).Updates(map[string]any{
			"status":     "suspended",
			"session_id": res.SessionID,
			"steps":      res.Steps,
			"tools":      res.Tools,
			"writes":     res.Writes,
			"tokens":     res.Tokens,
			"summary":    res.Summary,
		})
		e.DB.Model(&Incident{}).Where("id = ?", inc.ID).Updates(map[string]any{
			"status":      IncidentAwaitingApproval,
			"session_id":  res.SessionID,
			"approval_id": res.ApprovalID,
			"summary":     res.Summary,
			"updated_at":  time.Now(),
		})
		if res.ApprovalID != "" {
			e.saveSuspension(res.ApprovalID, inc.ID, runRow.ID, res.SuspensionState)
		}
		if e.Notify != nil {
			e.Notify(inc, fmt.Sprintf("【%s】%s — 等待人工确认\n%s",
				strings.ToUpper(inc.Severity), inc.Title, truncateText(res.Summary, 400)))
		}
		return
	}

	upd := map[string]any{
		"status":      "success",
		"session_id":  res.SessionID,
		"steps":       res.Steps,
		"tools":       res.Tools,
		"writes":      res.Writes,
		"tokens":      res.Tokens,
		"summary":     res.Summary,
		"finished_at": fin,
		"attempt":     1,
	}
	if res.ReportRel != "" {
		upd["report_rel"] = res.ReportRel
	}
	if res.ActionChecks != "" {
		upd["action_checks"] = res.ActionChecks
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

	// 未配置 AI 服务商同样是「没跑」（对齐 OpsMini NoModel）：事件回 open，
	// 提示先配置服务商；不进熔断计数（updateBreaker 下方按 noRunner 处理）。
	if res.NoModel {
		verifyState = "no-model"
		status = IncidentOpen
		res.Summary = "已感知到该异常，但尚未配置 AI 服务商，无法自主分析与处置。\n\n" +
			"请先在「AI 中心 → AI 服务商」配置默认服务商与模型；也可在事件详情里执行人工处置。"
		delete(upd, "error")
	}

	// 事后验证最终失败：事件判 failed 并回滚可逆动作（NoAutoRollback 跳过）。
	if verifyFailed && runErr == nil && !res.Suspended {
		verifyState = "verify_failed"
		status = IncidentFailed
		if !req.NoAutoRollback {
			e.rollbackReversibleActions(inc, res.SessionID)
		}
	}

	incUpd := map[string]any{
		"status":       status,
		"session_id":   res.SessionID,
		"summary":      res.Summary,
		"verify_state": verifyState,
		"updated_at":   time.Now(),
	}
	if res.ReportRel != "" {
		incUpd["report_rel"] = res.ReportRel
	}
	// 验证留痕进事件摘要尾部，让详情页无需查运行记录就能看到断言结论。
	if res.ActionChecks != "" {
		incUpd["action_checks"] = res.ActionChecks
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
	// NoModel（未配置服务商）与 NoRunner（未接入 Runner）一样是环境未就绪，
	// 不算策略失败，重置熔断计数。
	e.updateBreaker(p, status, res.NoRunner || res.NoModel)
	if e.Notify != nil {
		text := fmt.Sprintf("【%s】%s — %s", strings.ToUpper(inc.Severity), inc.Title, req.Mode)
		if res.Summary != "" {
			text += "\n" + truncateText(res.Summary, 400)
		}
		if verifyFailed {
			text += "\n⚠ 验证未通过（已重试 1 次），需人工确认"
		}
		if runErr != nil {
			text += "\n执行失败：" + runErr.Error()
		}
		e.Notify(inc, text)
	}
}

// saveSuspension 落库挂起现场（同 approvalID 覆盖旧值）。
func (e *Engine) saveSuspension(approvalID, incidentID string, runID uint, state string) {
	if e == nil || e.DB == nil || approvalID == "" || state == "" {
		return
	}
	row := Suspension{
		ApprovalID: approvalID, IncidentID: incidentID, RunID: runID,
		StateJSON: state, CreatedAt: time.Now(),
	}
	if err := e.DB.Save(&row).Error; err != nil {
		slog.Warn("eventcenter: save suspension failed", "approval", approvalID, "error", err)
	}
}

// truncateText 按字符数截断文本（中文安全），超长加省略号。
func truncateText(s string, max int) string {
	runes := []rune(s)
	if max <= 0 || len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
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
	readTools := jsonToolList("sys_overview", "list_processes", "list_ports", "list_services", "list_disks", "dir_usage", "read_file", "search_logs", "list_network")
	return []TriggerPolicy{
		{
			Name: "webshell-respond", Enabled: true, Family: "webshell",
			MinSeverity: SeverityHigh, Mode: ModeAssist,
			CooldownSec: 3600, MaxWrites: 4, MaxSteps: 12, MaxSeconds: 300, MaxTokens: 150000,
			AllowTools:  jsonToolList("sys_overview", "list_processes", "list_ports", "list_services", "list_disks", "dir_usage", "read_file", "search_logs", "list_network", "quarantine_file", "restore_quarantine", "freeze_process", "block_ip", "snapshot_path", "restore_snapshot"),
			AutoTools:   `["quarantine_file","freeze_process","block_ip"]`,
			DenyTools:   `["exec_command","delete_path"]`,
			Verify:      `[{"type":"no_new_signal","family":"webshell","window":"30m"}]`,
			Notify:      "panel",
			Description: "疑似 WebShell：先取证，再隔离文件、冻结进程、临时封禁来源 IP（均可还原）",
			Prompt: "事件「{title}」已由采集器确认，请按 playbook 处置：\n" +
				"1) 先只读取证：文件内容与哈希、属主、派生进程链路、相关访问日志；\n" +
				"2) 判断是否为 webshell 或误报，说明依据；\n" +
				"3) 若是：quarantine_file 隔离文件（不要删除）、freeze_process 冻结可疑进程（不要 kill）、block_ip 临时封禁来源 IP；\n" +
				"4) 明确列出后续需要人工完成的深处置项；\n" +
				"5) 不要执行通用命令，不要修改任何配置。",
		},
		{
			Name: "auth-anomaly", Enabled: true, Family: familyAuthAnomaly,
			MinSeverity: SeverityHigh, Mode: ModeAssist,
			CooldownSec: 1800, MaxWrites: 2, MaxSteps: 10, MaxSeconds: 240, MaxTokens: 120000,
			AllowTools:  jsonToolList("sys_overview", "list_processes", "list_ports", "list_services", "list_disks", "dir_usage", "read_file", "search_logs", "list_network", "block_ip"),
			AutoTools:   `["block_ip"]`,
			DenyTools:   `["exec_command","write_file","delete_path","modify_sshd"]`,
			Verify:      `[{"type":"no_new_signal","family":"auth.anomaly","window":"15m"}]`,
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
			CooldownSec: 1800, MaxWrites: 3, MaxSteps: 10, MaxSeconds: 240, MaxTokens: 120000,
			AllowTools:  jsonToolList("sys_overview", "list_processes", "list_ports", "list_services", "list_disks", "dir_usage", "read_file", "search_logs", "list_network", "freeze_process"),
			DenyTools:   `["exec_command","delete_path"]`,
			Verify:      `[{"type":"process_absent","pattern":"minerd"}]`,
			Notify:      "panel",
			Description: "可疑进程（挖矿/反弹 shell/web 用户派生 shell）：冻结而非杀",
			Prompt: "事件「{title}」已确认，请处置：\n1) 只读取证进程 cmdline、父子链、打开的文件、网络连接；\n" +
				"2) 判断是否恶意，说明依据；\n3) 若确认恶意：freeze_process 冻结（不要 kill）；\n" +
				"4) 列出需人工确认的清理与持久化排查项。",
		},
		{
			Name: "net-anomaly", Enabled: false, Family: "net.anomaly",
			MinSeverity: SeverityHigh, Mode: ModeShadow,
			CooldownSec: 1800, MaxWrites: 1, MaxSteps: 8, MaxSeconds: 180, MaxTokens: 80000,
			AllowTools: readTools, DenyTools: `["exec_command"]`,
			Notify:      "panel",
			Description: "异常外联（默认关闭）：仅观察",
			Prompt:      "事件「{title}」：请只读排查该外联的发起进程、目标与是否为已知业务，不要做任何写操作。",
		},
		{
			Name: "log-growth", Enabled: true, Family: familyLogGrowth,
			MinSeverity: SeverityHigh, Mode: ModeShadow,
			CooldownSec: 1800, MaxWrites: 1, MaxSteps: 8, MaxSeconds: 180, MaxTokens: 80000,
			AllowTools:  jsonToolList("sys_overview", "list_processes", "list_ports", "list_services", "list_disks", "dir_usage", "read_file", "search_logs", "list_network", "truncate_log"),
			AutoTools:   `["truncate_log"]`,
			DenyTools:   `["exec_command","delete_path"]`,
			Verify:      `[{"type":"disk_usage_lt","path":"/var","value":85}]`,
			Notify:      "panel",
			Description: "日志暴涨（影子模式）：找出持有进程与原因，只记录打算怎么做",
			Prompt: "事件「{title}」：请只读排查是哪个进程在写、写了什么模板、是否日志轮转失效；" +
				"给出处置建议（轮转/截断/重启应用），影子模式下不要执行任何写操作。",
		},
		{
			// 可疑变更：只分析、不动手（引擎对 family=change 硬降级 shadow）。
			// 这条策略存在的意义就是「让自主 Agent 有意义」：规则复核判可疑后
			// 事件以 high 进入这里，Agent 做取证与判断，回滚由人执行。
			Name: "change-review", Enabled: true, Family: FamilyChange,
			MinSeverity: SeverityHigh, Mode: ModeShadow,
			// 12 步而不是 8：实测 8 步会被「取证」吃光（读 diff、查登录、看
			// authorized_keys、查 cron、看端口），模型来不及给结论就只能输出
			// 「已达最大步数」。成本由 CooldownSec 控制（同一条链 10 分钟内只
			// 分析一次），不靠砍步数。OpsMini 同款结论。
			CooldownSec: 600, MaxWrites: 0, MaxSteps: 12, MaxSeconds: 240, MaxTokens: 100000,
			AllowTools:  readTools,
			DenyTools:   `["exec_command","write_file","delete_path","modify_sshd","service_control","kill_process","firewall_rule"]`,
			Notify:      "panel",
			Description: "可疑变更：判断这次修改是否恶意，给出回滚或放行建议（只读）",
			Prompt: "主机上发生了一次被规则判为可疑的配置变更，事件「{title}」。请做深度分析，不要修改任何东西。\n" +
				"预算很紧（约 12 步），请按优先级取证，**不要逐个文件通读**：\n" +
				"1) 先看这次变更本身：改了什么、语义上是否危险；\n" +
				"2) 再核对操作者：近期登录日志（谁、从哪里、是否内网）、该账号是否常用；\n" +
				"3) 只在必要时补查持久化位置（authorized_keys / cron / systemd）；\n" +
				"4) 判断这是孤立运维操作，还是攻击链的一环（参考同期事件）。\n" +
				"结论格式：【判定】正常运维 / 需人工确认 / 高度可疑；【依据】不超过 5 条；【建议】放行 / 建议回滚某个具体对象（由人执行）。",
		},
		{
			Name: "security-response", Enabled: true, Family: FamilySecurity,
			MinSeverity: SeverityHigh, Mode: ModeAssist,
			CooldownSec: 1800, MaxWrites: 2, MaxSteps: 10, MaxSeconds: 300, MaxTokens: 120000,
			AllowTools:  jsonToolList("sys_overview", "list_processes", "list_ports", "list_services", "list_disks", "dir_usage", "read_file", "search_logs", "list_network", "quarantine_file", "snapshot_path"),
			AutoTools:   `["quarantine_file"]`,
			DenyTools:   `["exec_command","delete_path","modify_sshd","firewall_rule"]`,
			Notify:      "panel",
			Description: "文件完整性变更或主机威胁被发现时，先取证再隔离",
			Prompt: "主机安全模块发现：{title}。请先核实这条发现是否真实（读文件、看进程、查日志），不要假设它一定是攻击。\n" +
				"确认为恶意的，用 quarantine_file 隔离相关文件并说明理由；只是正常运维改动的，说明判断依据即可，不要处置。\n" +
				"最后给出结论：这是攻击、误报，还是无法判断。",
		},
	}
}

// jsonToolList marshals tool names into a JSON array string.
func jsonToolList(names ...string) string {
	b, err := json.Marshal(names)
	if err != nil {
		return "[]"
	}
	return string(b)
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
