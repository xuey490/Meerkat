package securitysvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/security"
)

// 巡检循环周期。
const (
	// fimInterval 文件完整性检查周期（小文件 SHA256，开销可忽略）。
	fimInterval = 60 * time.Second
	// threatInterval 威胁扫描周期（唯一较重的动作，仍在百毫秒量级）。
	threatInterval = 5 * time.Minute
	// overviewInterval 安全总览快照的重算周期：登录日志分析（Get-WinEvent）与
	// 防火墙规则枚举（PowerShell）是重动作，只在后台周期重算 + 管理员手动触发，
	// 页面读取永远走快照（毫秒级），不再每次进入页面现场计算。
	overviewInterval = 30 * time.Minute
	// loginWindowNote 登录统计窗口说明（与 OpsMini 相同：尾部行数而非严格 24h）。
)

// Service 是主机安全中心服务：中心本机的五模块检查、评分、后台巡检循环，
// 以及 monitor-agent 远程检查结果的入库。
type Service struct {
	// db 监控库（sec_* 表建在这里，与 agents/alerts 同库）。
	db *gorm.DB
	// panelPort 面板自身监听端口（防火墙防锁死：启用前先放行）。
	panelPort int
	// dataDir 平台数据目录（预留；检查包自身不依赖）。
	dataDir string
	// snapMu 保护 cachedOverview 的读写与重算去重。
	snapMu sync.Mutex
	// cachedOverview 安全总览快照：页面读取直接返回，重算只发生在后台周期
	// 与管理员手动触发。nil 表示尚未计算过（此时首次读取现场计算一次兜底）。
	cachedOverview *Overview
	// onSignal 事件中心信号回调（可为 nil）。
	onSignal func(SecuritySignal)
}

// emitSignal 安全地发一条信号（回调为 nil 时跳过；回调 panic 不影响巡检循环）。
func (s *Service) emitSignal(sig SecuritySignal) {
	if s.onSignal == nil {
		return
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Warn("security signal callback panicked", "recover", r)
			}
		}()
		s.onSignal(sig)
	}()
}

// SecuritySignal 是安全模块产出的一条事件信号（纯数据结构，不依赖事件中心包，
// 由装配层转换成 eventcenter.Signal 后 Publish）。字段口径与 OpsMini 的
// fim_change / threat 信号一致。
type SecuritySignal struct {
	// Kind 信号大类：file（FIM）/ proc（威胁进程等）。
	Kind string
	// Source 信号来源标识：fim / threat。
	Source string
	// Fingerprint 稳定指纹：security.fim.<path> / security.threat.<kind>.<name>。
	Fingerprint string
	// Subject 信号对象（文件路径 / 威胁名）。
	Subject string
	// Severity 等级：medium / high / critical。
	Severity string
	// Message 人类可读描述。
	Message string
	// Evidence 证据元数据 JSON（哈希 / 明细）。
	Evidence string
}

// Options 是服务装配选项。
type Options struct {
	// PanelPort 面板监听端口（防火墙写操作的防锁死放行对象）。
	PanelPort int
	// DataDir 平台数据目录。
	DataDir string
	// OnSignal 事件中心信号回调（可选）：FIM 变更与威胁新发现经它进入事件
	// 中心管线（对齐 OpsMini SecurityMonitor → sentinel 的接线）；nil 时只落
	// sec_* 表不发信号。
	OnSignal func(SecuritySignal)
}

// New 创建安全中心服务。
func New(db *gorm.DB, opts Options) *Service {
	return &Service{db: db, panelPort: opts.PanelPort, dataDir: opts.DataDir, onSignal: opts.OnSignal}
}

// Migrate 创建全部表（幂等）。
func (s *Service) Migrate() error { return Migrate(s.db) }

// firewallOptions 组装防火墙写操作的选项（防锁死放行面板端口；特权检查交给检查包）。
func (s *Service) firewallOptions() security.Options {
	return security.Options{PanelPort: s.panelPort}
}

// ---------------------------------------------------------------------------
// 基线
// ---------------------------------------------------------------------------

// RunBaseline 执行一次基线体检并落库（按 ScanID 分批）。
//
// 返回 Returns:
//   - scanID (int64): 本次扫描批次 ID。
//   - rows ([]security.ItemResult): 全部检查项结果。
//   - err (error): 检查或写库失败时返回非 nil。
func (s *Service) RunBaseline(ctx context.Context) (int64, []security.ItemResult, error) {
	scanID := time.Now().UnixNano()
	items := security.BaselineItems()
	rows := make([]security.ItemResult, 0, len(items))
	now := time.Now()
	for _, item := range items {
		result := item.Run()
		result.Key = item.Key
		result.Category = item.Category
		result.Title = item.Title
		result.Weight = item.Weight
		rows = append(rows, result)
	}
	// 逐条落库（单次 14~47 条，事务包裹）。
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, r := range rows {
			row := SecBaselineResult{
				ScanID: scanID, Category: r.Category, ItemKey: r.Key, Title: r.Title,
				Status: r.Status, Detail: r.Detail, Suggestion: r.Suggestion, Weight: r.Weight,
				CreatedAt: now,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	return scanID, rows, nil
}

// LatestBaseline 返回最新批次的基线结果。
func (s *Service) LatestBaseline(ctx context.Context) (int64, []SecBaselineResult, error) {
	var latest SecBaselineResult
	err := s.db.WithContext(ctx).Order("scan_id DESC").First(&latest).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, []SecBaselineResult{}, nil
	}
	if err != nil {
		return 0, nil, err
	}
	rows := []SecBaselineResult{}
	if err := s.db.WithContext(ctx).Where("scan_id = ?", latest.ScanID).
		Order("id ASC").Find(&rows).Error; err != nil {
		return 0, nil, err
	}
	return latest.ScanID, rows, nil
}

// baselineRowsToItemResults 把库行转换回检查结果（评分用）。
func baselineRowsToItemResults(rows []SecBaselineResult) []security.ItemResult {
	out := make([]security.ItemResult, 0, len(rows))
	for _, r := range rows {
		out = append(out, security.ItemResult{
			Key: r.ItemKey, Category: r.Category, Title: r.Title,
			Status: r.Status, Detail: r.Detail, Suggestion: r.Suggestion, Weight: r.Weight,
		})
	}
	return out
}

// ---------------------------------------------------------------------------
// 登录安全
// ---------------------------------------------------------------------------

// LoginReport 返回登录安全分析（打开页面时实时计算，不落库）。
func (s *Service) LoginReport(ctx context.Context) (security.LoginReport, error) {
	return security.AnalyzeLogins()
}

// ---------------------------------------------------------------------------
// 防火墙
// ---------------------------------------------------------------------------

// FirewallState 返回防火墙后端与规则列表。
func (s *Service) FirewallState(ctx context.Context) (security.FirewallState, error) {
	return security.GetFirewallState()
}

// AllowPort 放行端口。
func (s *Service) AllowPort(ctx context.Context, port int, proto string) error {
	return security.AllowPort(port, proto, s.firewallOptions())
}

// BlockPort 封禁端口。
func (s *Service) BlockPort(ctx context.Context, port int, proto string) error {
	return security.BlockPort(port, proto, s.firewallOptions())
}

// DeleteRule 删除端口规则。
func (s *Service) DeleteRule(ctx context.Context, port int, proto string) error {
	return security.DeleteRule(port, proto, s.firewallOptions())
}

// EnableFirewall 启用防火墙（内部先放行面板端口与远程管理端口防锁死）。
func (s *Service) EnableFirewall(ctx context.Context) error {
	return security.EnableFirewall(s.firewallOptions())
}

// DisableFirewall 停用防火墙（iptables 后端不支持）。
func (s *Service) DisableFirewall(ctx context.Context) error {
	return security.DisableFirewall(s.firewallOptions())
}

// ---------------------------------------------------------------------------
// 文件完整性（FIM）
// ---------------------------------------------------------------------------

// RunFimCheck 执行一轮 FIM 检查：与库中基线比对，落变更事件并把基线前移。
//
// 基线自动前移是有意为之：否则同一次变更每 60 秒报一次，一天 1440 条告警。
// 前移后「一次变更一条告警」，再变仍会报。
//
// 返回 Returns:
//   - changes ([]security.FimChange): 本轮发现的变更。
//   - err (error): 检查或写库失败时返回非 nil。
func (s *Service) RunFimCheck(ctx context.Context) ([]security.FimChange, error) {
	// 1. 构建当前状态。
	baselines := map[string]security.FimFile{}
	var rows []SecFimBaseline
	if err := s.db.WithContext(ctx).Where("enabled = ?", true).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		baselines[r.Path] = security.FimFile{Path: r.Path, SHA256: r.SHA256, Size: r.Size, ModTime: r.ModTime.Unix()}
	}
	current := security.CollectFim(security.DefaultFimPaths())
	// 2. 基线为空（首次启动）时静默建基线，不产生事件。
	if len(baselines) == 0 {
		if err := s.writeFimBaselines(s.db, current, true); err != nil {
			return nil, err
		}
		return []security.FimChange{}, nil
	}
	// 3. 比对。
	changes := security.DiffFim(baselines, current, time.Now())
	// 4. 落变更 + 基线前移（一次事务）。
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, c := range changes {
			row := SecFimChange{
				AgentID: "", Path: c.Path, OldSHA256: c.OldSHA256, NewSHA256: c.NewSHA256,
				Level: c.Level, Message: c.Message, CreatedAt: c.At,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return s.writeFimBaselines(tx, current, false)
	})
	if err != nil {
		return nil, err
	}
	// 信号外发（对齐 OpsMini fim_change 信号）：每处变更一条，
	// critical 文件升 high，其余 medium；按天分桶去重交给事件中心。
	for _, c := range changes {
		sev := "medium"
		if c.Level == "critical" {
			sev = "high"
		}
		evidence, _ := json.Marshal(map[string]string{
			"oldSha256": c.OldSHA256, "newSha256": c.NewSHA256, "level": c.Level,
		})
		s.emitSignal(SecuritySignal{
			Kind: "file", Source: "fim",
			Fingerprint: "security.fim." + c.Path,
			Subject:     c.Path,
			Severity:    sev,
			Message:     "关键文件完整性：" + c.Message,
			Evidence:    string(evidence),
		})
	}
	return changes, nil
}

// writeFimBaselines 全量重写 FIM 基线表。replace 为 true 时清空重建（首次/手动重建）。
// db 可传 *gorm.DB 会话或事务，供调用方在同一事务内落变更。
func (s *Service) writeFimBaselines(db *gorm.DB, current map[string]security.FimFile, replace bool) error {
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		if replace {
			if err := tx.Exec("DELETE FROM sec_fim_baselines").Error; err != nil {
				return err
			}
		}
		for path, f := range current {
			row := SecFimBaseline{Path: path, SHA256: f.SHA256, Size: f.Size, ModTime: time.Unix(f.ModTime, 0), Enabled: true, UpdatedAt: now}
			if err := tx.Where("path = ?", path).Assign(row).FirstOrCreate(&SecFimBaseline{Path: path}).Error; err != nil {
				return err
			}
		}
		// 已不在监控清单里的基线条目删除（路径配置收紧后不留幽灵行）。
		keep := map[string]bool{}
		for path := range current {
			keep[path] = true
		}
		var all []SecFimBaseline
		if err := tx.Find(&all).Error; err != nil {
			return err
		}
		for _, r := range all {
			if !keep[r.Path] {
				if err := tx.Delete(&SecFimBaseline{}, r.ID).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// RebuildFim 手动重建基线（人工确认「当前状态是对的」），清空未读变更历史不删。
func (s *Service) RebuildFim(ctx context.Context) error {
	current := security.CollectFim(security.DefaultFimPaths())
	return s.writeFimBaselines(s.db.WithContext(ctx), current, true)
}

// FimBaselines 返回基线列表。
func (s *Service) FimBaselines(ctx context.Context) ([]SecFimBaseline, error) {
	rows := []SecFimBaseline{}
	err := s.db.WithContext(ctx).Order("path ASC").Find(&rows).Error
	return rows, err
}

// FimChanges 返回最近的变更事件（倒序，limit 条）。
func (s *Service) FimChanges(ctx context.Context, limit int) ([]SecFimChange, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows := []SecFimChange{}
	err := s.db.WithContext(ctx).Order("id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// ---------------------------------------------------------------------------
// 威胁检测
// ---------------------------------------------------------------------------

// RunThreatScan 执行一轮威胁扫描并合并台账：
// 命中已有条目只更新 last_seen；本轮消失的 active 条目自动 resolved；新条目入库。
//
// 返回 Returns:
//   - findings ([]security.ThreatFinding): 本轮扫描结果。
//   - err (error): 扫描或写库失败时返回非 nil。
func (s *Service) RunThreatScan(ctx context.Context) ([]security.ThreatFinding, error) {
	findings, err := security.ScanThreats()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	seen := map[string]bool{}
	// freshFindings 收集本轮「新出现 / 重新激活」的发现：只有它们触发事件信号
	// （对齐 OpsMini：台账去重后仅新发现 onFinding），持续存在的威胁不重复刷信号。
	var freshFindings []security.ThreatFinding
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, f := range findings {
			seen[f.Kind+"|"+f.Name] = true
			var row SecThreatFinding
			err := tx.Where("kind = ? AND name = ?", f.Kind, f.Name).First(&row).Error
			if err == nil {
				updates := map[string]any{"last_seen": now, "detail": f.Detail, "severity": f.Severity}
				if row.Status != "active" {
					// 重新出现的威胁重新激活。
					updates["status"] = "active"
					updates["first_seen"] = now
					updates["resolved_at"] = nil
					freshFindings = append(freshFindings, f)
				}
				if err := tx.Model(&SecThreatFinding{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
					return err
				}
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			newRow := SecThreatFinding{
				AgentID: "", Kind: f.Kind, Name: f.Name, Detail: f.Detail, Severity: f.Severity,
				Status: "active", FirstSeen: now, LastSeen: now,
			}
			if err := tx.Create(&newRow).Error; err != nil {
				return err
			}
			freshFindings = append(freshFindings, f)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// 信号外发（对齐 OpsMini threat 信号）：新发现/重新激活才发，severity
	// critical 保持 critical，其余升 high（security-response 策略 MinSeverity=high）。
	for _, f := range freshFindings {
		sev := "high"
		if f.Severity == "critical" {
			sev = "critical"
		}
		evidence, _ := json.Marshal(map[string]string{"kind": f.Kind, "name": f.Name, "detail": f.Detail, "severity": f.Severity})
		s.emitSignal(SecuritySignal{
			Kind: "proc", Source: "threat",
			Fingerprint: "security.threat." + f.Kind + "." + f.Name,
			Subject:     f.Name,
			Severity:    sev,
			Message:     "主机威胁发现：" + f.Name + "（" + f.Kind + "） " + f.Detail,
			Evidence:    string(evidence),
		})
	}
	// 自动 resolve：逐条比对（条目量小，简单可靠）。
	var active []SecThreatFinding
	if err := s.db.WithContext(ctx).Where("status = ? AND agent_id = ''", "active").Find(&active).Error; err == nil {
		for _, r := range active {
			if !seen[r.Kind+"|"+r.Name] {
				now2 := time.Now()
				_ = s.db.Model(&SecThreatFinding{}).Where("id = ?", r.ID).
					Updates(map[string]any{"status": "resolved", "resolved_at": now2})
			}
		}
	}
	return findings, nil
}

// Threats 返回威胁台账（倒序）。
func (s *Service) Threats(ctx context.Context, onlyActive bool) ([]SecThreatFinding, error) {
	rows := []SecThreatFinding{}
	q := s.db.WithContext(ctx).Order("id DESC").Limit(200)
	if onlyActive {
		q = q.Where("status = ?", "active")
	}
	err := q.Find(&rows).Error
	return rows, err
}

// ResolveThreat 人工标记威胁已处理（只有人能把威胁标记为已解决）。
func (s *Service) ResolveThreat(ctx context.Context, id uint) error {
	now := time.Now()
	result := s.db.WithContext(ctx).Model(&SecThreatFinding{}).
		Where("id = ? AND status = ?", id, "active").
		Updates(map[string]any{"status": "resolved", "resolved_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("威胁不存在或已处理")
	}
	return nil
}

// ---------------------------------------------------------------------------
// 评分与总览
// ---------------------------------------------------------------------------

// Overview 是安全总览：总分、等级与五模块摘要。
type Overview struct {
	// Total 总分（0-100）。
	Total int `json:"total"`
	// Grade 等级：优秀 / 良好 / 一般 / 危险。
	Grade string `json:"grade"`
	// Baseline 基线模块得分（满分 40）。
	Baseline int `json:"baseline"`
	// Login 登录安全得分（满分 20）。
	Login int `json:"login"`
	// Firewall 防火墙得分（满分 15）。
	Firewall int `json:"firewall"`
	// Fim 文件完整性得分（满分 15）。
	Fim int `json:"fim"`
	// Threat 威胁检测得分（满分 10）。
	Threat int `json:"threat"`
	// Modules 各模块一句话摘要。
	Modules map[string]string `json:"modules"`
	// ScoredAt 计算时间。
	ScoredAt time.Time `json:"scoredAt"`
}

// Overview 返回安全总览快照（**瞬时返回，不做现场计算**）。
//
// 数据来源优先级：后台周期重算的快照 / 管理员手动触发的重算结果；
// 都没有（服务刚启动还没轮到重算）时才现场计算一次兜底。
// 评分时间见 ScoredAt——前端应展示它，让用户知道数据的新鲜程度。
func (s *Service) Overview(ctx context.Context) (*Overview, error) {
	s.snapMu.Lock()
	cached := s.cachedOverview
	s.snapMu.Unlock()
	if cached != nil {
		return cached, nil
	}
	// 兜底：还没算过时现场算一次并缓存（首次进入页面只有这一次是慢的）。
	return s.RefreshOverview(ctx)
}

// RefreshOverview 强制重算一次安全总览并更新快照。
//
// 流程：先重跑一次基线体检（注册表/文件读取，毫秒级）→ 汇总登录安全
// （Get-WinEvent）与防火墙状态（PowerShell）→ 计算五模块得分 → 更新快照。
// 由管理员手动触发（POST /security/overview/refresh）与后台周期调用。
//
// 参数 Parameters:
//   - ctx (context.Context): 超时与取消控制（PowerShell 调用可能需要数秒）。
//
// 返回 Returns:
//   - overview (*Overview): 重算后的总览。
//   - err (error): 任一检查或写库失败时返回非 nil（快照保持旧值）。
func (s *Service) RefreshOverview(ctx context.Context) (*Overview, error) {
	s.snapMu.Lock()
	defer s.snapMu.Unlock()
	// 重跑基线：让「立即体检」一次点击拿到全新的基线数据（成本毫秒级）。
	if _, _, err := s.RunBaseline(ctx); err != nil {
		return nil, fmt.Errorf("基线体检失败: %w", err)
	}
	overview, err := s.computeOverview(ctx)
	if err != nil {
		return nil, err
	}
	s.cachedOverview = overview
	return overview, nil
}

// computeOverview 汇总计算当前安全评分（内部实现，调用方负责快照缓存）。
//
// 评分模型（与 OpsMini 一致）：基线 40 + 登录 20 + 防火墙 15 + FIM 15 + 威胁 10，
// 单项扣到 0 为止；输入相同分数必同（可复现、可对比）。
func (s *Service) computeOverview(ctx context.Context) (*Overview, error) {
	_, baselineRows, err := s.LatestBaseline(ctx)
	if err != nil {
		return nil, err
	}
	items := baselineRowsToItemResults(baselineRows)
	got, total := security.BaselineScore(items)

	login, loginErr := s.LoginReport(ctx)
	bruteTargets := 0
	failedCount := 0
	if loginErr == nil {
		bruteTargets = len(login.BruteForce)
		failedCount = login.FailedCount
	}

	fw, fwErr := s.FirewallState(ctx)
	fwEnabled := fwErr == nil && fw.Enabled

	cutoff := time.Now().Add(-24 * time.Hour)
	var fimCount int64
	_ = s.db.WithContext(ctx).Model(&SecFimChange{}).Where("create_time > ?", cutoff).Count(&fimCount).Error

	var threats []SecThreatFinding
	_ = s.db.WithContext(ctx).Where("status = ? AND agent_id = ''", "active").Find(&threats).Error
	critical, warning, other := 0, 0, 0
	for _, t := range threats {
		switch t.Severity {
		case "critical":
			critical++
		case "warning":
			warning++
		default:
			other++
		}
	}

	score := security.ComputeScore(got, total, bruteTargets, failedCount, fwEnabled, int(fimCount), critical, warning, other)
	overview := &Overview{
		Total:    score.Total,
		Grade:    score.Grade,
		Baseline: score.Baseline,
		Login:    score.Login,
		Firewall: score.Firewall,
		Fim:      score.Fim,
		Threat:   score.Threat,
		Modules:  map[string]string{},
		ScoredAt: time.Now(),
	}
	overview.Modules["baseline"] = fmt.Sprintf("%d 项中 %d 项通过", countStatus(items, "pass"), len(items))
	if loginErr != nil {
		overview.Modules["login"] = "认证日志不可读"
	} else {
		overview.Modules["login"] = fmt.Sprintf("疑似暴破目标 %d 个，失败登录 %d 次", bruteTargets, failedCount)
	}
	if fwErr != nil {
		overview.Modules["firewall"] = "防火墙状态不可读"
	} else {
		overview.Modules["firewall"] = fmt.Sprintf("后端 %s，已 %s，规则 %d 条", fw.Backend, enabledText(fw.Enabled), len(fw.Rules))
	}
	overview.Modules["fim"] = fmt.Sprintf("24h 内关键文件变更 %d 处", fimCount)
	overview.Modules["threat"] = fmt.Sprintf("活动威胁 %d 项（严重 %d / 警告 %d）", len(threats), critical, warning)
	return overview, nil
}

// countStatus 统计某状态的检查项数量。
func countStatus(items []security.ItemResult, status string) int {
	n := 0
	for _, it := range items {
		if it.Status == status {
			n++
		}
	}
	return n
}

// enabledText 防火墙启用状态的中文描述。
func enabledText(enabled bool) string {
	if enabled {
		return "启用"
	}
	return "停用"
}

// SecurityStatusMarkdown 生成给 AI 工具 security_status 用的摘要文本。
func (s *Service) SecurityStatusMarkdown(ctx context.Context) (string, error) {
	overview, err := s.Overview(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "本机安全评分：%d / 100（%s）\n", overview.Total, overview.Grade)
	fmt.Fprintf(&b, "- 基线体检：%d / 40（%s）\n", overview.Baseline, overview.Modules["baseline"])
	fmt.Fprintf(&b, "- 登录安全：%d / 20（%s）\n", overview.Login, overview.Modules["login"])
	fmt.Fprintf(&b, "- 防火墙：%d / 15（%s）\n", overview.Firewall, overview.Modules["firewall"])
	fmt.Fprintf(&b, "- 文件完整性：%d / 15（%s）\n", overview.Fim, overview.Modules["fim"])
	fmt.Fprintf(&b, "- 威胁检测：%d / 10（%s）\n", overview.Threat, overview.Modules["threat"])
	return b.String(), nil
}

// LatestAgentScans 返回每台主机的最近一次基线扫描摘要（多机总览用）。
type AgentScanSummary struct {
	// AgentID 主机 ID。
	AgentID string `json:"agentId"`
	// Score 最近基线得分。
	Score int `json:"score"`
	// ScannedAt 扫描时间。
	ScannedAt time.Time `json:"scannedAt"`
}

// FleetAgentScan 是多机体检列表的一行：**全部纳管主机**（含从未扫描过的），
// 附最近一次基线扫描结果。未扫描主机的 Score/ScannedAt 为 nil——
// 列表若只显示已扫描主机，会出现「没有主机可勾选下发」的死锁。
type FleetAgentScan struct {
	// AgentID 主机 ID。
	AgentID string `json:"agentId"`
	// Hostname 主机名（空时回退主机 ID）。
	Hostname string `json:"hostname"`
	// IP 当前 IP。
	IP string `json:"ip"`
	// OnlineState 在线状态：online / suspect / offline。
	OnlineState string `json:"onlineState"`
	// Score 最近基线得分；nil 表示从未扫描。
	Score *int `json:"score"`
	// ScannedAt 最近扫描时间；nil 表示从未扫描。
	ScannedAt *time.Time `json:"scannedAt"`
}

// PlatformBaseline 是全平台基线汇总。
type PlatformBaseline struct {
	// AvgScore 已扫描主机基线得分平均（四舍五入）；无扫描时为 0。
	AvgScore int `json:"avgScore"`
	// Scanned 已扫描主机数。
	Scanned int `json:"scanned"`
	// Total 纳管主机总数。
	Total int `json:"total"`
}

// FleetAgentScans 返回全部纳管主机及其最近一次基线扫描结果。
//
// 以 agents 表为左表做 LATERAL 关联，保证从未扫描的主机也在列表里
// （Score/ScannedAt 为 nil），前端才能逐台下发扫描。
func (s *Service) FleetAgentScans(ctx context.Context) ([]FleetAgentScan, error) {
	rows := []FleetAgentScan{}
	err := s.db.WithContext(ctx).Raw(`
		SELECT a.id AS agent_id,
		       COALESCE(NULLIF(a.hostname, ''), a.id) AS hostname,
		       a.current_ip AS ip,
		       a.online_state AS online_state,
		       latest.score AS score,
		       latest.scanned_at AS scanned_at
		FROM agents a
		LEFT JOIN LATERAL (
			SELECT sc.score AS score, sc.create_time AS scanned_at
			FROM sec_agent_scans sc
			WHERE sc.agent_id = a.id AND sc.kind = 'baseline'
			ORDER BY sc.create_time DESC
			LIMIT 1
		) latest ON TRUE
		ORDER BY a.id`).Scan(&rows).Error
	return rows, err
}

// PlatformBaselineScore 计算全平台基线汇总：已扫描主机的平均得分与扫描覆盖数。
func (s *Service) PlatformBaselineScore(ctx context.Context) (PlatformBaseline, error) {
	rows, err := s.FleetAgentScans(ctx)
	if err != nil {
		return PlatformBaseline{}, err
	}
	out := PlatformBaseline{Total: len(rows)}
	sum := 0
	for _, r := range rows {
		if r.Score != nil {
			out.Scanned++
			sum += *r.Score
		}
	}
	if out.Scanned > 0 {
		out.AvgScore = int(math.Round(float64(sum) / float64(out.Scanned)))
	}
	return out, nil
}

// AgentBaseline 返回某主机最新一批基线明细。
//
// 数据来源：sec_agent_scans 快照（collector 直接落库的自包含 JSON），
// 解析其中的 items 数组返回——不依赖 sec_baseline_results 的逐项展开
// （远程结果不写逐项表，避免双份事实源）。
func (s *Service) AgentBaseline(ctx context.Context, agentID string) ([]SecBaselineResult, error) {
	var latest SecAgentScan
	err := s.db.WithContext(ctx).
		Where("agent_id = ? AND kind = ?", agentID, "baseline").
		Order("create_time DESC").First(&latest).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return []SecBaselineResult{}, nil
	}
	if err != nil {
		return nil, err
	}
	var payload struct {
		Items []struct {
			Key        string `json:"key"`
			Category   string `json:"category"`
			Title      string `json:"title"`
			Status     string `json:"status"`
			Detail     string `json:"detail"`
			Suggestion string `json:"suggestion"`
			Weight     int    `json:"weight"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(latest.PayloadJSON), &payload); err != nil {
		return nil, fmt.Errorf("解析主机 %s 的基线结果失败: %w", agentID, err)
	}
	rows := make([]SecBaselineResult, 0, len(payload.Items))
	for _, it := range payload.Items {
		rows = append(rows, SecBaselineResult{
			AgentID: agentID, ScanID: latest.ScanID, Category: it.Category, ItemKey: it.Key,
			Title: it.Title, Status: it.Status, Detail: it.Detail,
			Suggestion: it.Suggestion, Weight: it.Weight, CreatedAt: latest.CreatedAt,
		})
	}
	return rows, nil
}

// AgentsSecuritySummary 生成全部纳管主机的安全摘要文本（给 AI 巡检工具
// agents_security 用）：每台主机最近一次基线扫描的得分与未通过项清单。
//
// 数据来自 sec_agent_scans（Agent 回传的检查结果）；尚未执行过远程扫描时
// 返回明确提示，引导 AI 在结论里说明需要先下发扫描。
//
// 参数 Parameters:
//   - ctx (context.Context): 查询超时与取消控制。
//
// 返回 Returns:
//   - summary (string): Markdown 摘要（每台主机一段）。
//   - err (error): 查询失败时返回非 nil。
func (s *Service) AgentsSecuritySummary(ctx context.Context) (string, error) {
	fleet, err := s.FleetAgentScans(ctx)
	if err != nil {
		return "", err
	}
	platform, err := s.PlatformBaselineScore(ctx)
	if err != nil {
		return "", err
	}
	if platform.Scanned == 0 {
		return fmt.Sprintf("纳管主机共 %d 台，尚未执行远程安全扫描（安全中心 → 多机体检 → 下发扫描）。", platform.Total), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "全平台基线得分：%d / 40（已扫描 %d / %d 台）。\n", platform.AvgScore, platform.Scanned, platform.Total)
	// 每台主机的 payload 里带 items，取未通过项补充上下文。
	type agentItems struct {
		Items []struct {
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"items"`
	}
	for _, row := range fleet {
		if row.Score == nil {
			fmt.Fprintf(&b, "\n### 主机 %s（%s，%s）\n- 尚未扫描\n", row.AgentID, row.Hostname, row.OnlineState)
			continue
		}
		fmt.Fprintf(&b, "\n### 主机 %s（%s，%s）\n", row.AgentID, row.Hostname, row.OnlineState)
		fmt.Fprintf(&b, "- 最近基线得分：%d / 40（扫描于 %s）\n", *row.Score, row.ScannedAt.Format("2006-01-02 15:04"))
		var latest SecAgentScan
		err := s.db.WithContext(ctx).Where("agent_id = ? AND kind = ?", row.AgentID, "baseline").
			Order("create_time DESC").First(&latest).Error
		if err != nil {
			continue
		}
		var payload agentItems
		if json.Unmarshal([]byte(latest.PayloadJSON), &payload) != nil {
			continue
		}
		failed, warned := 0, 0
		for _, it := range payload.Items {
			switch it.Status {
			case "fail":
				failed++
			case "warn":
				warned++
			}
		}
		fmt.Fprintf(&b, "- 检查项：未通过 %d 项 / 警告 %d 项\n", failed, warned)
		shown := 0
		for _, it := range payload.Items {
			if it.Status != "fail" || shown >= 5 {
				continue
			}
			fmt.Fprintf(&b, "  - [未通过] %s\n", it.Title)
			shown++
		}
	}
	return b.String(), nil
}

// AgentSecurityMarkdown 生成单台纳管主机最近一次基线扫描摘要（security_status + agentId）。
func (s *Service) AgentSecurityMarkdown(ctx context.Context, agentID string) (string, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return "", fmt.Errorf("agentId 不能为空")
	}
	rows, err := s.AgentBaseline(ctx, agentID)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return fmt.Sprintf("主机 %s 尚未执行远程安全扫描（安全中心 → 多机体检 → 下发扫描）。", agentID), nil
	}
	failed, warned, passed := 0, 0, 0
	var b strings.Builder
	fmt.Fprintf(&b, "主机 %s 最近基线（扫描于 %s，共 %d 项）：\n",
		agentID, rows[0].CreatedAt.Format("2006-01-02 15:04"), len(rows))
	for _, it := range rows {
		switch it.Status {
		case "fail":
			failed++
		case "warn":
			warned++
		default:
			passed++
		}
	}
	fmt.Fprintf(&b, "- 通过 %d / 警告 %d / 未通过 %d\n", passed, warned, failed)
	for _, it := range rows {
		if it.Status != "fail" && it.Status != "warn" {
			continue
		}
		fmt.Fprintf(&b, "- [%s] %s", it.Status, it.Title)
		if it.Detail != "" {
			fmt.Fprintf(&b, "：%s", it.Detail)
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// ---------------------------------------------------------------------------
// 后台巡检循环
// ---------------------------------------------------------------------------

// Run 启动后台巡检循环：FIM 每 60 秒、威胁每 5 分钟、安全总览快照每 30 分钟
// 重算（并各自先跑一次，让页面首读即有快照）。ctx 取消即退出（应用生命周期管理）。
func (s *Service) Run(ctx context.Context) {
	// 首次基线不自动跑（结果落库即可由页面手动触发）；FIM/威胁/总览常驻。
	go s.loop(ctx, fimInterval, func() {
		if _, err := s.RunFimCheck(context.Background()); err != nil {
			slog.Warn("FIM 检查失败", "err", err)
		}
	})
	go s.loop(ctx, threatInterval, func() {
		if _, err := s.RunThreatScan(context.Background()); err != nil {
			slog.Warn("威胁扫描失败", "err", err)
		}
	})
	go s.loop(ctx, overviewInterval, func() {
		// 后台重算用独立超时，不与生命周期 ctx 绑定单次耗时。
		refreshCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := s.RefreshOverview(refreshCtx); err != nil {
			slog.Warn("安全总览快照重算失败", "err", err)
		}
	})
}

// loop 是单个巡检循环：启动先跑一次，之后按周期执行，ctx 取消即退出。
func (s *Service) loop(ctx context.Context, interval time.Duration, task func()) {
	task()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			task()
		}
	}
}
