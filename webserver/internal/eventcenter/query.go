package eventcenter

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ListQuery 是事件/信号的列表查询条件（主机过滤由服务器详情页入口使用）。
type ListQuery struct {
	AgentID  string
	Status   string
	Family   string
	Severity string
	Kind     string
	Tool     string
	Verdict  string
	Keyword  string
	Page     int
	Size     int
}

// offset 计算分页偏移。
func (q *ListQuery) offset() int { return (q.Page - 1) * q.Size }

// Stats 是事件中心顶部的 KPI 汇总。
type Stats struct {
	Signals24h          int64            `json:"signals24h"`
	Incidents24h        int64            `json:"incidents24h"`
	Actions24h          int64            `json:"actions24h"`
	IncidentsOpen       int64            `json:"incidentsOpen"`
	IncidentsUnresolved int64            `json:"incidentsUnresolved"`
	IncidentsTotal      int64            `json:"incidentsTotal"`
	ByStatus            map[string]int64 `json:"byStatus"`
	Paused              bool             `json:"paused"`
	Learning            bool             `json:"learning"`
	Enabled             bool             `json:"enabled"`
}

// Stats 汇总事件中心的看板数据（可按主机过滤）。
//
// 参数 Parameters:
//   - agentID (string): 主机过滤；空表示全部主机。
//
// 返回 Returns:
//   - st (*Stats): KPI 汇总。
//   - err (error): 查询失败时返回非 nil。
func (s *Service) Stats(agentID string) (*Stats, error) {
	cut := time.Now().Add(-24 * time.Hour)
	st := &Stats{ByStatus: map[string]int64{}, Paused: s.Paused(), Learning: s.Learning(), Enabled: s.opts.Enabled}

	q := s.db.Model(&Signal{}).Where("observed_at > ?", cut)
	if agentID != "" {
		q = q.Where("agent_id = ?", agentID)
	}
	q.Count(&st.Signals24h)

	qi := s.db.Model(&Incident{})
	if agentID != "" {
		qi = qi.Where("agent_id = ?", agentID)
	}
	qi.Session(&gorm.Session{}).Where("created_at > ?", cut).Count(&st.Incidents24h)
	if agentID != "" {
		qi = qi.Where("agent_id = ?", agentID)
	}
	qi.Session(&gorm.Session{}).Count(&st.IncidentsTotal)

	openStates := []string{IncidentOpen, IncidentTriggered, IncidentRunning}
	qo := s.db.Model(&Incident{}).Where("status IN ?", openStates)
	qu := s.db.Model(&Incident{}).Where("status IN ?",
		append(append([]string{}, openStates...), IncidentFailed))
	qa := s.db.Model(&ActionLog{}).Where("created_at > ?", cut)
	if agentID != "" {
		qo = qo.Where("agent_id = ?", agentID)
		qu = qu.Where("agent_id = ?", agentID)
		qa = qa.Where("agent_id = ?", agentID)
	}
	qo.Count(&st.IncidentsOpen)
	qu.Count(&st.IncidentsUnresolved)
	qa.Count(&st.Actions24h)

	var byStatus []struct {
		Status string
		N      int64
	}
	qb := s.db.Model(&Incident{}).Select("status, count(*) as n")
	if agentID != "" {
		qb = qb.Where("agent_id = ?", agentID)
	}
	qb.Group("status").Scan(&byStatus)
	// Zero-fill every known state so the filter chips always render the same set.
	for _, stat := range []string{IncidentOpen, IncidentTriggered, IncidentRunning,
		IncidentResolved, IncidentIgnored, IncidentTakenOver, IncidentFailed,
		IncidentAwaitingApproval, IncidentSkipped} {
		st.ByStatus[stat] = 0
	}
	for _, r := range byStatus {
		st.ByStatus[r.Status] = r.N
	}
	return st, nil
}

// FacetCount 是一个分面（分类/等级）的计数。
type FacetCount struct {
	Key   string `json:"key"`
	Total int64  `json:"total"`
	Open  int64  `json:"open"`
}

// Facets 返回事件分面（场景、等级）与词汇表，供筛选器和策略编辑器使用。
func (s *Service) Facets(agentID string) (map[string]any, error) {
	var fam []FacetCount
	q := s.db.Model(&Incident{}).Select(
		"family as key, count(*) as total, sum(case when status in ('open','triggered','running') then 1 else 0 end) as open")
	if agentID != "" {
		q = q.Where("agent_id = ?", agentID)
	}
	q.Group("family").Order("total desc").Scan(&fam)

	var sev []FacetCount
	qs := s.db.Model(&Incident{}).Select("severity as key, count(*) as total, 0 as open")
	if agentID != "" {
		qs = qs.Where("agent_id = ?", agentID)
	}
	qs.Group("severity").Scan(&sev)

	families := make([]FacetCount, 0, len(fam))
	for _, r := range fam {
		if r.Key == "" {
			continue
		}
		families = append(families, r)
	}
	severities := make([]FacetCount, 0, len(sev))
	for _, r := range sev {
		if r.Key == "" {
			continue
		}
		severities = append(severities, r)
	}
	return map[string]any{
		"families":      families,
		"severities":    severities,
		"knownFamilies": KnownFamilies(),
		"responseTools": ResponseTools,
		"modes":         []string{ModeShadow, ModeAssist, ModeAuto},
	}, nil
}

// PageResult 是事件中心统一的分页返回。
type PageResult[T any] struct {
	List  []T   `json:"list"`
	Total int64 `json:"total"`
}

// Signals 分页查询信号流。
func (s *Service) Signals(q ListQuery) (*PageResult[Signal], error) {
	query := s.db.Model(&Signal{})
	if q.AgentID != "" {
		query = query.Where("agent_id = ?", q.AgentID)
	}
	if q.Kind != "" {
		query = query.Where("kind = ?", q.Kind)
	}
	if q.Severity != "" {
		query = query.Where("severity = ?", q.Severity)
	}
	if q.Family != "" {
		query = query.Where("family = ?", q.Family)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		query = query.Where("subject LIKE ? OR message LIKE ?", like, like)
	}
	var total int64
	query.Count(&total)
	var list []Signal
	if err := query.Order("observed_at DESC").Offset(q.offset()).Limit(q.Size).Find(&list).Error; err != nil {
		return nil, err
	}
	return &PageResult[Signal]{List: list, Total: total}, nil
}

// Incidents 分页查询事件列表。
func (s *Service) Incidents(q ListQuery) (*PageResult[Incident], error) {
	query := s.db.Model(&Incident{})
	if q.AgentID != "" {
		query = query.Where("agent_id = ?", q.AgentID)
	}
	if q.Status != "" {
		if q.Status == "unresolved" {
			query = query.Where("status IN ?", []string{
				IncidentOpen, IncidentTriggered, IncidentRunning, IncidentFailed})
		} else if q.Status != "all" {
			query = query.Where("status = ?", q.Status)
		}
	}
	if q.Family != "" {
		query = query.Where("family = ?", q.Family)
	}
	if q.Severity != "" {
		query = query.Where("severity = ?", q.Severity)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		query = query.Where("title LIKE ? OR subject LIKE ? OR summary LIKE ?", like, like, like)
	}
	var total int64
	query.Count(&total)
	var list []Incident
	if err := query.Order("last_seen DESC").Offset(q.offset()).Limit(q.Size).Find(&list).Error; err != nil {
		return nil, err
	}
	return &PageResult[Incident]{List: list, Total: total}, nil
}

// IncidentDetail 是事件详情弹窗的全部数据。
type IncidentDetail struct {
	Incident   Incident         `json:"incident"`
	Signals    []Signal         `json:"signals"`
	Actions    []ActionLog      `json:"actions"`
	Runs       []Run            `json:"runs"`
	Campaign   *Campaign        `json:"campaign,omitempty"`
	Quarantine []QuarantineItem `json:"quarantine"`
	Blocks     []BlockedIP      `json:"blocks"`
	// Pending 是挂起运行待确认的动作（status=awaiting_approval 时返回）。
	Pending *PendingApproval `json:"pending,omitempty"`
}

// Incident 查询事件详情（关联信号、动作、运行记录、攻击链、隔离与封禁）。
func (s *Service) Incident(id string) (*IncidentDetail, error) {
	var inc Incident
	if err := s.db.First(&inc, "id = ?", id).Error; err != nil {
		return nil, err
	}
	detail := &IncidentDetail{Incident: inc}
	s.db.Where("incident_id = ?", id).Order("observed_at").Find(&detail.Signals)
	s.db.Where("incident_id = ?", id).Order("id").Find(&detail.Actions)
	s.db.Where("incident_id = ?", id).Order("id").Find(&detail.Runs)
	s.db.Where("incident_id = ?", id).Order("id").Find(&detail.Quarantine)
	s.db.Where("incident_id = ?", id).Order("id").Find(&detail.Blocks)
	if inc.CampaignID != "" {
		var camp Campaign
		if err := s.db.First(&camp, "id = ?", inc.CampaignID).Error; err == nil {
			detail.Campaign = &camp
		}
	}
	if inc.ApprovalID != "" && s.webDB != nil {
		var pending PendingApproval
		if err := s.webDB.Table("sa_ai_approvals").
			Select("id, tool, command, summary, target, level, reasons_json, status, expires_at, create_time as created_at").
			Where("id = ?", inc.ApprovalID).Limit(1).Scan(&pending).Error; err == nil && pending.ID != "" {
			detail.Pending = &pending
		}
	}
	return detail, nil
}

// IncidentMembers 返回事件聚合的成员列表（来自被折叠信号的 distinct subject）。
func (s *Service) IncidentMembers(id string) ([]string, int64, error) {
	var exists int64
	s.db.Model(&Incident{}).Where("id = ?", id).Count(&exists)
	if exists == 0 {
		return nil, 0, gorm.ErrRecordNotFound
	}
	const maxReturn = 1000
	var total int64
	s.db.Model(&Signal{}).Where("incident_id = ? AND subject <> ''", id).
		Distinct("subject").Count(&total)
	var subjects []string
	s.db.Model(&Signal{}).Where("incident_id = ? AND subject <> ''", id).
		Distinct().Order("subject").Limit(maxReturn).Pluck("subject", &subjects)
	return subjects, total, nil
}

// Actions 分页查询动作审计。
func (s *Service) Actions(q ListQuery) (*PageResult[ActionLog], error) {
	query := s.db.Model(&ActionLog{})
	if q.AgentID != "" {
		query = query.Where("agent_id = ?", q.AgentID)
	}
	if q.Tool != "" {
		query = query.Where("tool = ?", q.Tool)
	}
	if q.Verdict != "" {
		query = query.Where("verdict = ?", q.Verdict)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		query = query.Where("tool LIKE ? OR result LIKE ? OR args LIKE ?", like, like, like)
	}
	var total int64
	query.Count(&total)
	var list []ActionLog
	if err := query.Order("id DESC").Offset(q.offset()).Limit(q.Size).Find(&list).Error; err != nil {
		return nil, err
	}
	return &PageResult[ActionLog]{List: list, Total: total}, nil
}

// QuarantineList 分页查询隔离记录。
func (s *Service) QuarantineList(q ListQuery) (*PageResult[QuarantineItem], error) {
	query := s.db.Model(&QuarantineItem{})
	if q.AgentID != "" {
		query = query.Where("agent_id = ?", q.AgentID)
	}
	var total int64
	query.Count(&total)
	var list []QuarantineItem
	query.Order("id DESC").Offset(q.offset()).Limit(q.Size).Find(&list)
	return &PageResult[QuarantineItem]{List: list, Total: total}, nil
}

// Blocks 分页查询封禁记录；active=true 只看未解封的。
func (s *Service) Blocks(q ListQuery, active bool) (*PageResult[BlockedIP], error) {
	query := s.db.Model(&BlockedIP{})
	if q.AgentID != "" {
		query = query.Where("agent_id = ?", q.AgentID)
	}
	if active {
		query = query.Where("released_at IS NULL AND expires_at > ?", time.Now())
	}
	var total int64
	query.Count(&total)
	var list []BlockedIP
	query.Order("id DESC").Offset(q.offset()).Limit(q.Size).Find(&list)
	return &PageResult[BlockedIP]{List: list, Total: total}, nil
}

// CampaignList 分页查询攻击链。
func (s *Service) CampaignList(q ListQuery) (*PageResult[Campaign], error) {
	query := s.db.Model(&Campaign{})
	if q.AgentID != "" {
		query = query.Where("agent_id = ?", q.AgentID)
	}
	if q.Status != "" && q.Status != "all" {
		query = query.Where("status = ?", q.Status)
	}
	var total int64
	query.Count(&total)
	var list []Campaign
	if err := query.Order("last_seen DESC").Offset(q.offset()).Limit(q.Size).Find(&list).Error; err != nil {
		return nil, err
	}
	return &PageResult[Campaign]{List: list, Total: total}, nil
}

// Campaign 查询单条攻击链及其事件。
func (s *Service) Campaign(id string) (*Campaign, []Incident, error) {
	var camp Campaign
	if err := s.db.First(&camp, "id = ?", id).Error; err != nil {
		return nil, nil, err
	}
	var incs []Incident
	s.db.Where("campaign_id = ?", id).Order("first_seen").Find(&incs)
	return &camp, incs, nil
}

// CampaignSources 派生攻击链的「覆盖环节 → 来源场景」映射（对齐 OpsMini 的
// sources 字段）：环节小标（如「持久化·变更」「外联控制·网络外联」）由成员
// 事件的 family 动态聚合而来，不落库——变更并入是推断，来源随成员增减。
//
// 返回 Sources[campaignID][stage] = 去重后的 family 列表。
//
// 参数 Parameters:
//   - ids ([]string): 攻击链 ID 列表；空返回空映射。
//
// 返回 Returns:
//   - (map[string]map[string][]string): 两层映射。
func (s *Service) CampaignSources(ids []string) map[string]map[string][]string {
	out := map[string]map[string][]string{}
	if len(ids) == 0 {
		return out
	}
	var incs []Incident
	if err := s.db.Where("campaign_id IN ?", ids).Find(&incs).Error; err != nil {
		return out
	}
	for _, inc := range incs {
		stage, ok := StageOfFamily(inc.Family)
		if !ok {
			// 变更类成员的环节固定 persistence（attachChange 的唯一放行阶段）。
			if inc.Family == FamilyChange {
				stage = "persistence"
			} else {
				continue
			}
		}
		if out[inc.CampaignID] == nil {
			out[inc.CampaignID] = map[string][]string{}
		}
		fams := out[inc.CampaignID][stage]
		if !contains(fams, inc.Family) {
			out[inc.CampaignID][stage] = append(fams, inc.Family)
		}
	}
	return out
}

// --- 事件处置 ----------------------------------------------------------------

// Ignore 人工忽略事件（记录操作人与备注，并给信号反馈表写一条误报）。
func (s *Service) Ignore(id, note, by string) error {
	var inc Incident
	if err := s.db.First(&inc, "id = ?", id).Error; err != nil {
		return err
	}
	if err := s.db.Model(&Incident{}).Where("id = ?", id).Updates(map[string]any{
		"status": IncidentIgnored, "ignored_by": by, "ignore_note": note,
		"closed_at": time.Now(), "updated_at": time.Now(),
	}).Error; err != nil {
		return err
	}
	s.recordIgnoreFeedback(id, note, by)
	return nil
}

// Feedback 记录人工判定（true_positive / false_positive）。
func (s *Service) Feedback(id, verdict, note, by string) error {
	if verdict != "true_positive" && verdict != "false_positive" {
		return errors.New("verdict 只能是 true_positive 或 false_positive")
	}
	var inc Incident
	if err := s.db.First(&inc, "id = ?", id).Error; err != nil {
		return err
	}
	var sig Signal
	_ = s.db.Where("incident_id = ?", id).Order("observed_at").First(&sig).Error
	return s.db.Create(&SignalFeedback{
		SignalID: sig.ID, Fingerprint: sig.Fingerprint,
		Verdict: verdict, Note: note, By: by,
	}).Error
}

// Takeover 人工接管事件（处理期间的自动 Runner 不得再动作）。
func (s *Service) Takeover(id, by string) error {
	var inc Incident
	if err := s.db.First(&inc, "id = ?", id).Error; err != nil {
		return err
	}
	return s.db.Model(&Incident{}).Where("id = ?", id).Updates(map[string]any{
		"status": IncidentTakenOver, "ignored_by": by, "closed_at": time.Now(), "updated_at": time.Now(),
	}).Error
}

// Resolve 人工标记事件已处置完成。
func (s *Service) Resolve(id, summary, by string) error {
	var inc Incident
	if err := s.db.First(&inc, "id = ?", id).Error; err != nil {
		return err
	}
	now := time.Now()
	upd := map[string]any{
		"status": IncidentResolved, "closed_at": now, "updated_at": now,
		"verify_state": "manual",
	}
	if summary != "" {
		upd["summary"] = inc.Summary + "\n\n[人工处置] " + by + "：" + summary
	}
	if err := s.db.Model(&Incident{}).Where("id = ?", id).Updates(upd).Error; err != nil {
		return err
	}
	// 同步给运行记录一条人工处置痕迹。
	s.db.Create(&Run{
		IncidentID: id, PolicyName: inc.PolicyName, Mode: inc.Mode,
		Status: "success", Summary: summary, Operator: by,
		StartedAt: now, FinishedAt: &now, Attempt: 0,
	})
	return nil
}

// --- 处置动作（人工执行，经 SSH 落到目标主机） --------------------------------

// recordAction 写一条动作审计并在事件摘要上留痕。
func (s *Service) recordAction(inc Incident, tool, args, risk, verdict, result, operator string, reversible bool, duration time.Duration) {
	incidentID := ""
	if inc.ID != "" {
		incidentID = inc.ID
	}
	s.db.Create(&ActionLog{
		IncidentID: incidentID, AgentID: inc.AgentID,
		Tool: tool, Args: args, Risk: risk, Verdict: verdict,
		Result: result, Reversible: reversible, Operator: operator,
		DurationMS: duration.Milliseconds(), Source: "eventcenter",
		CreatedAt: time.Now(),
	})
}

// RecordToolAction 记录一条处置动作审计（Runner 的响应工具直接走执行器、
// 不经过 Do* 方法时使用，保证动作审计完整）。
//
// 参数 Parameters:
//   - inc (Incident): 事件（空 ID 只记 AgentID）。
//   - tool / args / risk (string): 工具名、参数摘要、风险档位。
//   - ok (bool): 是否执行成功（失败记 deny 便于区分）。
//   - result / operator (string): 结果摘要与操作者（Runner 场景为 ai-runner）。
func (s *Service) RecordToolAction(inc Incident, tool, args, riskLevel string, ok bool, result, operator string) {
	verdict := ActionConfirm
	if !ok {
		verdict = ActionDeny
	}
	s.recordAction(inc, tool, args, riskLevel, verdict, result, operator, true, 0)
}

// DoQuarantine 隔离目标主机上的一个文件（可还原）。
func (s *Service) DoQuarantine(incidentID, path, reason, operator string) (*QuarantineItem, error) {
	if err := s.requireActive(); err != nil {
		return nil, err
	}
	if s.Exec == nil {
		return nil, errors.New("SSH 处置通道不可用（未配置远程凭据服务）")
	}
	var inc Incident
	if incidentID != "" {
		s.db.First(&inc, "id = ?", incidentID)
	}
	if inc.AgentID == "" {
		return nil, errors.New("事件缺少主机信息，无法定位处置目标")
	}
	start := time.Now()
	item, err := s.Exec.QuarantineFile(inc.AgentID, path, incidentID)
	if err != nil {
		s.recordAction(inc, "quarantine_file", path, "high", ActionDeny, err.Error(), operator, true, time.Since(start))
		return nil, err
	}
	item.Reason = reason
	s.db.Create(item)
	s.recordAction(inc, "quarantine_file", path, "high", ActionConfirm, "已隔离 → "+item.StoredPath, operator, true, time.Since(start))
	return item, nil
}

// UndoQuarantine 还原一条隔离记录。
func (s *Service) UndoQuarantine(id uint, operator string) (*QuarantineItem, error) {
	if err := s.requireActive(); err != nil {
		return nil, err
	}
	if s.Exec == nil {
		return nil, errors.New("SSH 处置通道不可用")
	}
	var item QuarantineItem
	if err := s.db.First(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	if item.RestoredAt != nil {
		return nil, errors.New("该文件已还原")
	}
	start := time.Now()
	err := s.Exec.RestoreQuarantine(&item)
	var inc Incident
	s.db.First(&inc, "id = ?", item.IncidentID)
	if err != nil {
		s.recordAction(inc, "restore_quarantine", item.OriginalPath, "low", ActionDeny, err.Error(), operator, false, time.Since(start))
		return nil, err
	}
	now := time.Now()
	s.db.Model(&QuarantineItem{}).Where("id = ?", id).Update("restored_at", now)
	s.recordAction(inc, "restore_quarantine", item.OriginalPath, "low", ActionConfirm, "已还原", operator, false, time.Since(start))
	return &item, nil
}

// DeleteQuarantine 删除隔离记录（可选连远端副本一起删）。
func (s *Service) DeleteQuarantine(id uint, withFile bool, operator string) error {
	var item QuarantineItem
	if err := s.db.First(&item, "id = ?", id).Error; err != nil {
		return err
	}
	if withFile && item.RestoredAt == nil && s.Exec != nil {
		_ = s.Exec.DeleteQuarantineCopy(&item)
	}
	return s.db.Delete(&QuarantineItem{}, id).Error
}

// DoBlockIP 临时封禁目标主机的来源 IP（带 TTL，到期自动解封）。
func (s *Service) DoBlockIP(incidentID, ip, reason, operator string, ttl time.Duration) (*BlockedIP, error) {
	if err := s.requireActive(); err != nil {
		return nil, err
	}
	if s.Exec == nil {
		return nil, errors.New("SSH 处置通道不可用")
	}
	var inc Incident
	if incidentID != "" {
		s.db.First(&inc, "id = ?", incidentID)
	}
	if inc.AgentID == "" {
		return nil, errors.New("事件缺少主机信息，无法定位处置目标")
	}
	if ttl <= 0 {
		ttl = time.Hour
	}
	start := time.Now()
	if err := s.Exec.BlockIP(inc.AgentID, ip); err != nil {
		s.recordAction(inc, "block_ip", ip, "high", ActionDeny, err.Error(), operator, true, time.Since(start))
		return nil, err
	}
	rec := &BlockedIP{
		AgentID: inc.AgentID, IP: ip, Reason: reason, IncidentID: incidentID,
		Source: "manual", ExpiresAt: time.Now().Add(ttl), CreatedAt: time.Now(),
	}
	s.db.Create(rec)
	s.recordAction(inc, "block_ip", ip, "high", ActionConfirm,
		fmt.Sprintf("已封禁，%s 后自动解封", ttl.Round(time.Second)), operator, true, time.Since(start))
	return rec, nil
}

// UndoBlock 解除封禁。
func (s *Service) UndoBlock(id uint, operator string) (*BlockedIP, error) {
	var b BlockedIP
	if err := s.db.First(&b, "id = ?", id).Error; err != nil {
		return nil, err
	}
	if b.ReleasedAt != nil {
		return nil, errors.New("该 IP 已解封")
	}
	var inc Incident
	s.db.First(&inc, "id = ?", b.IncidentID)
	if s.Exec != nil {
		if err := s.Exec.UnblockIP(b.AgentID, b.IP); err != nil {
			s.recordAction(inc, "unblock_ip", b.IP, "low", ActionDeny, err.Error(), operator, false, 0)
			return nil, err
		}
	} else {
		// 无 SSH 通道时只做记录解封，避免死锁。
		slog.Warn("eventcenter: unblock without ssh channel", "ip", b.IP)
	}
	now := time.Now()
	s.db.Model(&BlockedIP{}).Where("id = ?", id).Update("released_at", now)
	s.recordAction(inc, "unblock_ip", b.IP, "low", ActionConfirm, "已解封", operator, false, 0)
	return &b, nil
}

// DoFreeze 冻结目标主机上匹配的进程（SIGSTOP，可恢复）。
func (s *Service) DoFreeze(incidentID, pattern, operator string) (string, error) {
	if err := s.requireActive(); err != nil {
		return "", err
	}
	if s.Exec == nil {
		return "", errors.New("SSH 处置通道不可用")
	}
	var inc Incident
	if incidentID != "" {
		s.db.First(&inc, "id = ?", incidentID)
	}
	if inc.AgentID == "" {
		return "", errors.New("事件缺少主机信息，无法定位处置目标")
	}
	start := time.Now()
	out, err := s.Exec.FreezeProcess(inc.AgentID, pattern)
	if err != nil {
		s.recordAction(inc, "freeze_process", pattern, "high", ActionDeny, err.Error(), operator, true, time.Since(start))
		return "", err
	}
	s.recordAction(inc, "freeze_process", pattern, "high", ActionConfirm, out, operator, true, time.Since(start))
	return out, nil
}

// DoResume 恢复冻结的进程（SIGCONT）。
func (s *Service) DoResume(incidentID, pattern, operator string) (string, error) {
	if err := s.requireActive(); err != nil {
		return "", err
	}
	if s.Exec == nil {
		return "", errors.New("SSH 处置通道不可用")
	}
	var inc Incident
	if incidentID != "" {
		s.db.First(&inc, "id = ?", incidentID)
	}
	if inc.AgentID == "" {
		return "", errors.New("事件缺少主机信息")
	}
	out, err := s.Exec.ResumeProcess(inc.AgentID, pattern)
	if err != nil {
		s.recordAction(inc, "resume_process", pattern, "low", ActionDeny, err.Error(), operator, false, 0)
		return "", err
	}
	s.recordAction(inc, "resume_process", pattern, "low", ActionConfirm, out, operator, false, 0)
	return out, nil
}

// --- 噪音设置 ----------------------------------------------------------------

// NoiseSettings 是全局降噪与额度设置。
type NoiseSettings struct {
	MaintenanceStart string `json:"maintenanceStart"`
	MaintenanceEnd   string `json:"maintenanceEnd"`
	DailyRuns        int    `json:"dailyRuns"`
}

// GetNoiseSettings 读取降噪设置。
func (s *Service) GetNoiseSettings() NoiseSettings {
	return NoiseSettings{
		MaintenanceStart: readSetting(s.db, "ec_maintenance_start"),
		MaintenanceEnd:   readSetting(s.db, "ec_maintenance_end"),
		DailyRuns:        atoiSafe(readSetting(s.db, "ec_daily_limit")),
	}
}

// UpdateNoiseSettings 保存降噪设置并即时生效。
func (s *Service) UpdateNoiseSettings(in NoiseSettings) error {
	for _, v := range []string{in.MaintenanceStart, in.MaintenanceEnd} {
		if v == "" {
			continue
		}
		parts := strings.SplitN(v, ":", 2)
		if len(parts) != 2 || len(parts[0]) != 2 || len(parts[1]) != 2 {
			return errors.New("时间格式应为两位的 HH:MM，例如 02:00")
		}
		hh, e1 := atoiErr(parts[0])
		mm, e2 := atoiErr(parts[1])
		if e1 != nil || e2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
			return errors.New("时间格式应为 HH:MM（00:00–23:59）")
		}
	}
	if (in.MaintenanceStart == "") != (in.MaintenanceEnd == "") {
		return errors.New("维护窗口的起止时间必须同时填写或同时留空")
	}
	if in.DailyRuns < 0 || in.DailyRuns > 10000 {
		return errors.New("每日触发上限需在 0~10000 之间（0 表示不限）")
	}
	if err := writeSetting(s.db, "ec_maintenance_start", in.MaintenanceStart); err != nil {
		return err
	}
	if err := writeSetting(s.db, "ec_maintenance_end", in.MaintenanceEnd); err != nil {
		return err
	}
	if err := writeSetting(s.db, "ec_daily_limit", fmt.Sprintf("%d", in.DailyRuns)); err != nil {
		return err
	}
	s.Engine.MaintenanceStart = in.MaintenanceStart
	s.Engine.MaintenanceEnd = in.MaintenanceEnd
	s.Engine.DailyLimit = in.DailyRuns
	return nil
}

// SyncEngineSettings 把持久化的降噪设置与保留策略同步进服务（启动时调用）。
func (s *Service) SyncEngineSettings() {
	// 保留策略持久化在 ec_settings：此时 Migrate 已完成，可以安全查库。
	s.Retention = loadRetention(s.db)
	n := s.GetNoiseSettings()
	s.Engine.MaintenanceStart = n.MaintenanceStart
	s.Engine.MaintenanceEnd = n.MaintenanceEnd
	s.Engine.DailyLimit = n.DailyRuns
}

func atoiSafe(v string) int {
	n := 0
	for _, r := range strings.TrimSpace(v) {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func atoiErr(v string) (int, error) {
	if v == "" {
		return 0, errors.New("empty")
	}
	n := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			return 0, errors.New("not a number")
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}
