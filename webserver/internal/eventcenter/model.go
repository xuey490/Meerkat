// Package eventcenter 是从 OpsMini「事件中心」移植的信号 → 事件 → 策略 → 处置管线。
//
// 与 OpsMini 的差异（多机架构带来的）：
//   - Signal / Incident / 动作与封禁记录都带 agent 维度（AgentID + AgentName），
//     服务器详情页可以按主机过滤事件；OpsMini 是单机面板，没有这一层。
//   - 感知采集器不在本包：信号由中心已有的数据源产生（资源告警 → metric、
//     AI 工具审批 → 动作审计镜像、ingest 接口 → 任意信号）。
//   - 自主处置 Runner 先以「记录 + 等人工处置」模式运行（Runner 接口留给了
//     将来的 AI Agent 接入），策略的模式/预算/冷却语义原样保留。
package eventcenter

import (
	"time"

	"gorm.io/gorm"
)

// Signal severity levels.
const (
	SeverityInfo     = "info"
	SeverityLow      = "low"
	SeverityMedium   = "medium"
	SeverityHigh     = "high"
	SeverityCritical = "critical"
)

// SeverityRank maps a severity name to a comparable rank.
func SeverityRank(s string) int {
	switch s {
	case SeverityCritical:
		return 4
	case SeverityHigh:
		return 3
	case SeverityMedium:
		return 2
	case SeverityLow:
		return 1
	}
	return 0
}

// Signal kinds (one per collector family).
const (
	SignalKindMetric = "metric"
	SignalKindLog    = "log"
	SignalKindAuth   = "auth"
	SignalKindFile   = "file"
	SignalKindProc   = "proc"
	SignalKindNet    = "net"
	// SignalKindChange carries change-awareness records. They are facts,
	// not anomalies: always severity=info, and never allowed to trigger a write.
	SignalKindChange = "change"
	// SignalKindK8s carries Kubernetes Warning events read from registered
	// clusters. Informational only: no policy can target the k8s family, so
	// these signals aggregate into incidents but never start a handling run.
	SignalKindK8s = "k8s"
)

// FamilyChange is the trigger family of change events.
//
// Security invariant: policies are matched by exact family, and no default
// policy uses this family. Even if someone creates one, the trigger engine
// forces such incidents into shadow mode — otherwise "write a config file" would
// become a way to make the platform act, i.e. a remote trigger vector.
const FamilyChange = "change"

// FamilyK8s is the family of Kubernetes Warning event signals. It is
// deliberately absent from the engine's known families: cluster events are
// surfaced and correlated, never acted on, until Kubernetes tooling is
// designed with its own approval path.
const FamilyK8s = "k8s"

// FamilySecurity is the trigger family of host-security findings.
const FamilySecurity = "security"

// Incident lifecycle.
const (
	IncidentOpen             = "open"                // signals aggregated, no handling yet
	IncidentTriggered        = "triggered"           // a policy matched, run queued
	IncidentRunning          = "running"             // handling in progress
	IncidentResolved         = "resolved"            // verification passed (or human marked)
	IncidentIgnored          = "ignored"             // suppressed by a human
	IncidentTakenOver        = "taken_over"          // a human took over
	IncidentFailed           = "failed"              // run failed / verification failed
	IncidentUnverified       = "resolved_unverified" // actions reported success but re-check failed
	IncidentAwaitingApproval = "awaiting_approval"   // stopped at a confirm-level action
	IncidentSkipped          = "skipped"             // a human declined the pending action
)

// Trigger modes.
const (
	ModeShadow = "shadow" // investigate and record intent, never write
	ModeAssist = "assist" // read automatically, writes need approval
	ModeAuto   = "auto"   // whitelisted low-risk writes run automatically
)

// ActionLog outcomes.
const (
	ActionAllow   = "allow"
	ActionConfirm = "confirm"
	ActionDeny    = "deny"
	ActionShadow  = "shadow"
)

// Campaign lifecycle.
const (
	CampaignOpen   = "open"
	CampaignClosed = "closed"
)

// Shadow verdicts.
const (
	ShadowWouldHelp   = "would_help"
	ShadowUnnecessary = "unnecessary"
	ShadowUnknown     = "unknown"
)

// Signal is one normalized observation produced by a signal source.
//
// Fingerprint is the normalized identity of the observation ("auth.new_ip_login",
// "metric:cpu_usage") and is what dedupe and incident aggregation key on.
// Evidence holds a small JSON blob. AgentID/AgentName pin the signal to one
// monitored server so the event center can be filtered per host.
type Signal struct {
	ID          string    `gorm:"primaryKey;size:32" json:"id"`
	AgentID     string    `gorm:"column:agent_id;size:128;index" json:"agentId"`
	AgentName   string    `gorm:"column:agent_name;size:128" json:"agentName"`
	Kind        string    `gorm:"column:kind;size:16;index" json:"kind"`
	Source      string    `gorm:"column:source;size:64" json:"source"`
	Subject     string    `gorm:"column:subject;size:256;index" json:"subject"`
	Severity    string    `gorm:"column:severity;size:16;index" json:"severity"`
	Fingerprint string    `gorm:"column:fingerprint;size:128;index" json:"fingerprint"`
	Family      string    `gorm:"column:family;size:64;index" json:"family"`
	DedupKey    string    `gorm:"column:dedup_key;size:192;index" json:"dedupKey"`
	Message     string    `gorm:"column:message;size:512" json:"message"`
	Deviation   float64   `gorm:"column:deviation" json:"deviation"`
	Evidence    string    `gorm:"column:evidence;type:text" json:"evidence"`
	Tags        string    `gorm:"column:tags;size:256" json:"tags"`
	IncidentID  string    `gorm:"column:incident_id;size:32;index" json:"incidentId"`
	ObservedAt  time.Time `gorm:"column:observed_at" json:"observedAt"`
	CreatedAt   time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回信号表名。
func (Signal) TableName() string { return "ec_signals" }

// Incident is an aggregated cluster of related signals plus the handling run it
// triggered (if any).
type Incident struct {
	ID      string `gorm:"primaryKey;size:32" json:"id"`
	AgentID string `gorm:"column:agent_id;size:128;index" json:"agentId"`
	// AgentName 冗余主机名：信号产生时 agent 可能已下线，列表仍要能显示主机。
	AgentName string `gorm:"column:agent_name;size:128" json:"agentName"`
	Title     string `gorm:"column:title;size:192" json:"title"`
	Family    string `gorm:"column:family;size:64;index" json:"family"`
	Subject   string `gorm:"column:subject;size:256" json:"subject"`
	// GroupKey is the aggregation key. Signals sharing it are folded into this
	// row: a service that restarts 40 times is one incident with count=40, not
	// 40 incidents that bury everything else on the page.
	GroupKey string `gorm:"column:group_key;size:256;index" json:"groupKey"`
	// Members is a JSON array of the distinct subjects folded in (source IPs for
	// a brute-force burst, units for a restart loop). Capped in length while
	// MemberTotal keeps the true count.
	Members     string    `gorm:"column:members;type:text" json:"members"`
	MemberTotal int       `gorm:"column:member_total" json:"memberTotal"`
	Severity    string    `gorm:"column:severity;size:16;index" json:"severity"`
	Status      string    `gorm:"column:status;size:24;index" json:"status"`
	Count       int       `gorm:"column:count" json:"count"`
	FirstSeen   time.Time `gorm:"column:first_seen" json:"firstSeen"`
	LastSeen    time.Time `gorm:"column:last_seen" json:"lastSeen"`
	PolicyID    uint      `gorm:"column:policy_id" json:"policyId"`
	PolicyName  string    `gorm:"column:policy_name;size:96" json:"policyName"`
	Mode        string    `gorm:"column:mode;size:16" json:"mode"`
	SessionID   string    `gorm:"column:session_id;size:64" json:"sessionId"`
	// ReportRel 是本次处置运行的归档报告（相对 reports_dir 的路径，HTML）。
	// 空表示尚未生成过报告；前端据此显示「报告」入口（对齐 OpsMini report_rel）。
	ReportRel   string `gorm:"column:report_rel;size:256" json:"reportRel"`
	Summary     string `gorm:"column:summary;type:text" json:"summary"`
	VerifyState string `gorm:"column:verify_state;size:24" json:"verifyState"`
	// CampaignID links incidents that look like stages of the same intrusion.
	// Empty means "stands on its own" — that is the normal case.
	CampaignID string `gorm:"column:campaign_id;size:32;index" json:"campaignId"`
	// ShadowVerdict is the automated retrospective on a shadow run:
	// would_help / unnecessary / unknown. Empty until reviewed.
	ShadowVerdict string `gorm:"column:shadow_verdict;size:24" json:"shadowVerdict"`
	// ActionChecks 是最近一次运行的验证断言结果 JSON（快照，详情页直接展示）。
	ActionChecks string `gorm:"column:action_checks;type:text" json:"actionChecks"`
	// ApprovalID links to sa_ai_approvals when the run is suspended waiting
	// for a human. Empty in every other state.
	ApprovalID string     `gorm:"column:approval_id;size:128;index" json:"approvalId"`
	IgnoredBy  string     `gorm:"column:ignored_by;size:64" json:"ignoredBy"`
	IgnoreNote string     `gorm:"column:ignore_note;size:256" json:"ignoreNote"`
	CreatedAt  time.Time  `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt  time.Time  `gorm:"column:updated_at" json:"updatedAt"`
	ClosedAt   *time.Time `gorm:"column:closed_at" json:"closedAt,omitempty"`
}

// TableName 返回事件表名。
func (Incident) TableName() string { return "ec_incidents" }

// TriggerPolicy decides whether an incident wakes the handling runner, in which
// mode, with which tool subset and with which budget.
type TriggerPolicy struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"column:name;size:96;uniqueIndex" json:"name"`
	Enabled     bool   `gorm:"column:enabled" json:"enabled"`
	Family      string `gorm:"column:family;size:64" json:"family"`
	MinSeverity string `gorm:"column:min_severity;size:16" json:"minSeverity"`
	Mode        string `gorm:"column:mode;size:16" json:"mode"`
	CooldownSec int    `gorm:"column:cooldown_sec" json:"cooldownSec"`
	MaxWrites   int    `gorm:"column:max_writes" json:"maxWrites"`
	MaxSteps    int    `gorm:"column:max_steps" json:"maxSteps"`
	MaxSeconds  int    `gorm:"column:max_seconds" json:"maxSeconds"`
	// MaxTokens 是单次处置运行的 token 预算上限（0 = 用 Runner 默认值）。
	// 超出预算的运行按预算耗尽处理（skipped/failed），防止异常事件烧穿配额。
	MaxTokens  int    `gorm:"column:max_tokens" json:"maxTokens"`
	AllowTools string `gorm:"column:allow_tools;type:text" json:"allowTools"`
	DenyTools  string `gorm:"column:deny_tools;type:text" json:"denyTools"`
	AutoTools  string `gorm:"column:auto_tools;type:text" json:"autoTools"`
	Verify     string `gorm:"column:verify;type:text" json:"verify"`
	// NoAutoRollback disables the automatic undo when verification fails.
	NoAutoRollback bool   `gorm:"column:no_auto_rollback" json:"noAutoRollback"`
	Notify         string `gorm:"column:notify;size:128" json:"notify"`
	Prompt         string `gorm:"column:prompt;type:text" json:"prompt"`
	Description    string `gorm:"column:description;size:256" json:"description"`
	// ConsecutiveFailures counts runs that ended in failure back to back.
	// Reaching the breaker threshold disables the policy.
	ConsecutiveFailures int `gorm:"column:consecutive_failures" json:"consecutiveFailures"`
	// DisabledReason explains an automatic disable, so a policy that stopped by
	// itself does not look like one that was never enabled.
	DisabledReason string     `gorm:"column:disabled_reason;size:256" json:"disabledReason"`
	LastRunAt      *time.Time `gorm:"column:last_run_at" json:"lastRunAt"`
	CreatedAt      time.Time  `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt      time.Time  `gorm:"column:updated_at" json:"updatedAt"`
}

// TableName 返回策略表名。
func (TriggerPolicy) TableName() string { return "ec_policies" }

// Run records one event-triggered handling execution (AI run or human action).
type Run struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	IncidentID string `gorm:"column:incident_id;size:32;index" json:"incidentId"`
	PolicyName string `gorm:"column:policy_name;size:96" json:"policyName"`
	Mode       string `gorm:"column:mode;size:16" json:"mode"`
	Status     string `gorm:"column:status;size:16" json:"status"` // running | success | failed | skipped | suspended
	SessionID  string `gorm:"column:session_id;size:64" json:"sessionId"`
	Steps      int    `gorm:"column:steps" json:"steps"`
	Tools      int    `gorm:"column:tools" json:"tools"`
	Writes     int    `gorm:"column:writes" json:"writes"`
	// Tokens 是本次运行的 token 消耗（输入+输出合计；0 表示未统计）。
	Tokens int `gorm:"column:tokens" json:"tokens"`
	// ReportRel 是本次运行归档的报告路径（相对 reports_dir）。
	ReportRel string `gorm:"column:report_rel;size:256" json:"reportRel"`
	// Attempt counts the tries for this incident: 1 = first pass, 2 = the one
	// retry allowed after a failed verification.
	Attempt int `gorm:"column:attempt" json:"attempt"`
	// ActionChecks 是运行后验证断言的结果 JSON（空 = 未配置验证）。
	ActionChecks string     `gorm:"column:action_checks;type:text" json:"actionChecks"`
	Skipped      string     `gorm:"column:skipped;type:text" json:"skipped"`
	Summary      string     `gorm:"column:summary;type:text" json:"summary"`
	Error        string     `gorm:"column:error;size:512" json:"error"`
	Operator     string     `gorm:"column:operator;size:64" json:"operator"`
	StartedAt    time.Time  `gorm:"column:started_at" json:"startedAt"`
	FinishedAt   *time.Time `gorm:"column:finished_at" json:"finishedAt,omitempty"`
}

// TableName 返回运行记录表名。
func (Run) TableName() string { return "ec_runs" }

// ActionLog is the decision chain: every tool call the runner attempted (or a
// human executed), the policy verdict that allowed/denied it, and the result.
type ActionLog struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	IncidentID string `gorm:"column:incident_id;size:32;index" json:"incidentId"`
	AgentID    string `gorm:"column:agent_id;size:128;index" json:"agentId"`
	SessionID  string `gorm:"column:session_id;size:128;index" json:"sessionId"`
	StepNo     int    `gorm:"column:step_no" json:"stepNo"`
	Tool       string `gorm:"column:tool;size:64;index" json:"tool"`
	Args       string `gorm:"column:args;type:text" json:"args"`
	Risk       string `gorm:"column:risk;size:16" json:"risk"`
	Verdict    string `gorm:"column:verdict;size:16;index" json:"verdict"`
	Rule       string `gorm:"column:rule;size:128" json:"rule"`
	Result     string `gorm:"column:result;type:text" json:"result"`
	Reversible bool   `gorm:"column:reversible" json:"reversible"`
	Operator   string `gorm:"column:operator;size:64" json:"operator"`
	DurationMS int64  `gorm:"column:duration_ms" json:"durationMs"`
	// Source 记录动作来源：ai（AI 助手审批镜像）/ eventcenter（事件处置）/ manual。
	Source string `gorm:"column:source;size:24" json:"source"`
	// Undone 标记该可逆动作是否已被回滚（自动验证失败回滚或人工回滚）。
	Undone bool `gorm:"column:undone" json:"undone"`
	// UndoneAt 回滚时间。
	UndoneAt *time.Time `gorm:"column:undone_at" json:"undoneAt,omitempty"`
	// UndoError 最近一次回滚失败的原因；回滚成功后为空。
	UndoError string    `gorm:"column:undo_error;size:512" json:"undoError,omitempty"`
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回动作审计表名。
func (ActionLog) TableName() string { return "ec_actions" }

// Suspension 保存一次挂起运行（awaiting_approval）的续跑现场。
//
// 对齐 OpsMini aiagent 的会话持久化：运行停在需人工确认的动作处时，把
// 已有消息历史与待确认工具调用落库，人工批准/拒绝后从这里继续推理，而不是
// 重新跑一遍（重新跑会重复执行已完成的取证动作）。
type Suspension struct {
	// ApprovalID 主键：与 sa_ai_approvals.id / ec_incidents.approval_id 对应。
	ApprovalID string `gorm:"column:approval_id;primaryKey;size:128" json:"approvalId"`
	// IncidentID 所属事件。
	IncidentID string `gorm:"column:incident_id;size:32;index" json:"incidentId"`
	// RunID 所属运行记录主键。
	RunID uint `gorm:"column:run_id" json:"runId"`
	// StateJSON 续跑现场（历史消息、待确认调用索引、计数器与预算等）。
	StateJSON string    `gorm:"column:state_json;type:text" json:"stateJson"`
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回挂起现场表名。
func (Suspension) TableName() string { return "ec_suspensions" }

// QuarantineItem is a file moved out of the way instead of being deleted. The
// original path, checksum and mode are kept so it can be restored verbatim.
type QuarantineItem struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	IncidentID   string     `gorm:"column:incident_id;size:32;index" json:"incidentId"`
	AgentID      string     `gorm:"column:agent_id;size:128;index" json:"agentId"`
	OriginalPath string     `gorm:"column:original_path;size:512" json:"originalPath"`
	StoredPath   string     `gorm:"column:stored_path;size:512" json:"storedPath"`
	SHA256       string     `gorm:"column:sha256;size:64" json:"sha256"`
	Size         int64      `gorm:"column:size" json:"size"`
	Mode         uint32     `gorm:"column:mode" json:"mode"`
	Reason       string     `gorm:"column:reason;size:256" json:"reason"`
	RestoredAt   *time.Time `gorm:"column:restored_at" json:"restoredAt,omitempty"`
	CreatedAt    time.Time  `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回隔离记录表名。
func (QuarantineItem) TableName() string { return "ec_quarantines" }

// SignalFeedback records a human verdict on a signal (used to tune thresholds).
type SignalFeedback struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	SignalID    string    `gorm:"column:signal_id;size:32;index" json:"signalId"`
	Fingerprint string    `gorm:"column:fingerprint;size:128;index" json:"fingerprint"`
	Verdict     string    `gorm:"column:verdict;size:24" json:"verdict"` // false_positive | true_positive
	Note        string    `gorm:"column:note;size:256" json:"note"`
	By          string    `gorm:"column:by;size:64" json:"by"`
	CreatedAt   time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回信号反馈表名。
func (SignalFeedback) TableName() string { return "ec_feedbacks" }

// BlockedIP is a temporary firewall ban with a TTL so a wrong block heals itself.
type BlockedIP struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	AgentID    string     `gorm:"column:agent_id;size:128;index" json:"agentId"`
	IP         string     `gorm:"column:ip;size:64;index" json:"ip"`
	Reason     string     `gorm:"column:reason;size:256" json:"reason"`
	IncidentID string     `gorm:"column:incident_id;size:32;index" json:"incidentId"`
	Source     string     `gorm:"column:source;size:16" json:"source"` // agent | manual
	ExpiresAt  time.Time  `gorm:"column:expires_at;index" json:"expiresAt"`
	ReleasedAt *time.Time `gorm:"column:released_at" json:"releasedAt,omitempty"`
	CreatedAt  time.Time  `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回封禁记录表名。
func (BlockedIP) TableName() string { return "ec_blocks" }

// Campaign groups incidents that look like stages of one intrusion.
//
// The word "look like" is deliberate: this is temporal + family correlation, not
// proof. A campaign raises the priority of investigation; it never widens what
// the handling runner is allowed to do.
type Campaign struct {
	ID       string `gorm:"primaryKey;size:32" json:"id"`
	AgentID  string `gorm:"column:agent_id;size:128;index" json:"agentId"`
	Title    string `gorm:"column:title;size:192" json:"title"`
	Severity string `gorm:"column:severity;size:16;index" json:"severity"`
	Status   string `gorm:"column:status;size:16;index" json:"status"` // open | closed
	// Score is correlation confidence in 0..1; StageCount is how many distinct
	// kill-chain stages it covers, which is the part humans actually read.
	Score         float64 `gorm:"column:score" json:"score"`
	StageCount    int     `gorm:"column:stage_count" json:"stageCount"`
	IncidentCount int     `gorm:"column:incident_count" json:"incidentCount"`
	// Stages is a JSON array in kill-chain order; Subjects is a JSON array of the
	// hosts/paths/addresses that tie the chain together.
	Stages    string    `gorm:"column:stages;type:text" json:"stages"`
	Subjects  string    `gorm:"column:subjects;type:text" json:"subjects"`
	Narrative string    `gorm:"column:narrative;type:text" json:"narrative"`
	FirstSeen time.Time `gorm:"column:first_seen" json:"firstSeen"`
	LastSeen  time.Time `gorm:"column:last_seen;index" json:"lastSeen"`
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updatedAt"`
}

// TableName 返回攻击链表名。
func (Campaign) TableName() string { return "ec_campaigns" }

// Setting 是事件中心自己的小配置表（键值对）：维护窗口、每日触发上限、
// token 额度、数据保留策略等。不与 sa_system_config 的分组配置混用，
// 让模块保持自包含（OpsMini 同款做法）。
type Setting struct {
	Key       string    `gorm:"column:key;primaryKey;size:128" json:"key"`
	Value     string    `gorm:"column:value;type:text" json:"value"`
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updatedAt"`
}

// TableName 返回配置表名。
func (Setting) TableName() string { return "ec_settings" }

// Migrate 在监控库上建事件中心的表（幂等，随启动重复执行）。
//
// 参数 Parameters:
//   - db (*gorm.DB): 监控库会话。
//
// 返回 Returns:
//   - err (error): 迁移失败时返回非 nil。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(
		&Signal{},
		&Incident{},
		&TriggerPolicy{},
		&Run{},
		&ActionLog{},
		&QuarantineItem{},
		&SignalFeedback{},
		&BlockedIP{},
		&Campaign{},
		&Setting{},
		// 影子复核记录（shadow-review）。
		&ShadowReview{},
		// 挂起运行的续跑现场（审批通过/拒绝后继续执行）。
		&Suspension{},
		// 感知信号队列：与 collector 侧 state.PerceptionSignalRow 同一张表
		//（collector 写、本包拉干）。两边都做 AutoMigrate，先启动者建表。
		&PerceptionQueueRow{},
	)
}
