package change

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

// Options 是变更服务的构造参数。
type Options struct {
	// DataDir 数据目录（快照落在 <DataDir>/change/snapshots）。
	DataDir string
	// DiffQuotaBytes 差异正文总配额，0 表示不限。
	DiffQuotaBytes int64
	// Incidents 高危事件计数器（可为 nil）。
	Incidents IncidentCounter
	// Metrics 指标来源（可为 nil，此时窗口对比返回 insufficient）。
	Metrics MetricSource
	// IncidentFinder 按对象反查事件中心事件 ID（可为 nil）。
	IncidentFinder IncidentLookup
	// MaintenanceInterval 后台维护间隔（清理超期数据）。
	MaintenanceInterval time.Duration
	// RestoreRemote 远端回滚执行器（由 app 层经 Collector 下发 Agent 执行）；
	// 为 nil 时回退为本地文件系统写回（仅适用于中心与 Agent 同机部署/测试）。
	RestoreRemote func(spec RestoreSpec, event ChangeEvent, snapshot ChangeSnapshot) (RestoreResult, error)
	// Logger 日志器。
	Logger *slog.Logger
}

// Service 是变更模块的编排入口。
type Service struct {
	// store 事实层存储。
	store *Store
	// reviewer 规则复核器。
	reviewer *Reviewer
	// snapshots 快照管理器。
	snapshots *Snapshots
	// metrics 指标来源。
	metrics MetricSource
	// incidents 按对象反查事件中心事件 ID。
	incidents IncidentLookup
	// logger 日志器。
	logger *slog.Logger
	// maintenanceInterval 后台维护间隔。
	maintenanceInterval time.Duration
	// restorer 远端回滚执行器（nil 时回退本地写回）。
	restorer func(spec RestoreSpec, event ChangeEvent, snapshot ChangeSnapshot) (RestoreResult, error)
	// cancel 后台循环取消函数。
	cancel context.CancelFunc
	// wg 后台循环等待组。
	wg sync.WaitGroup
}

// New 创建变更服务。
//
// 参数 Parameters:
//   - db (*gorm.DB): 监控库连接。
//   - opts (Options): 构造参数。
//
// 返回 Returns:
//   - service (*Service): 变更服务。
//   - err (error): 初始化失败时返回非 nil。
func New(db *gorm.DB, opts Options) (*Service, error) {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	store, err := NewStore(db, opts.DiffQuotaBytes)
	if err != nil {
		return nil, err
	}
	snapshotRoot := ""
	if opts.DataDir != "" {
		snapshotRoot = filepath.Join(opts.DataDir, "change", "snapshots")
	}
	interval := opts.MaintenanceInterval
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	return &Service{
		store:               store,
		reviewer:            NewReviewer(store, opts.Incidents),
		snapshots:           NewSnapshots(snapshotRoot),
		metrics:             opts.Metrics,
		incidents:           opts.IncidentFinder,
		logger:              logger,
		maintenanceInterval: interval,
		restorer:            opts.RestoreRemote,
	}, nil
}

// Store 返回事实层存储（供 API 层查询）。
//
// 返回 Returns:
//   - store (*Store): 存储。
func (s *Service) Store() *Store { return s.store }

// Snapshots 返回快照管理器。
//
// 返回 Returns:
//   - snapshots (*Snapshots): 快照管理器。
func (s *Service) Snapshots() *Snapshots { return s.snapshots }

// Migrate 建表并补齐链锚点。
//
// 返回 Returns:
//   - err (error): 迁移失败时返回非 nil。
func (s *Service) Migrate() error {
	return s.store.Migrate()
}

// Start 启动后台维护循环。
//
// 维护只做两件事：按保留期清理过期数据（写链锚点保链完整）、清理超期快照文件。
// 不做「自动判定」——判定是复核器的职责，且只在摄入时跑一次。
func (s *Service) Start() {
	if s == nil || s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		// 启动后先等一会儿再跑第一轮：避免与启动时的建表、首次摄入抢资源。
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.runMaintenance()
				timer.Reset(s.maintenanceInterval)
			}
		}
	}()
}

// Stop 停止后台循环。
func (s *Service) Stop() {
	if s == nil || s.cancel == nil {
		return
	}
	s.cancel()
	s.wg.Wait()
	s.cancel = nil
}

// runMaintenance 执行一轮清理。
func (s *Service) runMaintenance() {
	settings, err := s.store.LoadSettings("")
	if err != nil {
		s.logger.Warn("变更模块读取配置失败，本轮维护跳过", "error", err)
		return
	}
	removed, err := s.store.Purge(settings.MetaRetentionDays, settings.DiffRetentionDays)
	if err != nil {
		s.logger.Warn("变更数据清理失败", "error", err)
	}
	paths, err := s.store.PruneSnapshots(settings.SnapshotRetentionDays)
	if err != nil {
		s.logger.Warn("变更快照索引清理失败", "error", err)
	}
	files := s.snapshots.Prune(paths)
	if removed > 0 || files > 0 {
		s.logger.Info("变更模块维护完成", "rows_removed", removed, "snapshots_removed", files)
	}
}

// Detail 是变更详情（事件 + 差异 + 复核 + 快照可用性 + 关联）。
type Detail struct {
	// Event 事件。
	Event ChangeEvent `json:"event"`
	// Diff 差异正文。
	Diff ChangeDiff `json:"diff"`
	// Review 复核结果；未复核时为空。
	Review *ChangeReview `json:"review,omitempty"`
	// Reasons 复核理由（已解码）。
	Reasons []string `json:"reasons,omitempty"`
	// ChainStage 攻击链阶段（仅可疑变更可能非空）。
	ChainStage string `json:"chainStage,omitempty"`
	// SnapshotAvailable 是否可回滚。
	SnapshotAvailable bool `json:"snapshotAvailable"`
	// Restorable 是否允许回滚（类型 + 快照都满足）。
	Restorable bool `json:"restorable"`
	// Related 关联变更。
	Related []ScoredChange `json:"related,omitempty"`
	// IncidentID 事件中心关联事件 ID（为空表示信号尚未进入事件中心）。
	IncidentID string `json:"incidentId,omitempty"`
}

// Detail 组装变更详情。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - id (string): 事件标识。
//
// 返回 Returns:
//   - detail (Detail): 详情。
//   - err (error): 事件不存在时返回非 nil。
func (s *Service) Detail(agentID, id string) (Detail, error) {
	event, diff, err := s.store.Get(agentID, id)
	if err != nil {
		return Detail{}, err
	}
	detail := Detail{Event: event, Diff: diff}

	if review := s.store.ReviewFor(agentID, id); review != nil {
		detail.Review = review
		detail.Reasons = UnmarshalReasons(review.Reasons)
		if stage, ok := ChainStage(event.Kind, event.ObjectKey, review.Verdict); ok {
			detail.ChainStage = stage
		}
	}

	if _, ok := s.store.SnapshotFor(agentID, id); ok {
		detail.SnapshotAvailable = true
		detail.Restorable = restoreAllowedKinds[event.Kind]
	}

	detail.Related = s.store.Related(agentID, event, 30*time.Minute, 8)
	if s.incidents != nil {
		if ids := s.incidents.IncidentIDs([]ChangeEvent{event}); ids != nil {
			detail.IncidentID = ids[event.ID]
		}
	}
	return detail, nil
}

// Window 计算某条变更的前后窗口对比。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - id (string): 事件标识。
//   - before (time.Duration): 前窗口（默认 30 分钟）。
//   - after (time.Duration): 后窗口（默认 30 分钟）。
//
// 返回 Returns:
//   - result (WindowResult): 对比结果。
//   - err (error): 事件不存在时返回非 nil。
func (s *Service) Window(agentID, id string, before, after time.Duration) (WindowResult, error) {
	event, _, err := s.store.Get(agentID, id)
	if err != nil {
		return WindowResult{}, err
	}
	if before <= 0 {
		before = 10 * time.Minute
	}
	if after <= 0 {
		after = 10 * time.Minute
	}
	now := time.Now()
	result := CompareWindows(agentID, event, before, after, s.metrics, now)
	result.Signals = s.signalDelta(agentID, event.ObservedAt, before, after, now)
	if result.Verdict == "stable" && result.Signals.After > result.Signals.Before {
		result.Reasons = append(result.Reasons, "指标未见劣化，但变更后新增了信号，建议核对是否同一因果")
	}
	return result, nil
}

// signalDelta 统计变更前后窗口内的感知信号（对标 OpsMini 的同期信号）。
//
// 这是「变坏了没有」在指标之外的第二条腿：指标平稳但变更后突然冒出一批
// 信号，同样值得运维核对。只读 ec_signals，不改变任何状态。
func (s *Service) signalDelta(agentID string, t0 time.Time, before, after time.Duration, now time.Time) SignalDelta {
	delta := SignalDelta{}
	if s == nil || s.store == nil || s.store.db == nil || strings.TrimSpace(agentID) == "" {
		return delta
	}
	beforeStart := t0.Add(-before)
	var beforeN int64
	s.store.db.Table("ec_signals").
		Where("agent_id = ? AND observed_at >= ? AND observed_at < ?", agentID, beforeStart, t0).
		Count(&beforeN)
	delta.Before = int(beforeN)
	afterEnd := t0.Add(after)
	if now.Before(afterEnd) {
		afterEnd = now
	}
	if !afterEnd.After(t0) {
		return delta
	}
	type signalRow struct {
		Severity string
		Message  string
	}
	rows := make([]signalRow, 0, 16)
	s.store.db.Table("ec_signals").Select("severity, message").
		Where("agent_id = ? AND observed_at >= ? AND observed_at <= ?", agentID, t0, afterEnd).
		Order("observed_at asc").Limit(50).Find(&rows)
	delta.After = len(rows)
	for i, row := range rows {
		if i >= 5 {
			break
		}
		delta.Items = append(delta.Items, row.Severity+" · "+clipRunes(row.Message, 60))
	}
	return delta
}

// clipRunes 按字符数截断，避免中文被切半。
func clipRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// Restore 执行回滚。
//
// 参数 Parameters:
//   - spec (RestoreSpec): 回滚请求。
//
// 返回 Returns:
//   - result (RestoreResult): 回滚结果。
//   - err (error): 拒绝或失败时返回非 nil。
func (s *Service) Restore(spec RestoreSpec) (RestoreResult, error) {
	event, _, err := s.store.Get(spec.AgentID, spec.ChangeID)
	if err != nil {
		return RestoreResult{}, err
	}
	if spec.Confirm != restoreConfirmText {
		return RestoreResult{}, fmt.Errorf("回滚需要二次确认：请传入 confirm=%q", restoreConfirmText)
	}
	if !restoreAllowedKinds[event.Kind] {
		return RestoreResult{}, fmt.Errorf("只支持回滚配置与账号类变更，当前类型为 %s", KindLabel(event.Kind))
	}
	if IsBlocked(event.ObjectKey, nil) {
		return RestoreResult{}, ErrRestoreBlocked
	}
	snapshot, ok := s.store.SnapshotFor(spec.AgentID, spec.ChangeID)
	if !ok {
		return RestoreResult{}, ErrSnapshotNotFound
	}
	if s.restorer != nil {
		return s.restorer(spec, event, snapshot)
	}
	return s.snapshots.Restore(spec, event, snapshot)
}

// SaveSnapshotFor 为一条变更保存快照（供 Agent 上传或中心本地抓取）。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - changeID (string): 事件标识。
//   - objectKey (string): 对象标识。
//   - content ([]byte): 内容。
//
// 返回 Returns:
//   - err (error): 保存失败时返回非 nil。
func (s *Service) SaveSnapshotFor(agentID, changeID, objectKey string, content []byte) error {
	snapshot, err := s.snapshots.Save(agentID, changeID, objectKey, content)
	if err != nil {
		return err
	}
	return s.store.SaveSnapshot(snapshot)
}

// Health 汇总采集健康度。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全部）。
//
// 返回 Returns:
//   - items ([]CollectHealth): 各源状态。
func (s *Service) Health(agentID string) []CollectHealth {
	return s.store.Health(agentID)
}

// IncidentState 是事件中心事件的状态摘要（列表/详情展示「等待分析/分析中/已分析」与攻击链）。
type IncidentState struct {
	// Status 事件状态。
	Status string `json:"status"`
	// Summary 结论/摘要。
	Summary string `json:"summary,omitempty"`
	// CampaignID 所属攻击链 ID。
	CampaignID string `json:"campaignId,omitempty"`
	// Mode 处置模式（shadow/assist/auto）。
	Mode string `json:"mode,omitempty"`
	// PolicyName 命中的策略名。
	PolicyName string `json:"policyName,omitempty"`
}

// CampaignInfo 是攻击链摘要（变更详情展示标题/阶段/事件数并可跳转）。
type CampaignInfo struct {
	// ID 攻击链 ID。
	ID string `json:"id"`
	// Title 标题。
	Title string `json:"title"`
	// Severity 严重级。
	Severity string `json:"severity"`
	// StageCount 覆盖阶段数。
	StageCount int `json:"stageCount"`
	// IncidentCount 事件数。
	IncidentCount int `json:"incidentCount"`
	// Stages 阶段 key 列表（initial_access/execution/persistence/c2/impact）。
	Stages []string `json:"stages,omitempty"`
}

// IncidentRef 是反查相关变更所需的事件最小信息。
type IncidentRef struct {
	// ID 事件 ID。
	ID string
	// AgentID 所属主机。
	AgentID string
	// Subject 事件对象。
	Subject string
	// Title 事件标题。
	Title string
	// Family 事件场景。
	Family string
	// FirstSeen 首次出现时间。
	FirstSeen time.Time
}

// IncidentStates 批量查询事件状态摘要。
func (s *Service) IncidentStates(incidentIDs []string) map[string]IncidentState {
	if s == nil || s.incidents == nil || len(incidentIDs) == 0 {
		return nil
	}
	return s.incidents.IncidentStates(incidentIDs)
}

// CampaignInfos 批量查询攻击链摘要。
func (s *Service) CampaignInfos(campaignIDs []string) map[string]CampaignInfo {
	if s == nil || s.incidents == nil || len(campaignIDs) == 0 {
		return nil
	}
	return s.incidents.CampaignInfos(campaignIDs)
}

// RelatedForIncident 返回与某个事件在时间上接近、内容上相关的变更（对标 OpsMini /changes/related）。
//
// 只返回关联，不是因果：前端/提示词必须按「时间上接近」表述。
func (s *Service) RelatedForIncident(incidentID string, window time.Duration) ([]ScoredChange, error) {
	if s == nil || s.incidents == nil {
		return []ScoredChange{}, nil
	}
	ref, ok := s.incidents.IncidentRef(incidentID)
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	if window <= 0 {
		window = 30 * time.Minute
	}
	anchor := ref.FirstSeen
	if anchor.IsZero() {
		anchor = time.Now()
	}
	events := s.store.ListBetween(ref.AgentID, anchor.Add(-window), anchor, 300)
	reviews := s.store.ReviewsFor(ref.AgentID, changeIDsOf(events))
	scored := make([]ScoredChange, 0, len(events))
	for _, event := range events {
		verdict := VerdictNormal
		if review, exists := reviews[event.ID]; exists {
			verdict = review.Verdict
		}
		value, reasons := scoreIncidentChange(ref, event)
		if value < 0.3 {
			continue
		}
		scored = append(scored, ScoredChange{Event: event, Score: value, Reasons: reasons})
		_ = verdict
	}
	for i := 1; i < len(scored); i++ {
		for j := i; j > 0 && lessRelated(scored[j], scored[j-1]); j-- {
			scored[j], scored[j-1] = scored[j-1], scored[j]
		}
	}
	if len(scored) > 8 {
		scored = scored[:8]
	}
	return scored, nil
}

// RelatedForIncidentBrief 返回注入事件分析证据的相关变更摘要（仅元数据，不含正文）。
func (s *Service) RelatedForIncidentBrief(incidentID string) []string {
	scored, err := s.RelatedForIncident(incidentID, 30*time.Minute)
	if err != nil || len(scored) == 0 {
		return nil
	}
	reviews := s.store.ReviewsFor("", changeIDsOf(extractEvents(scored)))
	out := make([]string, 0, len(scored))
	for _, item := range scored {
		verdict := VerdictNormal
		if review, ok := reviews[item.Event.ID]; ok {
			verdict = review.Verdict
		}
		out = append(out, item.Brief(verdict, item.Reasons))
	}
	return out
}

// extractEvents 从 ScoredChange 列表提取事件。
func extractEvents(scored []ScoredChange) []ChangeEvent {
	out := make([]ChangeEvent, 0, len(scored))
	for _, item := range scored {
		out = append(out, item.Event)
	}
	return out
}

// CampaignIDs 批量反查事件对应的攻击链 ID。
//
// 参数 Parameters:
//   - incidentIDs ([]string): 事件 ID 列表。
//
// 返回 Returns:
//   - ids (map[string]string): incident ID → campaign ID。
func (s *Service) CampaignIDs(incidentIDs []string) map[string]string {
	if s == nil || s.incidents == nil || len(incidentIDs) == 0 {
		return nil
	}
	return s.incidents.CampaignIDs(incidentIDs)
}

// IncidentIDs 批量反查变更对应的事件中心事件 ID。
//
// 参数 Parameters:
//   - events ([]ChangeEvent): 变更列表。
//
// 返回 Returns:
//   - ids (map[string]string): change 事件 ID → incident ID。
func (s *Service) IncidentIDs(events []ChangeEvent) map[string]string {
	if s == nil || s.incidents == nil || len(events) == 0 {
		return nil
	}
	return s.incidents.IncidentIDs(events)
}
