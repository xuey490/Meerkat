package app

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/change"
	"github.com/company/monitor-webserver/internal/eventcenter"
	"github.com/company/monitor-webserver/internal/monitor"
)

// changeMetricSource 把 monitor.Service 适配成 change.MetricSource。
//
// 为什么需要适配层：change 包只关心「给我一段 CPU 序列」，它不应该知道
// Telegraf 的 measurement 叫什么、计数器要不要转速率。把这些知识留在 app 层，
// 将来换存储（或加一层缓存）不需要动变更模块。
type changeMetricSource struct {
	// monitor 指标查询服务。
	monitor *monitor.Service
	// db 监控库（查逻辑核数，用于把 load1 归一化成 load_per_core）。
	db *gorm.DB
}

// Series 返回某指标在区间内的序列。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - metricKey (string): 指标标识（change 侧的命名）。
//   - from (time.Time): 起点。
//   - to (time.Time): 终点。
//
// 返回 Returns:
//   - points ([]change.WindowPoint): 序列（时间升序）。
//   - err (error): 查询失败时返回非 nil。
func (s *changeMetricSource) Series(agentID, metricKey string, from, to time.Time) ([]change.WindowPoint, error) {
	if s == nil || s.monitor == nil {
		return nil, monitor.ErrInfluxUnavailable
	}
	query, transform, ok := s.queryOf(metricKey)
	if !ok {
		// 不认识的指标返回空序列而不是错误：窗口对比里它会走「样本不足」分支，
		// 结论是 insufficient（不知道），而不是伪造一个 stable（没问题）。
		return nil, nil
	}
	query.AgentID = agentID
	query.Start = from.Format(time.RFC3339)
	query.End = to.Format(time.RFC3339)

	raw, err := s.monitor.Metrics(query)
	if err != nil {
		return nil, err
	}
	points := make([]change.WindowPoint, 0, len(raw))
	for _, point := range raw {
		value, ok := numericValue(point.Value)
		if !ok {
			continue
		}
		points = append(points, change.WindowPoint{Time: point.Time.Unix(), Value: transform(value)})
	}
	return points, nil
}

// queryOf 返回指标对应的查询描述与数值变换。
//
// 字段映射（与告警模块的口径保持一致，避免同一个指标在两处算出不同的数）：
//
//	cpu_usage    ← cpu.usage_idle        使用率 = 100 - idle
//	mem_usage    ← mem.available_percent 使用率 = 100 - available
//	load_per_core← system.load1          除以逻辑核数
//	net_recv     ← net.bytes_recv        计数器转速率
//	net_sent     ← net.bytes_sent        计数器转速率
//
// 参数 Parameters:
//   - metricKey (string): 指标标识。
//
// 返回 Returns:
//   - query (monitor.MetricQuery): 查询描述。
//   - transform (func(float64) float64): 数值变换。
//   - ok (bool): 是否认识该指标。
func (s *changeMetricSource) queryOf(metricKey string) (monitor.MetricQuery, func(float64) float64, bool) {
	identity := func(v float64) float64 { return v }
	switch metricKey {
	case "cpu_usage":
		return monitor.MetricQuery{Measurement: "cpu", Fields: []string{"usage_idle"}, Aggregate: "mean", Window: "10s"},
			func(v float64) float64 { return 100 - v }, true
	case "mem_usage":
		return monitor.MetricQuery{Measurement: "mem", Fields: []string{"available_percent"}, Aggregate: "mean", Window: "10s"},
			func(v float64) float64 { return 100 - v }, true
	case "load1":
		// 对齐 OpsMini：系统负载取原始 load1（1 分钟均值），不再按核数归一化，
		// 否则与 OpsMini 的数值口径不可直接对账。
		return monitor.MetricQuery{Measurement: "system", Fields: []string{"load1"}, Aggregate: "mean", Window: "10s"},
			identity, true
	case "net_recv":
		return monitor.MetricQuery{Measurement: "net", Fields: []string{"bytes_recv"}, Aggregate: "rate", Window: "10s"}, identity, true
	case "net_sent":
		return monitor.MetricQuery{Measurement: "net", Fields: []string{"bytes_sent"}, Aggregate: "rate", Window: "10s"}, identity, true
	}
	return monitor.MetricQuery{}, nil, false
}

// logicalCores 查询某 Agent 的逻辑核数（为空时取第一台有核数的主机）。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//
// 返回 Returns:
//   - cores (float64): 逻辑核数；查不到时返回 0。
func (s *changeMetricSource) logicalCores(agentID string) float64 {
	if s == nil || s.db == nil {
		return 0
	}
	var cores float64
	query := s.db.Table("agents").Select("COALESCE(logical_cpu_cores, 0)")
	if strings.TrimSpace(agentID) != "" {
		query = query.Where("id = ?", agentID)
	}
	_ = query.Order("logical_cpu_cores desc").Limit(1).Scan(&cores).Error
	return cores
}

// SeriesFor 返回指定 Agent 的序列（保留按 Agent 精确查询入口）。
func (s *changeMetricSource) SeriesFor(agentID, metricKey string, from, to time.Time) ([]change.WindowPoint, error) {
	return s.Series(agentID, metricKey, from, to)
}

// numericValue 把 Influx 返回的任意数值转成 float64。
//
// 参数 Parameters:
//   - raw (any): 原始值。
//
// 返回 Returns:
//   - value (float64): 数值。
//   - ok (bool): 是否可转换。
func numericValue(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint64:
		return float64(v), true
	default:
		return 0, false
	}
}

// changeIncidentCounter 统计「附近的高危事件数」（查 ec_incidents）。
//
// 直接查表而不 import eventcenter：事实层不该依赖信号层的表模型，
// 表名或字段变更只需要改这一处。
type changeIncidentCounter struct {
	// db 监控库。
	db *gorm.DB
}

// CountNearby 返回 [from, to] 内、同一 Agent 的高危（非变更类）事件数。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - from (time.Time): 起点。
//   - to (time.Time): 终点。
//
// 返回 Returns:
//   - count (int64): 事件数。
func (c *changeIncidentCounter) CountNearby(agentID string, from, to time.Time) int64 {
	if c == nil || c.db == nil || strings.TrimSpace(agentID) == "" {
		return 0
	}
	var count int64
	c.db.Table("ec_incidents").
		Where("agent_id = ?", agentID).
		// 排除变更类自身：否则「一次可疑变更」会给自己加权，形成正反馈。
		Where("family <> ?", "change").
		Where("severity IN ?", []string{"high", "critical"}).
		Where("last_seen >= ? AND first_seen <= ?", from, to).
		Count(&count)
	return count
}

// changeSinkAdapter 把事件中心的队列行转成 change.SignalInput 并摄入。
//
// 用闭包而不是让 change 包 import eventcenter：两者的依赖方向是
// 「信号层知道事实层存在」，反过来不成立。
//
// 参数 Parameters:
//   - service (*change.Service): 变更服务。
//
// 返回 Returns:
//   - sink (func(row eventcenter.PerceptionQueueRow, severity, evidence string)): 订阅函数。
func newChangeSink(service *change.Service) eventcenter.ChangeSink {
	return func(row eventcenter.PerceptionQueueRow, evidence string) eventcenter.ChangeReviewResult {
		if service == nil {
			return eventcenter.ChangeReviewResult{}
		}
		event, review, err := service.Ingest(change.SignalInput{
			AgentID:      row.AgentID,
			Kind:         row.Kind,
			Family:       row.Family,
			Fingerprint:  row.Fingerprint,
			Subject:      row.Subject,
			Message:      row.Message,
			EvidenceJSON: evidence,
			Tags:         row.Tags,
			Severity:     row.Severity,
			ObservedAt:   row.ObservedAt,
		})
		if err != nil {
			slog.Default().Warn("变更信号摄入失败",
				"agent_id", row.AgentID, "subject", row.Subject, "error", err)
			return eventcenter.ChangeReviewResult{}
		}
		if event == nil && err == nil {
			// 被忽略规则过滤：告知事件中心跳过该信号（既不落变更也不建事件）。
			return eventcenter.ChangeReviewResult{Verdict: "ignored"}
		}
		if review == nil {
			return eventcenter.ChangeReviewResult{}
		}
		return eventcenter.ChangeReviewResult{
			Verdict: review.Verdict, Score: review.Score,
			Reasons: change.UnmarshalReasons(review.Reasons),
		}
	}
}

// changeDataRoot 返回变更模块的数据根目录（快照落在 <root>/change/snapshots）。
//
// 与附件目录同级：两者都是「进程可写、需要备份、不能进版本库」的运行时数据，
// 放在同一个父目录下便于统一备份策略。附件目录配置为空时退回 "data"。
//
// 参数 Parameters:
//   - cfg (Config): 服务配置。
//
// 返回 Returns:
//   - root (string): 数据根目录。
func changeDataRoot(cfg Config) string {
	uploadDir := strings.TrimSpace(cfg.Upload.Dir)
	if uploadDir == "" {
		return "data"
	}
	parent := filepath.Dir(uploadDir)
	if parent == "." || parent == "/" || parent == "" {
		return "data"
	}
	return parent
}

// changeSettingsPusher 把中心保存的采集设置推送给在线 Agent（经 Collector 管理 API）。
//
// 链路：webserver → Collector HTTPS 管理 API（/api/v1/agents/{id}/change-settings）
// → gRPC ServerMessage.change_settings → Agent 热更新。
//
// 为什么经 Collector 而不是直接连 Agent：Agent 只接受 mTLS gRPC 长连接，
// 中心没有它的地址与证书；Collector 持有全部在线 Agent 的 stream。
type changeSettingsPusher struct {
	// adminURL Collector 管理 API 地址（cfg.Collector.AdminURL）。
	adminURL string
	// adminToken 管理 API 访问令牌（X-Collector-Token）；空串表示不带。
	adminToken string
	// client HTTP 客户端。
	client *http.Client
	// db 监控库（列 Agent 用）。
	db *gorm.DB
}

// newChangeSettingsPusher 创建下发器；adminURL 为空时返回 nil（表示未配置 Collector）。
//
// 参数 Parameters:
//   - adminURL (string): Collector 管理 API 地址。
//   - insecureTLS (bool): 是否跳过 TLS 校验（自签证书环境）。
//   - timeoutSeconds (int): 请求超时。
//   - db (*gorm.DB): 监控库。
//
// 返回 Returns:
//   - pusher (*changeSettingsPusher): 下发器；未配置时返回 nil。
func newChangeSettingsPusher(adminURL, adminToken string, insecureTLS bool, timeoutSeconds int, db *gorm.DB) *changeSettingsPusher {
	if strings.TrimSpace(adminURL) == "" {
		return nil
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	if insecureTLS {
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	}
	return &changeSettingsPusher{adminURL: strings.TrimRight(adminURL, "/"), adminToken: adminToken, client: client, db: db}
}

// pushPayload 是下发给 Collector 的 JSON 体（字段名对齐 proto 的 json tag）。
type pushPayload struct {
	Revision            int64    `json:"revision"`
	WatchDirs           []string `json:"watch_dirs"`
	ExcludeGlobs        []string `json:"exclude_globs"`
	Realtime            bool     `json:"realtime"`
	ScanIntervalSeconds int64    `json:"scan_interval_seconds"`
	MaxFileBytes        int64    `json:"max_file_bytes"`
	DisabledSources     []string `json:"disabled_sources"`
	IgnorePatterns      []string `json:"ignore_patterns"`
}

// Push 把设置下发给目标 Agent（agentID 为空时下发给全部在线 Agent）。
//
// 下发失败不阻断保存：设置已落库，Agent 会在下次保存/重连后拿到最新值；
// 这里只记录告警，不让一次网络抖动把保存接口变成 500。
//
// 参数 Parameters:
//   - agentID (string): 目标 Agent（空 = 全部）。
//   - settings (change.Settings): 采集设置。
//
// 返回 Returns:
//   - pushed (int): 成功下发的主机数。
//   - failed (int): 失败的主机数。
func (p *changeSettingsPusher) Push(agentID string, settings change.Settings) (int, int) {
	if p == nil {
		return 0, 0
	}
	// 全局设置按平台筛选目标：Linux 的目录/排除规则不能下发给 Windows 主机
	// （反之亦然），否则接收方会把不存在的路径当成全部监视清单。
	targets := p.targets(agentID, change.NormalizePlatform(settings.Platform))
	if len(targets) == 0 {
		return 0, 0
	}
	pushed, failed := 0, 0
	for _, target := range targets {
		// 忽略规则按目标主机解析（全局规则 + 该主机专属规则），不同主机可能不同。
		payload := p.buildPayload(settings, p.ignorePatterns(target))
		body, err := json.Marshal(payload)
		if err != nil {
			failed++
			continue
		}
		url := p.adminURL + "/api/v1/agents/" + url.PathEscape(target) + "/change-settings"
		req, reqErr := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		if reqErr != nil {
			failed++
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		if p.adminToken != "" {
			req.Header.Set("X-Collector-Token", p.adminToken)
		}
		resp, doErr := p.client.Do(req)
		if doErr != nil {
			failed++
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 {
			failed++
			continue
		}
		pushed++
	}
	if failed > 0 {
		slog.Warn("变更采集设置下发部分失败", "pushed", pushed, "failed", failed)
	}
	return pushed, failed
}

// targets 解析下发目标。
//
// 参数 Parameters:
//   - agentID (string): 指定 Agent（空 = 全部在线 Agent）。
//   - platform (string): 全局下发时按平台筛选（linux / windows）。
//
// 返回 Returns:
//   - ids ([]string): Agent 标识列表。
func (p *changeSettingsPusher) targets(agentID, platform string) []string {
	if strings.TrimSpace(agentID) != "" {
		return []string{strings.TrimSpace(agentID)}
	}
	if p.db == nil {
		return nil
	}
	ids := make([]string, 0, 32)
	// 只发给最近 5 分钟有心跳的 Agent：离线主机的 stream 不存在，
	// 发过去只会白等 5 秒超时。
	cutoff := time.Now().Add(-5 * time.Minute)
	// 列名是 last_heartbeat_at（agents 表由 Collector 维护，没有 last_seen_at）。
	var rows []struct {
		ID string
		OS string
	}
	if err := p.db.Table("agents").Select("id, os").Where("last_heartbeat_at >= ?", cutoff).Find(&rows).Error; err != nil {
		slog.Warn("列出在线 Agent 失败，采集设置未下发", "error", err)
		return nil
	}
	for _, row := range rows {
		if change.PlatformOfOS(row.OS) == platform {
			ids = append(ids, row.ID)
		}
	}
	return ids
}

// buildPayload 把中心设置转成下发给 Agent 的结构。
//
// 参数 Parameters:
//   - settings (change.Settings): 中心设置。
//
// 返回 Returns:
//   - payload (pushPayload): 下发体。
func (p *changeSettingsPusher) buildPayload(settings change.Settings, ignorePatterns []string) pushPayload {
	disabled := make([]string, 0, len(settings.Sources))
	for _, kind := range []string{change.KindConfig, change.KindPackage, change.KindService,
		change.KindAccount, change.KindFirewall, change.KindCron} {
		if enabled, ok := settings.Sources[kind]; ok && !enabled {
			disabled = append(disabled, kind)
		}
	}
	return pushPayload{
		Revision:            time.Now().UnixNano(),
		WatchDirs:           settings.WatchDirs,
		ExcludeGlobs:        settings.ExcludeGlobs,
		Realtime:            settings.Realtime,
		ScanIntervalSeconds: int64(settings.ScanIntervalSeconds),
		MaxFileBytes:        settings.MaxFileBytes,
		DisabledSources:     disabled,
		IgnorePatterns:      ignorePatterns,
	}
}

// ignorePatterns 查询对某主机生效的忽略规则（全局 + 该主机专属）。
func (p *changeSettingsPusher) ignorePatterns(agentID string) []string {
	if p == nil || p.db == nil {
		return nil
	}
	rows := make([]struct{ Pattern string }, 0, 8)
	if err := p.db.Table("change_ignore").Select("pattern").
		Where("agent_id = '' OR agent_id = ?", agentID).Order("id").Scan(&rows).Error; err != nil {
		return nil
	}
	out := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row.Pattern == "" {
			continue
		}
		if _, ok := seen[row.Pattern]; ok {
			continue
		}
		seen[row.Pattern] = struct{}{}
		out = append(out, row.Pattern)
	}
	return out
}

// changeIncidentFinder 按变更对象反查事件中心的事件 ID。
//
// 匹配方式：ec_signals 里 family='change' 且 subject 等于变更的 object_key。
// 不用 ID 直接关联的原因：change_events.id 由内容哈希派生（chg_xxx），
// 而 ec_signals.id 是 Agent 生成的随机 ID，两者没有共同值；
// 但二者都记录「哪个对象变了」，subject == object_key 是稳定可靠的连接点。
type changeIncidentFinder struct {
	// db 监控库。
	db *gorm.DB
}

// IncidentIDs 批量返回每条变更对应的事件 ID。
//
// 参数 Parameters:
//   - events ([]change.ChangeEvent): 变更列表。
//
// 返回 Returns:
//   - ids (map[string]string): change 事件 ID → incident ID。
func (f *changeIncidentFinder) IncidentIDs(events []change.ChangeEvent) map[string]string {
	if f == nil || f.db == nil || len(events) == 0 {
		return nil
	}
	// 按 agent 分组，每个 agent 一次查询（subject IN (...)）。
	subjectsByAgent := make(map[string][]string, 4)
	for _, event := range events {
		if event.ObjectKey == "" || event.AgentID == "" {
			continue
		}
		subjectsByAgent[event.AgentID] = append(subjectsByAgent[event.AgentID], event.ObjectKey)
	}
	type signalRow struct {
		Subject    string
		IncidentID string
	}
	lookup := make(map[string]string, len(events)) // agentID|subject → incidentID
	for agentID, subjects := range subjectsByAgent {
		rows := make([]signalRow, 0, len(subjects))
		// DISTINCT ON (subject) + ORDER BY subject, observed_at DESC：
		// 每个对象取最近一条带 incident_id 的变更信号。
		err := f.db.Raw(`SELECT DISTINCT ON (subject) subject, incident_id
			FROM ec_signals
			WHERE agent_id = ? AND family = 'change' AND incident_id <> '' AND subject IN ?
			ORDER BY subject, observed_at DESC`, agentID, subjects).Scan(&rows).Error
		if err != nil {
			continue
		}
		for _, row := range rows {
			lookup[agentID+"|"+row.Subject] = row.IncidentID
		}
	}
	ids := make(map[string]string, len(events))
	missingByAgent := make(map[string]map[string][]string, 4)
	for _, event := range events {
		if incidentID, ok := lookup[event.AgentID+"|"+event.ObjectKey]; ok {
			ids[event.ID] = incidentID
			continue
		}
		if event.ObjectKey == "" || event.AgentID == "" {
			continue
		}
		if missingByAgent[event.AgentID] == nil {
			missingByAgent[event.AgentID] = map[string][]string{}
		}
		missingByAgent[event.AgentID][event.ObjectKey] = append(missingByAgent[event.AgentID][event.ObjectKey], event.ID)
	}
	// 兜底（对齐 OpsMini）：ec_signals 会按保留期清理，变更→事件的指针随信号
	// 一起消失；但事件本身还在（ec_incidents.group_key = "change|"+object），
	// 按 agent + subject 取同对象最近一条变更事件补回，避免保留期过后列表里
	// 「分析中/已分析/攻击链」标记集体消失。
	for agentID, byObject := range missingByAgent {
		if len(byObject) == 0 {
			continue
		}
		subjects := make([]string, 0, len(byObject))
		for subject := range byObject {
			subjects = append(subjects, subject)
		}
		type incRow struct {
			ID      string
			Subject string
		}
		rows := make([]incRow, 0, len(subjects))
		if err := f.db.Table("ec_incidents").
			Select("id, subject").
			Where("agent_id = ? AND family = ? AND subject IN ?", agentID, "change", subjects).
			Order("last_seen DESC").
			Scan(&rows).Error; err != nil {
			continue
		}
		latest := make(map[string]string, len(rows))
		for _, row := range rows {
			if _, exists := latest[row.Subject]; !exists {
				latest[row.Subject] = row.ID
			}
		}
		for subject, changeIDs := range byObject {
			incidentID, ok := latest[subject]
			if !ok {
				continue
			}
			for _, changeID := range changeIDs {
				ids[changeID] = incidentID
			}
		}
	}
	return ids
}

// CampaignIDs 批量查询事件所属的攻击链（ec_incidents.campaign_id）。
//
// 参数 Parameters:
//   - incidentIDs ([]string): 事件 ID 列表。
//
// 返回 Returns:
//   - ids (map[string]string): incident ID → campaign ID（只含已并入的）。
func (f *changeIncidentFinder) CampaignIDs(incidentIDs []string) map[string]string {
	if f == nil || f.db == nil || len(incidentIDs) == 0 {
		return nil
	}
	type row struct {
		ID         string
		CampaignID string
	}
	rows := make([]row, 0, len(incidentIDs))
	if err := f.db.Table("ec_incidents").
		Select("id, campaign_id").
		Where("id IN ? AND campaign_id <> ''", incidentIDs).
		Scan(&rows).Error; err != nil {
		return nil
	}
	ids := make(map[string]string, len(rows))
	for _, r := range rows {
		ids[r.ID] = r.CampaignID
	}
	return ids
}

// IncidentStates 批量查询事件状态摘要（ec_incidents）。
func (f *changeIncidentFinder) IncidentStates(incidentIDs []string) map[string]change.IncidentState {
	out := map[string]change.IncidentState{}
	if f == nil || f.db == nil || len(incidentIDs) == 0 {
		return out
	}
	type row struct {
		ID         string
		Status     string
		Summary    string
		CampaignID string
		Mode       string
		PolicyName string
	}
	rows := make([]row, 0, len(incidentIDs))
	if err := f.db.Table("ec_incidents").
		Select("id, status, summary, campaign_id, mode, policy_name").
		Where("id IN ?", incidentIDs).Scan(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		out[r.ID] = change.IncidentState{
			Status: r.Status, Summary: r.Summary, CampaignID: r.CampaignID,
			Mode: r.Mode, PolicyName: r.PolicyName,
		}
	}
	return out
}

// CampaignInfos 批量查询攻击链摘要（ec_campaigns）。
func (f *changeIncidentFinder) CampaignInfos(campaignIDs []string) map[string]change.CampaignInfo {
	out := map[string]change.CampaignInfo{}
	if f == nil || f.db == nil || len(campaignIDs) == 0 {
		return out
	}
	type row struct {
		ID            string
		Title         string
		Severity      string
		StageCount    int
		IncidentCount int
		Stages        string
	}
	rows := make([]row, 0, len(campaignIDs))
	if err := f.db.Table("ec_campaigns").
		Select("id, title, severity, stage_count, incident_count, stages").
		Where("id IN ?", campaignIDs).Scan(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		info := change.CampaignInfo{
			ID: r.ID, Title: r.Title, Severity: r.Severity,
			StageCount: r.StageCount, IncidentCount: r.IncidentCount,
		}
		if strings.TrimSpace(r.Stages) != "" {
			var stages []string
			if err := json.Unmarshal([]byte(r.Stages), &stages); err == nil {
				info.Stages = stages
			}
		}
		out[r.ID] = info
	}
	return out
}

// IncidentRef 按 incident_id 返回事件最小信息（反查相关变更用）。
func (f *changeIncidentFinder) IncidentRef(incidentID string) (change.IncidentRef, bool) {
	if f == nil || f.db == nil || strings.TrimSpace(incidentID) == "" {
		return change.IncidentRef{}, false
	}
	var row struct {
		ID        string
		AgentID   string
		Subject   string
		Title     string
		Family    string
		FirstSeen time.Time
	}
	if err := f.db.Table("ec_incidents").
		Select("id, agent_id, subject, title, family, first_seen").
		Where("id = ?", incidentID).Limit(1).Scan(&row).Error; err != nil || row.ID == "" {
		return change.IncidentRef{}, false
	}
	return change.IncidentRef{
		ID: row.ID, AgentID: row.AgentID, Subject: row.Subject,
		Title: row.Title, Family: row.Family, FirstSeen: row.FirstSeen,
	}, true
}

// changeRestorePusher 把回滚请求经 Collector 管理 API 下发给目标 Agent 并等待回执。
type changeRestorePusher struct {
	adminURL string
	// adminToken 管理 API 访问令牌（X-Collector-Token）；空串表示不带。
	adminToken string
	client     *http.Client
}

// newChangeRestorePusher 创建远端回滚执行器（adminURL 为空返回 nil）。
func newChangeRestorePusher(adminURL, adminToken string, insecureTLS bool, timeoutSeconds int) *changeRestorePusher {
	if strings.TrimSpace(adminURL) == "" {
		return nil
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	if insecureTLS {
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	}
	return &changeRestorePusher{adminURL: strings.TrimRight(adminURL, "/"), adminToken: adminToken, client: client}
}

// Restore 经 Collector 下发 ChangeRestoreRequest 并解析 Agent 回执。
func (p *changeRestorePusher) Restore(spec change.RestoreSpec, event change.ChangeEvent, snapshot change.ChangeSnapshot) (change.RestoreResult, error) {
	requestID := fmt.Sprintf("rst_%d", time.Now().UnixNano())
	payload := map[string]string{
		"request_id": requestID, "change_id": event.ID,
		"object_key": event.ObjectKey, "snapshot_id": snapshot.Path, "confirm": spec.Confirm,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return change.RestoreResult{}, err
	}
	url := p.adminURL + "/api/v1/agents/" + url.PathEscape(spec.AgentID) + "/change-restore"
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return change.RestoreResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.adminToken != "" {
		req.Header.Set("X-Collector-Token", p.adminToken)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return change.RestoreResult{}, fmt.Errorf("回滚指令下发失败：%v", err)
	}
	defer resp.Body.Close()
	var result struct {
		Ok            bool   `json:"ok"`
		Error         string `json:"error"`
		PreSnapshotID string `json:"pre_snapshot_id"`
		ObjectKey     string `json:"object_key"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return change.RestoreResult{}, fmt.Errorf("解析回滚回执失败（HTTP %d）", resp.StatusCode)
	}
	if resp.StatusCode >= 300 || !result.Ok {
		if result.Error != "" {
			return change.RestoreResult{}, errors.New(result.Error)
		}
		return change.RestoreResult{}, fmt.Errorf("回滚失败（HTTP %d）", resp.StatusCode)
	}
	return change.RestoreResult{
		ObjectKey: result.ObjectKey, PreSnapshotPath: result.PreSnapshotID,
		Message: "已按快照回滚；回滚前的内容已另存一份，可再次回滚",
	}, nil
}
