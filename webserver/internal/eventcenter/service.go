package eventcenter

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

// Options 是事件中心服务的装配选项。
type Options struct {
	// Enabled 总开关：false 时仍提供查询 API，但不消费信号、不触发处置。
	Enabled bool
	// Learning 学习期：记录一切，不触发处置。
	Learning bool
	// Creds SSH 凭据提供者（远程处置动作用）；nil 时处置动作明确报错。
	Creds CredentialProvider
	// AgentExec Agent 主机控制通道（未配置 SSH 连接时的降级执行通道）；nil 表示不启用。
	AgentExec AgentExecProvider
}

// Service 是事件中心的聚合根：感知总线 → 事件聚合 → 策略引擎 → 处置动作。
type Service struct {
	db     *gorm.DB
	webDB  *gorm.DB // 读 sa_ai_approvals（审批留痕镜像）用
	opts   Options
	Bus    *Bus
	Agg    *Aggregator
	Engine *Engine
	Camp   *Campaigner
	Exec   *SSHExecutor

	// Retention 数据保留策略（启动时从配置表加载）。
	Retention RetentionPolicy

	mu     sync.Mutex
	paused bool

	// alertWatermark 上次已消费的 alerts.id（资源告警 → metric 信号）。
	alertWatermark uint
	// scanWatermark 上次已消费的 sec_agent_scans.id（Agent 威胁扫描 → security 信号）。
	// scanWatermarkInit 标记水位是否已初始化：首次轮询时锚定当前最大 id，
	// 只消费此后新上报的扫描结果（历史扫描在安全中心页可查，不重复进事件管线）。
	scanWatermark     uint
	scanWatermarkInit bool
	// approvalWatermark 上次已镜像的 sa_ai_approvals.create_time。
	approvalWatermark time.Time

	// nameMu / nameCache / nameCacheAt 主机名缓存（信号与事件冗余主机名用）。
	nameMu      sync.Mutex
	nameCache   map[string]string
	nameCacheAt map[string]time.Time

	// changeSink 变更信号订阅者（把变更事实转给变更模块落库）。
	//
	// 用回调而不是让变更模块自己读 ec_signal_queue：drainQueue 读完即删，
	// 两个消费者同时读同一张队列表必然互相抢数据（先读到的删掉，后读到的看不到）。
	// 回调保证一条信号只被读一次，再分发给两个下游。
	changeSink ChangeSink

	// k8sSource 是 Kubernetes Warning 事件的只读来源；为 nil 时该轮询不启动。
	k8sSource K8sEventSource
}

// ChangeReviewResult 是变更模块规则复核的精简结果（供事件中心决定是否升级信号）。
type ChangeReviewResult struct {
	Verdict string
	Score   float64
	Reasons []string
}

// ChangeSink 是变更信号的订阅函数：把变更事实落库并返回规则复核结论。
//
// 复核只在变更模块做一次（change/review.go），事件中心直接复用该结论决定
// 是否把信号升为 high——避免两套复核引擎给出互相矛盾的判定。
type ChangeSink func(row PerceptionQueueRow, evidence string) ChangeReviewResult

// SetChangeSink 挂载变更信号订阅者（在启动前调用）。
//
// 参数 Parameters:
//   - sink (ChangeSink): 订阅函数。
func (s *Service) SetChangeSink(sink ChangeSink) {
	s.changeSink = sink
}

// New 构建事件中心服务并接好内部管线。
//
// 参数 Parameters:
//   - db (*gorm.DB): 监控库会话（ec_* 表与 alerts 表）。
//   - webDB (*gorm.DB): 权限库会话（读 sa_ai_approvals）；可为 nil（跳过镜像）。
//   - opts (Options): 装配选项。
//
// 返回 Returns:
//   - svc (*Service): 事件中心服务。
func New(db, webDB *gorm.DB, opts Options) *Service {
	// Retention 先用默认值：持久化的保留策略在 SyncEngineSettings 里加载
	//（New 发生在 Migrate 之前，此时 ec_settings 表还不存在，不能查库）。
	svc := &Service{db: db, webDB: webDB, opts: opts, Retention: DefaultRetention()}
	svc.Bus = NewBus(db, 30*time.Minute)
	svc.Agg = NewAggregator(db, 10*time.Minute)
	svc.Engine = NewEngine(db)
	svc.Engine.Learning = opts.Learning
	svc.Camp = NewCampaigner(db)
	if opts.Creds != nil || opts.AgentExec != nil {
		svc.Exec = NewSSHExecutor(opts.Creds)
		if opts.AgentExec != nil {
			svc.Exec.SetAgentExec(opts.AgentExec)
		}
		svc.Engine.Exec = svc.Exec
	}

	// 管线接线：bus → 聚合 → （引擎 + 攻击链）。
	svc.Engine.Paused = svc.Paused
	svc.Bus.Subscribe(func(s Signal) {
		inc, _ := svc.Agg.Add(s)
		if inc.ID != "" {
			svc.Camp.Attach(inc)
		}
	})
	svc.Agg.OnIncident(func(inc Incident, _ Signal) {
		svc.Engine.OnIncident(inc, incSignalsSummary(inc))
	})

	// 启动时回溯一天的告警与审批做增量水位（重启不漏、也不重复导入）。
	svc.alertWatermark = 0
	svc.scanWatermark = 0
	svc.approvalWatermark = time.Now().Add(-24 * time.Hour)
	svc.nameCache = map[string]string{}
	svc.nameCacheAt = map[string]time.Time{}
	return svc
}

// DB 暴露监控库会话（控制器查 agents 下拉用）。
func (s *Service) DB() *gorm.DB { return s.db }

// SetRetention 更新并持久化保留策略（立即生效）。
func (s *Service) SetRetention(p RetentionPolicy) error {
	p.normalize()
	s.Retention = p
	return saveRetention(s.db, p)
}

// incSignalsSummary 给引擎一个最小信号占位（引擎内部会重新读关联信号）。
func incSignalsSummary(inc Incident) Signal {
	return Signal{ID: inc.ID, AgentID: inc.AgentID, Family: inc.Family, Subject: inc.Subject}
}

// Publish 把一条信号投递进管线（供 ingest 接口与内部数据源调用）。
func (s *Service) Publish(sig Signal) {
	if s == nil || !s.opts.Enabled {
		return
	}
	s.Bus.Publish(normalizeSignal(sig, time.Now()))
}

// ManualRunner 是默认处置 Runner：记录意图并把事件交给人。
// 策略匹配、冷却、预算校验都在引擎里完成，这里只是诚实地报告「没跑自动处置」。
type ManualRunner struct{}

// RunIncident 实现 Runner：返回 NoRunner，让引擎把事件标回待处置。
func (ManualRunner) RunIncident(_ context.Context, req RunRequest) (RunResult, error) {
	return RunResult{
		NoRunner: true,
		Summary: fmt.Sprintf("策略「%s」已匹配（模式 %s）。自主处置 Runner 未接入，等待人工处置。",
			req.Policy.Name, req.Mode),
		Steps: 0, Tools: 0, Writes: 0,
	}, nil
}

// SetRunner 替换处置 Runner（将来的 AI Agent 从这里接入）。
func (s *Service) SetRunner(r Runner) { s.Engine.Runner = r }

// Pause 设置全局急停：暂停后所有处置动作（含人工执行）一律拒绝。
func (s *Service) Pause(on bool) {
	s.mu.Lock()
	s.paused = on
	s.mu.Unlock()
}

// Paused 报告急停状态。
func (s *Service) Paused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paused
}

// Learning 报告是否处于学习期。
func (s *Service) Learning() bool { return s.opts.Learning }

// Enabled 报告总开关。
func (s *Service) Enabled() bool { return s.opts.Enabled }

// Run 启动后台循环：信号总线、保留清理、告警/审批信号源、封禁到期巡检。
//
// 参数 Parameters:
//   - ctx (context.Context): 上层生命周期；取消后所有协程退出。
func (s *Service) Run(ctx context.Context) {
	if s.opts.Enabled {
		// 只在没有任何 Runner 时才落默认值：装配层（app.setupEventCenter →
		// SetRunner）在 Run 之前已挂上自主处置 Runner，这里覆盖会把 AI Runner
		// 清回 ManualRunner，策略触发永远得到「Runner 未接入」（已修复的启动
		// 顺序 bug）。
		if s.Engine.Runner == nil {
			s.Engine.Runner = ManualRunner{}
		}
		if err := s.Engine.SeedDefaults(); err != nil {
			slog.Warn("eventcenter: seed default policies failed", "error", err)
		}
		go s.Bus.Run(ctx)
		s.startRetention(ctx)
		// 感知队列拉干：monitor-agent 上报的变更/登录信号经 Collector 落
		// ec_signal_queue，这里读后删除并送入 Bus 管线（去重 → 聚合 → 策略）。
		s.startQueueDrain(ctx)
	}
	go s.pollSources(ctx)
	if s.k8sSource != nil {
		go s.pollK8sEvents(ctx)
	}
	go s.sweepBlocks(ctx)
	go s.sweepSuspensions(ctx)
	go s.reviewShadowLoop(ctx)
}

// sweepSuspensions 周期清扫挂起事件：审批记录被拒绝/过期的 awaiting_approval
// 事件转入 skipped（对齐 OpsMini 的 2 分钟审批过期清扫）。人工处置出口不受影响：
// 已批准或仍在等待的挂起保持原状，由人在事件详情里处置闭环。
func (s *Service) sweepSuspensions(ctx context.Context) {
	t := time.NewTicker(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sweepSuspensionsOnce()
		}
	}
}

// sweepSuspensionsOnce 执行一轮挂起清扫。
func (s *Service) sweepSuspensionsOnce() {
	if s.webDB == nil {
		return
	}
	var incs []Incident
	if err := s.db.Where("status = ? AND approval_id <> ''", IncidentAwaitingApproval).
		Limit(100).Find(&incs).Error; err != nil {
		return
	}
	for _, inc := range incs {
		var status string
		if err := s.webDB.Table("sa_ai_approvals").Select("status").
			Where("id = ?", inc.ApprovalID).Scan(&status).Error; err != nil || status == "" {
			continue
		}
		if status != "rejected" && status != "expired" {
			continue
		}
		now := time.Now()
		s.db.Model(&Incident{}).Where("id = ? AND status = ?", inc.ID, IncidentAwaitingApproval).
			Updates(map[string]any{
				"status":     IncidentSkipped,
				"summary":    inc.Summary + "\n\n审批记录已" + statusTextCN(status) + "，本次自主处置跳过；请在事件详情里人工处置。",
				"updated_at": now,
			})
		s.db.Model(&Run{}).Where("incident_id = ? AND status = 'suspended'", inc.ID).
			Update("status", "skipped")
		s.db.Where("approval_id = ?", inc.ApprovalID).Delete(&Suspension{})
	}
}

// statusTextCN 审批终态的中文描述（清扫摘要用）。
func statusTextCN(status string) string {
	switch status {
	case "rejected":
		return "拒绝"
	default:
		return "过期"
	}
}

// reviewShadowLoop 影子复核的 30 分钟周期循环（对齐 OpsMini）。
func (s *Service) reviewShadowLoop(ctx context.Context) {
	t := time.NewTicker(30 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.runShadowReview()
		}
	}
}

// pollSources 周期性把中心已有数据接进事件管线：
// 资源告警（alerts）→ metric 信号；Agent 安全扫描结果（sec_agent_scans）→
// security 信号；AI 工具审批（sa_ai_approvals）→ 动作审计镜像。
//
// 轮询节奏 15s（对齐告警评估周期 60s 的 1/4，把「告警落库 → 进事件管线」的
// 额外延迟从平均 30s 压到平均 7.5s）：这些查询都是带水位的小增量读，频率
// 提高不构成负担。
func (s *Service) pollSources(ctx context.Context) {
	t := time.NewTicker(sourcePollInterval)
	defer t.Stop()
	first := time.After(sourcePollFirstDelay)
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
			s.pollAlerts()
			s.pollAgentScans()
			s.mirrorApprovals()
		case <-t.C:
			s.pollAlerts()
			s.pollAgentScans()
			s.mirrorApprovals()
		}
	}
}

// pollAlerts 把新增的资源告警转成 metric 信号。
//
// 水位是 alerts.id：告警表只追加（同一去重键再次触发是新行），按 id 增量读取
// 不会漏也不会重。恢复（state=ok）不产生信号——事件中心关心「出事」，恢复
// 由原告警中心展示。
func (s *Service) pollAlerts() {
	type alertRow struct {
		ID           uint
		AgentID      string
		TargetID     string
		DedupKey     string
		State        string
		Level        string
		MetricKey    string
		CurrentValue float64
		FirstFiredAt time.Time
		DetailsJSON  string
	}
	var rows []alertRow
	q := s.db.Table("alerts").Select("id, agent_id, target_id, dedup_key, state, level, metric_key, current_value, first_fired_at, details_json").
		Where("id > ? AND state <> 'ok'", s.alertWatermark).Order("id ASC").Limit(100)
	if err := q.Scan(&rows).Error; err != nil {
		return
	}
	for _, r := range rows {
		if r.ID > s.alertWatermark {
			s.alertWatermark = r.ID
		}
		if r.AgentID == "" {
			continue
		}
		subject := r.MetricKey
		if subject == "" {
			subject = r.DedupKey
		}
		if r.TargetID != "" {
			subject = subject + " (" + r.TargetID + ")"
		}
		sev := SeverityMedium
		if r.Level == "critical" || r.State == "critical" {
			sev = SeverityHigh
		}
		message := fmt.Sprintf("指标告警：%s 当前 %.2f（%s）", subject, r.CurrentValue, r.State)
		s.Publish(Signal{
			AgentID:     r.AgentID,
			AgentName:   s.agentNameCached(r.AgentID),
			Kind:        SignalKindMetric,
			Source:      "resourcealert",
			Subject:     subject,
			Family:      familyMetric,
			Fingerprint: "metric." + metricFingerprint(r.MetricKey, r.DedupKey),
			Severity:    sev,
			Message:     message,
			Evidence:    r.DetailsJSON,
			Tags:        "source:alert",
			ObservedAt:  r.FirstFiredAt,
		})
	}
}

// metricFingerprint 从指标键或去重键提取稳定指纹。
func metricFingerprint(metricKey, dedupKey string) string {
	key := metricKey
	if key == "" {
		if i := strings.IndexByte(dedupKey, ':'); i > 0 {
			key = dedupKey[:i]
		}
	}
	return strings.TrimPrefix(key, "metric.")
}

// 信号源轮询节奏（pollSources）：15s 一轮、启动后 3s 先跑一次。
// 这些都是带水位的小增量读，频率提高不构成负担；收益是告警/扫描结果
// 进入事件管线的延迟大幅下降（对齐 OpsMini 进程内的即时接入）。
const (
	sourcePollInterval    = 15 * time.Second
	sourcePollFirstDelay  = 3 * time.Second
	scanPollBatch         = 50
	scanSignalDedupBucket = "20060102" // 威胁信号按天分桶去重（OpsMini 同款）
)

// agentThreatPayload 是 sec_agent_scans.payload_json（kind=threat）的解析视图。
type agentThreatPayload struct {
	Findings []struct {
		Kind     string `json:"kind"`
		Name     string `json:"name"`
		Detail   string `json:"detail"`
		Severity string `json:"severity"`
	} `json:"findings"`
}

// pollAgentScans 把 Agent 威胁扫描的新发现转成 security 信号。
//
// 对齐 OpsMini：威胁扫描发现 → kind=proc / family=security、severity=high、
// 指纹 security.threat.<kind>.<name>、按天分桶去重。水位是 sec_agent_scans.id，
// 首次轮询锚定当前最大 id（历史扫描在安全中心页可查，不重复进事件管线）。
func (s *Service) pollAgentScans() {
	if !s.scanWatermarkInit {
		var maxID uint
		if err := s.db.Table("sec_agent_scans").Select("COALESCE(MAX(id),0)").Scan(&maxID).Error; err != nil {
			return
		}
		s.scanWatermark = maxID
		s.scanWatermarkInit = true
		return
	}
	type scanRow struct {
		ID          uint
		AgentID     string
		Kind        string
		PayloadJSON string
		CreatedAt   time.Time
	}
	var rows []scanRow
	q := s.db.Table("sec_agent_scans").
		Select("id, agent_id, kind, payload_json, create_time").
		Where("id > ?", s.scanWatermark).Order("id ASC").Limit(scanPollBatch)
	if err := q.Scan(&rows).Error; err != nil {
		return
	}
	for _, r := range rows {
		if r.ID > s.scanWatermark {
			s.scanWatermark = r.ID
		}
		if r.Kind != "threat" || r.AgentID == "" || strings.TrimSpace(r.PayloadJSON) == "" {
			continue
		}
		var payload agentThreatPayload
		if err := json.Unmarshal([]byte(r.PayloadJSON), &payload); err != nil {
			continue
		}
		for _, f := range payload.Findings {
			if f.Kind == "" && f.Name == "" {
				continue
			}
			// 与中心本机威胁信号同口径：critical 保持 critical，其余升 high
			//（security-response 策略 MinSeverity=high，warning 会永远匹配不上）。
			sev := SeverityHigh
			if f.Severity == "critical" {
				sev = SeverityCritical
			}
			subject := f.Name
			message := fmt.Sprintf("主机威胁：%s（%s）", f.Name, f.Kind)
			if f.Detail != "" {
				message += " " + f.Detail
			}
			day := r.CreatedAt.Format(scanSignalDedupBucket)
			s.Publish(Signal{
				AgentID:     r.AgentID,
				AgentName:   s.agentNameCached(r.AgentID),
				Kind:        SignalKindProc,
				Source:      "threat",
				Subject:     subject,
				Family:      FamilySecurity,
				Fingerprint: "security.threat." + f.Kind + "." + f.Name,
				DedupKey:    fmt.Sprintf("security.threat.%s.%s|%s|%s", f.Kind, f.Name, subject, day),
				Severity:    sev,
				Message:     message,
				Evidence:    r.PayloadJSON,
				Tags:        "source:agent-scan,scenario:host-security",
				ObservedAt:  r.CreatedAt,
			})
		}
	}
}

// mirrorApprovals 把 AI 工具审批的终态镜像进动作审计。
//
// 这是「动作审计」页与「审批留痕」页的联动：AI 助手在终端里执行过的每一条
// 命令（谁批的、批没批）在事件中心也有一条，形成统一的动作流水。
func (s *Service) mirrorApprovals() {
	if s.webDB == nil {
		return
	}
	type approvalRow struct {
		ID        string
		RunID     string
		Tool      string
		Command   string
		Summary   string
		Target    string
		Level     string
		Status    string
		Operator  string
		CreatedAt time.Time
		DecidedAt *time.Time
	}
	var rows []approvalRow
	if err := s.webDB.Table("sa_ai_approvals").
		Select("id, run_id, tool, command, summary, target, level, status, operator, create_time, decided_at").
		Where("create_time > ? AND status <> 'pending'", s.approvalWatermark).
		Order("create_time ASC").Limit(200).Scan(&rows).Error; err != nil {
		return
	}
	for _, r := range rows {
		if r.CreatedAt.After(s.approvalWatermark) {
			s.approvalWatermark = r.CreatedAt
		}
		// 幂等：按审批 ID 判重。
		var n int64
		s.db.Model(&ActionLog{}).Where("session_id = ? AND source = 'ai'", r.ID).Count(&n)
		if n > 0 {
			continue
		}
		verdict := ActionConfirm // approved：人工批准后执行
		switch r.Status {
		case "rejected", "expired":
			verdict = ActionDeny
		}
		command := r.Command
		if command == "" {
			command = r.Summary
		}
		s.db.Create(&ActionLog{
			SessionID:  r.ID,
			IncidentID: "",
			StepNo:     0,
			Tool:       r.Tool,
			Args:       command,
			Risk:       r.Level,
			Verdict:    verdict,
			Result:     r.Summary,
			Reversible: false,
			Operator:   r.Operator,
			Source:     "ai",
			CreatedAt:  r.CreatedAt,
		})
	}
}

// sweepBlocks 释放到期的临时封禁（每分钟）。
func (s *Service) sweepBlocks(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.ReleaseExpiredBlocks()
		}
	}
}

// ReleaseExpiredBlocks 释放所有到期的封禁并返回释放数量。
func (s *Service) ReleaseExpiredBlocks() int {
	var list []BlockedIP
	s.db.Where("released_at IS NULL AND expires_at < ?", time.Now()).Find(&list)
	n := 0
	for _, b := range list {
		if s.Exec != nil {
			_ = s.Exec.UnblockIP(b.AgentID, b.IP)
		}
		now := time.Now()
		s.db.Model(&BlockedIP{}).Where("id = ?", b.ID).Update("released_at", now)
		n++
	}
	if n > 0 {
		slog.Info("eventcenter: released expired IP bans", "count", n)
	}
	return n
}

// requireActive 拒绝急停状态下的处置动作。
func (s *Service) requireActive() error {
	if s.Paused() {
		return fmt.Errorf("事件中心处于急停状态（只读），已拒绝处置动作；可先恢复自主")
	}
	return nil
}

// agentName 查询主机名（信号与事件冗余字段用）。
func (s *Service) agentName(agentID string) string {
	var name string
	// agents 表由 Collector 维护，webserver 只读。
	s.db.Table("agents").Select("hostname").Where("id = ?", agentID).Scan(&name)
	return name
}

// ignore 教给反馈调节器：人工忽略 = 第一个信号是误报。
func (s *Service) recordIgnoreFeedback(incidentID, note, by string) {
	var sig Signal
	if err := s.db.Where("incident_id = ?", incidentID).Order("observed_at").First(&sig).Error; err != nil {
		return
	}
	s.db.Create(&SignalFeedback{
		SignalID: sig.ID, Fingerprint: sig.Fingerprint,
		Verdict: "false_positive", Note: note, By: by,
	})
}
