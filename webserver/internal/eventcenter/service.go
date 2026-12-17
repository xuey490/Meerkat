package eventcenter

import (
	"context"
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
	}

	// 管线接线：bus → 聚合 → （引擎 + 攻击链）。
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
		s.Engine.Runner = ManualRunner{}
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
	go s.sweepBlocks(ctx)
}

// pollSources 周期性把中心已有数据接进事件管线：
// 资源告警（alerts）→ metric 信号；AI 工具审批（sa_ai_approvals）→ 动作审计镜像。
func (s *Service) pollSources(ctx context.Context) {
	t := time.NewTicker(60 * time.Second)
	defer t.Stop()
	first := time.After(15 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
			s.pollAlerts()
			s.mirrorApprovals()
		case <-t.C:
			s.pollAlerts()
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
