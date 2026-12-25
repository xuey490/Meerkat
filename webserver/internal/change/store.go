package change

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ChangeEvent 对应 change_events 表：变更事实（append-only）。
//
// **业务列永不 UPDATE**。改任何参与 ChainHash 的字段（kind / object_key /
// hash_from / hash_to / added / removed / observed_at）都会让该行及后续所有行
// 校验失败。这也是不做「时间桶合并」的根本原因。
type ChangeEvent struct {
	// ID 事件标识（chg_ + 内容哈希前 8 字节）。
	ID string `gorm:"column:id;size:32;primaryKey" json:"id"`
	// AgentID 所属 Agent（我方多机架构新增，同时是分链依据）。
	AgentID string `gorm:"column:agent_id;size:128;primaryKey;index:idx_chg_ev_time,priority:1;index:idx_chg_ev_kind,priority:1;index:idx_chg_ev_object,priority:1" json:"agentId"`
	// Kind 变更类型。
	Kind string `gorm:"column:kind;size:32;not null;index:idx_chg_ev_kind,priority:2" json:"kind"`
	// Source 采集来源。
	Source string `gorm:"column:source;size:32" json:"source"`
	// ObjectType 对象类型。
	ObjectType string `gorm:"column:object_type;size:32" json:"objectType"`
	// ObjectKey 对象标识。
	ObjectKey string `gorm:"column:object_key;type:text;not null;index:idx_chg_ev_object,priority:2" json:"objectKey"`
	// ObjectLabel 对象展示名。
	ObjectLabel string `gorm:"column:object_label;size:255" json:"objectLabel"`
	// ActorKind 归因类型。
	ActorKind string `gorm:"column:actor_kind;size:32" json:"actorKind"`
	// ActorUser 操作系统用户。
	ActorUser string `gorm:"column:actor_user;size:128" json:"actorUser"`
	// ActorIP 来源地址。
	ActorIP string `gorm:"column:actor_ip;size:64" json:"actorIp"`
	// ActorHow 操作方式。
	ActorHow string `gorm:"column:actor_how;size:64" json:"actorHow"`
	// Confidence 归因置信度。
	Confidence string `gorm:"column:confidence;size:16" json:"confidence"`
	// Message 人读摘要。
	Message string `gorm:"column:message;type:text" json:"message"`
	// Count 同一去重桶内的观测次数。
	Count int `gorm:"column:count;default:1" json:"count"`
	// Labels 逗号分隔标签（persistence / sudo / nopasswd / suspicious_command …）。
	Labels string `gorm:"column:labels;type:text" json:"labels"`
	// Fields 逗号分隔的变化键名（只取名不取值）。
	Fields string `gorm:"column:fields;type:text" json:"fields"`
	// Added 新增行数。
	Added int `gorm:"column:added" json:"added"`
	// Removed 删除行数。
	Removed int `gorm:"column:removed" json:"removed"`
	// HashFrom 变更前内容哈希。
	HashFrom string `gorm:"column:hash_from;size:64" json:"hashFrom"`
	// HashTo 变更后内容哈希。
	HashTo string `gorm:"column:hash_to;size:64" json:"hashTo"`
	// Truncated diff 是否被截断。
	Truncated bool `gorm:"column:truncated" json:"truncated"`
	// ObservedAt 变更发生时间（参与哈希）。
	ObservedAt time.Time `gorm:"column:observed_at;not null;index:idx_chg_ev_time,priority:2" json:"observedAt"`
	// DetectedAt 中心收到时间（不参与哈希）。
	DetectedAt time.Time `gorm:"column:detected_at" json:"detectedAt"`
	// PrevHash 同一 agent 上一行的 chain_hash。
	PrevHash string `gorm:"column:prev_hash;size:64" json:"prevHash"`
	// ChainHash 本行防篡改哈希。
	ChainHash string `gorm:"column:chain_hash;size:64" json:"chainHash"`
	// CreatedAt 入库时间。
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回 change_events 表名。
func (ChangeEvent) TableName() string { return "change_events" }

// ChangeDiff 对应 change_diffs 表：已脱敏的差异正文。
type ChangeDiff struct {
	// AgentID 所属 Agent。
	AgentID string `gorm:"column:agent_id;size:128;primaryKey" json:"agentId"`
	// ChangeID 事件标识。
	ChangeID string `gorm:"column:change_id;size:32;primaryKey" json:"changeId"`
	// Body 已脱敏的 unified diff。
	Body string `gorm:"column:body;type:text" json:"body"`
	// Truncated 是否截断。
	Truncated bool `gorm:"column:truncated" json:"truncated"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回 change_diffs 表名。
func (ChangeDiff) TableName() string { return "change_diffs" }

// ChangeOffset 对应 change_offsets 表：日志类采集源的读取游标。
type ChangeOffset struct {
	// AgentID 所属 Agent。
	AgentID string `gorm:"column:agent_id;size:128;primaryKey" json:"agentId"`
	// Source 采集来源。
	Source string `gorm:"column:source;size:32;primaryKey" json:"source"`
	// Path 被 tail 的文件路径。
	Path string `gorm:"column:path;type:text;primaryKey" json:"path"`
	// Offset 已读字节偏移。
	Offset int64 `gorm:"column:offset" json:"offset"`
	// Inode 文件 inode（变化即视为轮转，需从 0 重读）。
	Inode int64 `gorm:"column:inode" json:"inode"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updatedAt"`
}

// TableName 返回 change_offsets 表名。
func (ChangeOffset) TableName() string { return "change_offsets" }

// ChangeChainMeta 对应 change_chain_meta 表：每个 agent 的哈希链锚点。
//
// 保留策略删除旧行后，存活行仍通过 prev_hash 指向已删除的行。
// 锚点记录「链在哪儿被切断」，使 VerifyChain 能把断点视为合法续点，
// 而不是永久报「链被篡改」。
type ChangeChainMeta struct {
	// AgentID 所属 Agent。
	AgentID string `gorm:"column:agent_id;size:128;primaryKey" json:"agentId"`
	// Anchor 被保留策略删除的最新一行的 chain_hash。
	Anchor string `gorm:"column:anchor;size:64" json:"anchor"`
	// AnchorAt 锚点建立时间。
	AnchorAt *time.Time `gorm:"column:anchor_at" json:"anchorAt"`
	// DeletedHashes 被人工删除的记录 chain_hash 列表（JSON 数组）。
	// 列表多选删除会在链中间留下缺口，链校验据此把「已登记删除」造成的断点
	// 视为合法缺口而不是篡改；保留策略清理仍走 Anchor 语义。
	DeletedHashes string `gorm:"column:deleted_hashes;type:text" json:"-"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updatedAt"`
}

// TableName 返回 change_chain_meta 表名。
func (ChangeChainMeta) TableName() string { return "change_chain_meta" }

// ChangeReview 对应 change_reviews 表：规则复核结果（独立表，可按 verdict 过滤）。
type ChangeReview struct {
	// AgentID 所属 Agent。
	AgentID string `gorm:"column:agent_id;size:128;primaryKey" json:"agentId"`
	// ChangeID 事件标识。
	ChangeID string `gorm:"column:change_id;size:32;primaryKey" json:"changeId"`
	// Verdict 判定：normal / unclear / suspicious。
	Verdict string `gorm:"column:verdict;size:16;not null;index" json:"verdict"`
	// Score 得分 0~1。
	Score float64 `gorm:"column:score" json:"score"`
	// Reasons JSON 数组，可解释理由。
	Reasons string `gorm:"column:reasons;type:text" json:"reasons"`
	// ReviewedAt 复核时间。
	ReviewedAt time.Time `gorm:"column:reviewed_at" json:"reviewedAt"`
}

// TableName 返回 change_reviews 表名。
func (ChangeReview) TableName() string { return "change_reviews" }

// ChangeIgnore 对应 change_ignore 表：用户可编辑的忽略规则。
//
// 与代码级硬黑名单**取并集**：这里只能追加，永远无法覆盖 hardBlockedPaths。
type ChangeIgnore struct {
	// ID 主键。
	ID uint `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	// AgentID 适用 Agent；空表示全局。
	AgentID string `gorm:"column:agent_id;size:128;index" json:"agentId"`
	// Pattern 支持 ** 的 glob 模式。
	Pattern string `gorm:"column:pattern;type:text;not null" json:"pattern"`
	// Note 备注。
	Note string `gorm:"column:note;type:text" json:"note"`
	// CreatedBy 创建人。
	CreatedBy string `gorm:"column:created_by;size:64" json:"createdBy"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回 change_ignore 表名。
func (ChangeIgnore) TableName() string { return "change_ignore" }

// ChangeSnapshot 对应 change_snapshots 表：快照索引（实体文件落磁盘）。
type ChangeSnapshot struct {
	// AgentID 所属 Agent。
	AgentID string `gorm:"column:agent_id;size:128;primaryKey" json:"agentId"`
	// ChangeID 事件标识。
	ChangeID string `gorm:"column:change_id;size:32;primaryKey" json:"changeId"`
	// ObjectKey 对象标识（回滚目标路径）。
	ObjectKey string `gorm:"column:object_key;type:text" json:"objectKey"`
	// Path 快照文件路径。
	Path string `gorm:"column:path;type:text" json:"path"`
	// Size 字节数。
	Size int64 `gorm:"column:size" json:"size"`
	// SHA256 内容哈希。
	SHA256 string `gorm:"column:sha256;size:64" json:"sha256"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回 change_snapshots 表名。
func (ChangeSnapshot) TableName() string { return "change_snapshots" }

// ErrReviewerUnavailable 表示复核器不可用。
var ErrReviewerUnavailable = errors.New("reviewer 不可用")

// Store 是变更事实层的持久化入口。
type Store struct {
	// db 监控库连接。
	db *gorm.DB
	// diffQuotaBytes 差异正文总配额（0 表示不限）。
	diffQuotaBytes int64
	// mu 串行化 Append：哈希链要求「读上一行 → 算哈希 → 写入」原子完成，
	// 并发写会让两条记录拿到同一个 prev_hash，链立刻分叉。
	mu sync.Mutex
	// lastHash 每个 agent 的链尾哈希缓存（避免每次 Append 都查库）。
	lastHash map[string]string
}

// NewStore 创建变更事实层存储。
//
// 参数 Parameters:
//   - db (*gorm.DB): 监控库连接。
//   - diffQuotaBytes (int64): 差异正文总配额，0 表示不限。
//
// 返回 Returns:
//   - store (*Store): 存储入口。
//   - err (error): 初始化失败时返回非 nil。
func NewStore(db *gorm.DB, diffQuotaBytes int64) (*Store, error) {
	if db == nil {
		return nil, errors.New("change store 需要数据库连接")
	}
	return &Store{
		db:             db,
		diffQuotaBytes: diffQuotaBytes,
		lastHash:       make(map[string]string, 8),
	}, nil
}

// DB 返回底层数据库会话。
//
// 返回 Returns:
//   - db (*gorm.DB): 数据库会话。
func (s *Store) DB() *gorm.DB { return s.db }

// Migrate 幂等创建 7 张表，并补齐历史数据的链锚点。
//
// 返回 Returns:
//   - err (error): 迁移失败时返回非 nil。
func (s *Store) Migrate() error {
	if err := s.db.AutoMigrate(
		&ChangeEvent{}, &ChangeDiff{}, &ChangeOffset{}, &ChangeChainMeta{},
		&ChangeReview{}, &ChangeIgnore{}, &ChangeSnapshot{}, &Settings{},
	); err != nil {
		return err
	}
	return s.EnsureChainAnchor()
}

// Append 写入一条变更事件及其（已脱敏的）差异正文。
//
// **刻意不做时间桶合并**。早期版本把同一对象 10 分钟内的重复变更合并为
// Count++，结果是：合并会更新 hash_to/added/removed，而这些字段参与摘要，
// 于是每一行被合并过的记录事后都校验失败；更糟的是它会重写一行已经被后续行
// 通过 prev_hash 引用的记录，把链在下游整段切断。
// 编辑器重复写盘已经由采集侧的防抖处理，这里的合并几乎没有收益。
// 每一次独立变更都有自己的行 —— 审计记录本来就该长这样。
//
// 参数 Parameters:
//   - ev (Event): 待写入事件。
//
// 返回 Returns:
//   - rec (*ChangeEvent): 落库后的记录（重复写入时返回已存在的那条）。
//   - err (error): 写入失败时返回非 nil。
func (s *Store) Append(ev Event) (*ChangeEvent, error) {
	now := time.Now()
	rec := ChangeEvent{
		ID:          ev.ID(),
		AgentID:     ev.AgentID,
		Kind:        ev.Kind,
		Source:      ev.Source,
		ObjectType:  ev.Object.Type,
		ObjectKey:   ev.Object.Key,
		ObjectLabel: ev.Object.Label,
		ActorKind:   ev.Actor.Kind,
		ActorUser:   ev.Actor.User,
		ActorIP:     ev.Actor.IP,
		ActorHow:    ev.Actor.How,
		Confidence:  orDefault(ev.Actor.Confidence, ConfidenceUnknown),
		Message:     ev.Message,
		Count:       1,
		Labels:      strings.Join(dedupeStrings(ev.Object.Labels), ","),
		ObservedAt:  ev.At,
		DetectedAt:  now,
		CreatedAt:   now,
	}
	if rec.Message == "" {
		rec.Message = ev.Summary()
	}
	if rec.ObservedAt.IsZero() {
		rec.ObservedAt = now
	}
	if ev.Diff != nil {
		rec.Added = ev.Diff.Added
		rec.Removed = ev.Diff.Removed
		rec.Fields = strings.Join(dedupeStrings(ev.Diff.Fields), ",")
		rec.HashFrom = ev.Diff.HashFrom
		rec.HashTo = ev.Diff.HashTo
		rec.Truncated = ev.Diff.Truncated
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	prev, err := s.tailHashLocked(rec.AgentID)
	if err != nil {
		return nil, err
	}
	rec.PrevHash = prev
	rec.ChainHash = ChainHash(rec.PrevHash, rec)
	// 幂等写入：实时通道与周期扫描可能对同一文件竞态，Agent 重试 / 队列重放也会
	// 重复投递同一条变更，产生同一个 id。用 ON CONFLICT DO NOTHING 静默跳过，
	// 避免 GORM 把主键冲突当错误刷日志；受影响行数为 0 说明该事实已存在，直接返回原记录。
	res := s.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&rec)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		var existing ChangeEvent
		if e := s.db.Where("agent_id = ? AND id = ?", rec.AgentID, rec.ID).Limit(1).Find(&existing).Error; e == nil && existing.ID != "" {
			return &existing, nil
		}
		return nil, fmt.Errorf("change: append %s: conflict but existing row not found", rec.ID)
	}
	s.lastHash[rec.AgentID] = rec.ChainHash
	s.appendDiffLocked(&rec, ev.Diff)
	return &rec, nil
}

// appendDiffLocked 存差异正文，除非配额已满。
//
// 配额用尽时**仍然写元数据**：「某个东西变了」这件事本身就是最重要的证据，
// 为了省磁盘把它丢掉是本末倒置。
//
// 参数 Parameters:
//   - rec (*ChangeEvent): 已落库的事件。
//   - d (*Diff): 差异。
func (s *Store) appendDiffLocked(rec *ChangeEvent, d *Diff) {
	if d == nil || strings.TrimSpace(d.Body) == "" {
		return
	}
	d.Body = StoreableDiffBody(d.Body)
	if s.diffQuotaBytes > 0 {
		var used int64
		s.db.Model(&ChangeDiff{}).Select("COALESCE(SUM(LENGTH(body)),0)").Scan(&used)
		if used+int64(len(d.Body)) > s.diffQuotaBytes {
			return
		}
	}
	_ = s.db.Create(&ChangeDiff{
		AgentID: rec.AgentID, ChangeID: rec.ID, Body: d.Body,
		Truncated: d.Truncated, CreatedAt: time.Now(),
	}).Error
}

// tailHashLocked 返回某个 agent 的链尾哈希（必要时从库加载）。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//
// 返回 Returns:
//   - hash (string): 链尾哈希；该 agent 尚无记录时为空。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) tailHashLocked(agentID string) (string, error) {
	if hash, ok := s.lastHash[agentID]; ok {
		return hash, nil
	}
	var last ChangeEvent
	err := s.db.Where("agent_id = ?", agentID).
		Order("observed_at desc, created_at desc").Limit(1).Find(&last).Error
	if err != nil {
		return "", err
	}
	s.lastHash[agentID] = last.ChainHash
	return last.ChainHash, nil
}

// Filter 是变更列表的过滤条件。
type Filter struct {
	// AgentID 按 Agent 过滤（空表示全部）。
	AgentID string
	// Kind 按变更类型过滤。
	Kind string
	// Verdict 按判定结果过滤（normal / unclear / suspicious）。
	Verdict string
	// Keyword 模糊匹配对象标识与消息。
	Keyword string
	// Since 起始时间。
	Since time.Time
	// Until 结束时间。
	Until time.Time
	// Page 页码（从 1 开始）。
	Page int
	// PageSize 每页条数。
	PageSize int
}

// List 返回变更事件（仅元数据）与总数。
//
// 参数 Parameters:
//   - f (Filter): 过滤条件。
//
// 返回 Returns:
//   - events ([]ChangeEvent): 事件列表。
//   - total (int64): 满足条件的总数。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) List(f Filter) ([]ChangeEvent, int64, error) {
	query := s.db.Model(&ChangeEvent{})
	query = s.applyFilter(query, f)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, size := normalizePage(f.Page, f.PageSize)
	events := make([]ChangeEvent, 0, size)
	err := query.Order("observed_at desc, id desc").
		Offset((page - 1) * size).Limit(size).Find(&events).Error
	return events, total, err
}

// applyFilter 把过滤条件套到查询上。
//
// 参数 Parameters:
//   - query (*gorm.DB): 查询会话。
//   - f (Filter): 过滤条件。
//
// 返回 Returns:
//   - query (*gorm.DB): 套用后的查询会话。
func (s *Store) applyFilter(query *gorm.DB, f Filter) *gorm.DB {
	if f.AgentID != "" {
		query = query.Where("agent_id = ?", f.AgentID)
	}
	if f.Kind != "" {
		query = query.Where("kind = ?", f.Kind)
	}
	if f.Verdict != "" {
		// 判定结果在独立表里，用子查询过滤（避免 JOIN 后 count 失真）。
		query = query.Where("(agent_id, id) IN (?)",
			s.db.Model(&ChangeReview{}).Select("agent_id, change_id").Where("verdict = ?", f.Verdict))
	}
	if f.Keyword != "" {
		like := "%" + strings.TrimSpace(f.Keyword) + "%"
		query = query.Where("object_key ILIKE ? OR message ILIKE ? OR labels ILIKE ?", like, like, like)
	}
	if !f.Since.IsZero() {
		query = query.Where("observed_at >= ?", f.Since)
	}
	if !f.Until.IsZero() {
		query = query.Where("observed_at <= ?", f.Until)
	}
	return query
}

// Get 返回单条事件及其差异正文。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - id (string): 事件标识。
//
// 返回 Returns:
//   - event (ChangeEvent): 事件。
//   - diff (ChangeDiff): 差异正文（可能为空）。
//   - err (error): 不存在时返回 gorm.ErrRecordNotFound。
func (s *Store) Get(agentID, id string) (ChangeEvent, ChangeDiff, error) {
	var event ChangeEvent
	if err := s.db.Where("agent_id = ? AND id = ?", agentID, id).First(&event).Error; err != nil {
		return ChangeEvent{}, ChangeDiff{}, err
	}
	var diff ChangeDiff
	_ = s.db.Where("agent_id = ? AND change_id = ?", agentID, id).Limit(1).Find(&diff).Error
	return event, diff, nil
}

// ListBetween 返回时间区间内的事件（时间升序，供时间轴聚合）。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全部）。
//   - from (time.Time): 起始时间。
//   - to (time.Time): 结束时间。
//   - limit (int): 条数上限。
//
// 返回 Returns:
//   - events ([]ChangeEvent): 事件列表。
func (s *Store) ListBetween(agentID string, from, to time.Time, limit int) []ChangeEvent {
	if limit <= 0 {
		limit = 5000
	}
	query := s.db.Where("observed_at >= ? AND observed_at <= ?", from, to)
	if agentID != "" {
		query = query.Where("agent_id = ?", agentID)
	}
	events := make([]ChangeEvent, 0, 256)
	_ = query.Order("observed_at asc").Limit(limit).Find(&events).Error
	return events
}

// ChainStatus 是哈希链校验结果。
type ChainStatus struct {
	// OK 链是否完整。
	OK bool `json:"ok"`
	// Checked 校验行数。
	Checked int `json:"checked"`
	// Breaks 断点描述（最多 20 条）。
	Breaks []string `json:"breaks,omitempty"`
	// LastHash 链尾哈希。
	LastHash string `json:"lastHash,omitempty"`
}

// VerifyChain 校验某个 agent 的哈希链。
//
// 从锚点而不是从 "" 开始：否则任何一次保留策略清理之后，第一条存活记录都会
// 因为 prev_hash 指向已删除的行而让状态永久显示「链被篡改」。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全部，按 agent 分别校验后汇总）。
//   - limit (int): 最多校验行数（默认 2000）。
//
// 返回 Returns:
//   - status (ChainStatus): 校验结果。
func (s *Store) VerifyChain(agentID string, limit int) ChainStatus {
	if limit <= 0 {
		limit = 2000
	}
	agents := []string{agentID}
	if agentID == "" {
		agents = agents[:0]
		if err := s.db.Model(&ChangeEvent{}).Distinct().Pluck("agent_id", &agents).Error; err != nil {
			return ChainStatus{OK: false, Breaks: []string{"读取 Agent 列表失败: " + err.Error()}}
		}
	}
	status := ChainStatus{OK: true}
	for _, agent := range agents {
		events := make([]ChangeEvent, 0, 256)
		if err := s.db.Where("agent_id = ?", agent).
			Order("observed_at asc, created_at asc").Limit(limit).Find(&events).Error; err != nil {
			status.OK = false
			status.Breaks = append(status.Breaks, agent+": 查询失败 "+err.Error())
			continue
		}
		prev := s.chainAnchor(agent)
		deleted := s.deletedHashes(agent)
		for i := range events {
			status.Checked++
			event := events[i]
			if event.PrevHash != prev {
				// 人工删除（列表多选删除）登记过的前序哈希：缺口是已知删除造成的，不算篡改。
				if !deleted[event.PrevHash] {
					status.OK = false
					status.Breaks = append(status.Breaks, fmt.Sprintf("%s/%s: 前序哈希不匹配", agent, event.ID))
				}
			}
			if want := ChainHash(event.PrevHash, event); want != event.ChainHash {
				status.OK = false
				status.Breaks = append(status.Breaks, fmt.Sprintf("%s/%s: 内容哈希不匹配", agent, event.ID))
			}
			prev = event.ChainHash
		}
		status.LastHash = prev
	}
	if len(status.Breaks) > 20 {
		status.Breaks = status.Breaks[:20]
	}
	return status
}

// Purge 按保留期清理数据。
//
// 参数 Parameters:
//   - metaDays (int): 事件元数据保留天数（<=0 表示不清理）。
//   - diffDays (int): 差异正文保留天数（<=0 表示不清理）。
//
// 返回 Returns:
//   - removed (int64): 删除行数。
//   - err (error): 清理失败时返回非 nil。
func (s *Store) Purge(metaDays, diffDays int) (int64, error) {
	now := time.Now()
	var diffs, metas int64
	if diffDays > 0 {
		cut := now.AddDate(0, 0, -diffDays)
		res := s.db.Where("created_at < ?", cut).Delete(&ChangeDiff{})
		diffs = res.RowsAffected
	}
	if metaDays > 0 {
		cut := now.AddDate(0, 0, -metaDays)
		// 先删差异正文，避免留下孤儿行。
		var ids []string
		s.db.Model(&ChangeEvent{}).Where("observed_at < ?", cut).Pluck("id", &ids)
		if len(ids) > 0 {
			s.db.Where("change_id IN ?", ids).Delete(&ChangeDiff{})
			s.db.Where("change_id IN ?", ids).Delete(&ChangeReview{})
			s.db.Where("change_id IN ?", ids).Delete(&ChangeSnapshot{})
		}
		// 删行前先记住链在哪儿断：存活记录仍通过 prev_hash 指向它们。
		var newest ChangeEvent
		if err := s.db.Where("observed_at < ?", cut).
			Order("observed_at desc, created_at desc").Limit(1).Find(&newest).Error; err == nil && newest.ChainHash != "" {
			s.setChainAnchor(newest.AgentID, newest.ChainHash)
			// 缓存失效：链尾可能正是被删掉的那一行。
			s.mu.Lock()
			delete(s.lastHash, newest.AgentID)
			s.mu.Unlock()
		}
		res := s.db.Where("observed_at < ?", cut).Delete(&ChangeEvent{})
		metas = res.RowsAffected
	}
	return diffs + metas, nil
}

// Usage 是存储用量统计（面板展示）。
type Usage struct {
	// Events 事件条数。
	Events int64 `json:"events"`
	// Diffs 差异正文条数。
	Diffs int64 `json:"diffs"`
	// DiffBytes 差异正文总字节。
	DiffBytes int64 `json:"diffBytes"`
	// Snapshots 快照条数。
	Snapshots int64 `json:"snapshots"`
	// SnapshotBytes 快照总字节。
	SnapshotBytes int64 `json:"snapshotBytes"`
	// OldestAt 最早事件时间。
	OldestAt string `json:"oldestAt,omitempty"`
}

// maxDeleteChanges 单次批量删除允许的最大条数。
const maxDeleteChanges = 500

// ChangeKey 定位一条变更记录：事件 ID 只在单个 Agent 内唯一（复合主键），
// 所以删除必须同时带上 agentId，不能只按 ID 删。
type ChangeKey struct {
	// AgentID 所属 Agent。
	AgentID string `json:"agentId"`
	// ID 事件标识。
	ID string `json:"id"`
}

// cleanChangeKeys 清洗删除目标：去空白、去重、截断到批量上限。
func cleanChangeKeys(keys []ChangeKey) []ChangeKey {
	out := make([]ChangeKey, 0, len(keys))
	seen := make(map[ChangeKey]struct{}, len(keys))
	for _, key := range keys {
		key.AgentID = strings.TrimSpace(key.AgentID)
		key.ID = strings.TrimSpace(key.ID)
		if key.AgentID == "" || key.ID == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, key)
		if len(out) >= maxDeleteChanges {
			break
		}
	}
	return out
}

// DeleteEvents 批量删除变更记录（变更列表的多选删除）。
//
// 连带删除差异正文、复核结果、快照索引；被删行的 chain_hash 记入链元数据，
// 链校验据此把已登记删除造成的缺口视为正常缺口而不是篡改。删除链尾记录时同步
// 失效链尾缓存，避免下一条追加的事件仍指向已删除的行。
//
// 参数 Parameters:
//   - keys ([]ChangeKey): 待删除记录（agentId + id）。
//
// 返回 Returns:
//   - removed (int64): 实际删除的条数。
//   - err (error): 删除失败时返回非 nil。
func (s *Store) DeleteEvents(keys []ChangeKey) (int64, error) {
	keys = cleanChangeKeys(keys)
	if len(keys) == 0 {
		return 0, nil
	}
	idsByAgent := map[string][]string{}
	for _, key := range keys {
		idsByAgent[key.AgentID] = append(idsByAgent[key.AgentID], key.ID)
	}
	var removed int64
	affectedAgents := map[string]bool{}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		for agent, ids := range idsByAgent {
			var rows []ChangeEvent
			if err := tx.Select("id", "agent_id", "chain_hash").
				Where("agent_id = ? AND id IN ?", agent, ids).Find(&rows).Error; err != nil {
				return err
			}
			if len(rows) == 0 {
				continue
			}
			rowIDs := make([]string, 0, len(rows))
			hashes := make([]string, 0, len(rows))
			for _, row := range rows {
				rowIDs = append(rowIDs, row.ID)
				if row.ChainHash != "" {
					hashes = append(hashes, row.ChainHash)
				}
			}
			if err := tx.Where("agent_id = ? AND change_id IN ?", agent, rowIDs).Delete(&ChangeDiff{}).Error; err != nil {
				return err
			}
			if err := tx.Where("agent_id = ? AND change_id IN ?", agent, rowIDs).Delete(&ChangeReview{}).Error; err != nil {
				return err
			}
			if err := tx.Where("agent_id = ? AND change_id IN ?", agent, rowIDs).Delete(&ChangeSnapshot{}).Error; err != nil {
				return err
			}
			res := tx.Where("agent_id = ? AND id IN ?", agent, rowIDs).Delete(&ChangeEvent{})
			if res.Error != nil {
				return res.Error
			}
			removed += res.RowsAffected
			affectedAgents[agent] = true
			if err := appendDeletedHashesTx(tx, agent, hashes); err != nil {
				return err
			}
			// 某台主机的记录被删光时清掉锚点与删除登记：下一批新事件从空链重新开始。
			var left int64
			if err := tx.Model(&ChangeEvent{}).Where("agent_id = ?", agent).Count(&left).Error; err != nil {
				return err
			}
			if left == 0 {
				if err := tx.Model(&ChangeChainMeta{}).Where("agent_id = ?", agent).
					Updates(map[string]any{"anchor": "", "anchor_at": nil, "deleted_hashes": "", "updated_at": time.Now()}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if removed > 0 {
		s.mu.Lock()
		for agent := range affectedAgents {
			delete(s.lastHash, agent)
		}
		s.mu.Unlock()
	}
	return removed, nil
}

// Usage 统计存储用量。
//
// 返回 Returns:
//   - usage (Usage): 用量。
func (s *Store) Usage() Usage {
	var usage Usage
	s.db.Model(&ChangeEvent{}).Count(&usage.Events)
	s.db.Model(&ChangeDiff{}).Count(&usage.Diffs)
	s.db.Model(&ChangeDiff{}).Select("COALESCE(SUM(LENGTH(body)),0)").Scan(&usage.DiffBytes)
	s.db.Model(&ChangeSnapshot{}).Count(&usage.Snapshots)
	s.db.Model(&ChangeSnapshot{}).Select("COALESCE(SUM(size),0)").Scan(&usage.SnapshotBytes)
	var oldest ChangeEvent
	if err := s.db.Order("observed_at asc").Limit(1).Find(&oldest).Error; err == nil && oldest.ID != "" {
		usage.OldestAt = oldest.ObservedAt.Format("2006-01-02 15:04:05")
	}
	return usage
}

// EnsureChainAnchor 为历史库补齐链锚点。
//
// 没有锚点的老库可能已经清理过最早的行，于是第一条存活记录指向不存在的行，
// 后续每次校验都会报「链被篡改」，而实际上什么都没被篡改。
//
// 返回 Returns:
//   - err (error): 查询失败时返回非 nil。
func (s *Store) EnsureChainAnchor() error {
	var agents []string
	if err := s.db.Model(&ChangeEvent{}).Distinct().Pluck("agent_id", &agents).Error; err != nil {
		return err
	}
	for _, agent := range agents {
		var oldest ChangeEvent
		err := s.db.Where("agent_id = ?", agent).
			Order("observed_at asc, created_at asc").Limit(1).Find(&oldest).Error
		anchor := s.chainAnchor(agent)
		if err != nil || oldest.ID == "" {
			// 已无记录：锚点指向不存在的行，下一条 append 会看起来一开始就被篡改。
			if anchor != "" {
				s.setChainAnchor(agent, "")
			}
			continue
		}
		if oldest.PrevHash == "" {
			// 链确实从这里开始。若还留着锚点，那属于上一代数据（有人手工清过表），
			// 保留会报出并不存在的断点。
			if anchor != "" {
				s.setChainAnchor(agent, "")
			}
			continue
		}
		if anchor == "" {
			s.setChainAnchor(agent, oldest.PrevHash)
		}
	}
	return nil
}

// chainAnchor 返回某个 agent 的链锚点。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//
// 返回 Returns:
//   - anchor (string): 锚点哈希。
func (s *Store) chainAnchor(agentID string) string {
	var meta ChangeChainMeta
	if err := s.db.Where("agent_id = ?", agentID).Limit(1).Find(&meta).Error; err != nil {
		return ""
	}
	return meta.Anchor
}

// setChainAnchor 记录链锚点。失败静默：缺锚点只会让校验多报一个断点，绝不会伪造 OK。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - hash (string): 锚点哈希。
func (s *Store) setChainAnchor(agentID, hash string) {
	now := time.Now()
	// 先读后写：表里还有 DeletedHashes，不能用一个全新结构体 Save 把已登记的删除哈希抹掉。
	var meta ChangeChainMeta
	if err := s.db.Where("agent_id = ?", agentID).Limit(1).Find(&meta).Error; err != nil {
		meta = ChangeChainMeta{AgentID: agentID}
	}
	meta.AgentID = agentID
	meta.Anchor = hash
	if hash != "" {
		meta.AnchorAt = &now
	} else {
		meta.AnchorAt = nil
	}
	meta.UpdatedAt = now
	_ = s.db.Save(&meta).Error
}

// ForgetAgent 清掉某台主机的内存缓存（链尾哈希）。
//
// 删除服务器（整机清理）后调用：避免下一次 Append 仍用已删除记录的 chain_hash 作为 prev_hash。
//
// 参数 Parameters:
//   - agentID (string): 主机标识。
func (s *Store) ForgetAgent(agentID string) {
	s.mu.Lock()
	delete(s.lastHash, agentID)
	s.mu.Unlock()
}

// deletedHashes 返回某个 agent 已登记人工删除的 chain_hash 集合。
func (s *Store) deletedHashes(agentID string) map[string]bool {
	set := map[string]bool{}
	var meta ChangeChainMeta
	if err := s.db.Where("agent_id = ?", agentID).Limit(1).Find(&meta).Error; err != nil || meta.DeletedHashes == "" {
		return set
	}
	var list []string
	if err := json.Unmarshal([]byte(meta.DeletedHashes), &list); err != nil {
		return set
	}
	for _, hash := range list {
		set[hash] = true
	}
	return set
}

// maxDeletedHashes 单个 agent 最多保留的删除登记数，防止元数据无限增长。
const maxDeletedHashes = 5000

// appendDeletedHashesTx 在事务内把被删行的 chain_hash 追加进链元数据。
func appendDeletedHashesTx(tx *gorm.DB, agentID string, hashes []string) error {
	now := time.Now()
	var meta ChangeChainMeta
	if err := tx.Where("agent_id = ?", agentID).Limit(1).Find(&meta).Error; err != nil {
		meta = ChangeChainMeta{AgentID: agentID}
	}
	meta.AgentID = agentID
	existing := []string{}
	if meta.DeletedHashes != "" {
		_ = json.Unmarshal([]byte(meta.DeletedHashes), &existing)
	}
	seen := make(map[string]struct{}, len(existing))
	for _, hash := range existing {
		seen[hash] = struct{}{}
	}
	for _, hash := range hashes {
		if hash == "" {
			continue
		}
		if _, ok := seen[hash]; ok {
			continue
		}
		seen[hash] = struct{}{}
		existing = append(existing, hash)
	}
	if len(existing) > maxDeletedHashes {
		existing = existing[len(existing)-maxDeletedHashes:]
	}
	encoded, err := json.Marshal(existing)
	if err != nil {
		return err
	}
	meta.DeletedHashes = string(encoded)
	meta.UpdatedAt = now
	return tx.Save(&meta).Error
}

// ReviewsFor 批量返回事件的复核结果。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - ids ([]string): 事件标识列表。
//
// 返回 Returns:
//   - reviews (map[string]ChangeReview): 事件标识到复核结果的映射。
func (s *Store) ReviewsFor(agentID string, ids []string) map[string]ChangeReview {
	reviews := make(map[string]ChangeReview, len(ids))
	if len(ids) == 0 {
		return reviews
	}
	rows := make([]ChangeReview, 0, len(ids))
	query := s.db.Where("change_id IN ?", ids)
	if agentID != "" {
		query = query.Where("agent_id = ?", agentID)
	}
	if err := query.Find(&rows).Error; err != nil {
		return reviews
	}
	for _, row := range rows {
		reviews[row.ChangeID] = row
	}
	return reviews
}

// ReviewFor 返回单条事件的复核结果。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - changeID (string): 事件标识。
//
// 返回 Returns:
//   - review (*ChangeReview): 复核结果；不存在时返回 nil。
func (s *Store) ReviewFor(agentID, changeID string) *ChangeReview {
	var review ChangeReview
	if err := s.db.Where("agent_id = ? AND change_id = ?", agentID, changeID).
		Limit(1).Find(&review).Error; err != nil || review.ChangeID == "" {
		return nil
	}
	return &review
}

// LatestByObject 返回某个对象最近一次变更（复核「首次出现」判断用）。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - objectKey (string): 对象标识。
//   - excludeID (string): 需要排除的事件标识（通常是当前这条）。
//
// 返回 Returns:
//   - event (ChangeEvent): 最近一次变更；不存在时返回零值。
func (s *Store) LatestByObject(agentID, objectKey, excludeID string) ChangeEvent {
	var event ChangeEvent
	_ = s.db.Where("agent_id = ? AND object_key = ? AND id <> ?", agentID, objectKey, excludeID).
		Order("observed_at desc").Limit(1).Find(&event).Error
	return event
}

// CountRecentByObject 统计窗口内同一对象的变更次数（复核「反复修改」判断用）。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - objectKey (string): 对象标识。
//   - since (time.Time): 统计起点。
//   - excludeID (string): 需要排除的事件标识。
//
// 返回 Returns:
//   - count (int64): 次数。
func (s *Store) CountRecentByObject(agentID, objectKey string, since time.Time, excludeID string) int64 {
	var count int64
	s.db.Model(&ChangeEvent{}).
		Where("agent_id = ? AND object_key = ? AND observed_at > ? AND id <> ?", agentID, objectKey, since, excludeID).
		Count(&count)
	return count
}

// CountActorHistory 统计某操作者对该对象的历史变更次数。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - objectKey (string): 对象标识。
//   - actor (string): 操作者。
//   - excludeID (string): 需要排除的事件标识。
//
// 返回 Returns:
//   - count (int64): 次数。
func (s *Store) CountActorHistory(agentID, objectKey, actor, excludeID string) int64 {
	if strings.TrimSpace(actor) == "" {
		return 0
	}
	var count int64
	s.db.Model(&ChangeEvent{}).
		Where("agent_id = ? AND object_key = ? AND actor_user = ? AND id <> ?", agentID, objectKey, actor, excludeID).
		Count(&count)
	return count
}

// SaveReview 写入或更新复核结果（幂等：同一条事件重复复核不报错）。
//
// 参数 Parameters:
//   - review (*ChangeReview): 复核结果。
//
// 返回 Returns:
//   - err (error): 写入失败时返回非 nil。
func (s *Store) SaveReview(review *ChangeReview) error {
	if review == nil {
		return errors.New("复核结果为空")
	}
	return s.db.Save(review).Error
}

// SaveOffset 记录日志采集游标。
//
// 参数 Parameters:
//   - offset (*ChangeOffset): 游标。
//
// 返回 Returns:
//   - err (error): 写入失败时返回非 nil。
func (s *Store) SaveOffset(offset *ChangeOffset) error {
	if offset == nil {
		return errors.New("采集游标为空")
	}
	offset.UpdatedAt = time.Now()
	return s.db.Save(offset).Error
}

// Offset 读取日志采集游标。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - source (string): 采集来源。
//   - path (string): 文件路径。
//
// 返回 Returns:
//   - offset (ChangeOffset): 游标。
//   - found (bool): 是否存在。
func (s *Store) Offset(agentID, source, path string) (ChangeOffset, bool) {
	var offset ChangeOffset
	err := s.db.Where("agent_id = ? AND source = ? AND path = ?", agentID, source, path).
		Limit(1).Find(&offset).Error
	if err != nil || offset.AgentID == "" {
		return ChangeOffset{}, false
	}
	return offset, true
}

// IgnorePatterns 返回生效的忽略模式（含全局与指定 agent）。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//
// 返回 Returns:
//   - patterns ([]string): 模式列表。
func (s *Store) IgnorePatterns(agentID string) []string {
	rows := make([]ChangeIgnore, 0, 16)
	query := s.db.Where("agent_id = ? OR agent_id = ''", agentID)
	if err := query.Order("id").Find(&rows).Error; err != nil {
		return nil
	}
	patterns := make([]string, 0, len(rows))
	for _, row := range rows {
		patterns = append(patterns, row.Pattern)
	}
	return dedupeStrings(patterns)
}

// ListIgnore 返回全部忽略规则。
//
// 返回 Returns:
//   - rules ([]ChangeIgnore): 规则列表。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) ListIgnore() ([]ChangeIgnore, error) {
	rules := make([]ChangeIgnore, 0, 16)
	err := s.db.Order("agent_id, id").Find(&rules).Error
	return rules, err
}

// AddIgnore 新增忽略规则。
//
// 参数 Parameters:
//   - rule (*ChangeIgnore): 规则。
//
// 返回 Returns:
//   - err (error): 写入失败时返回非 nil。
func (s *Store) AddIgnore(rule *ChangeIgnore) error {
	if rule == nil {
		return errEmptyPattern
	}
	rule.CreatedAt = time.Now()
	return s.db.Create(rule).Error
}

// RemoveIgnore 删除忽略规则。
//
// 参数 Parameters:
//   - id (uint): 规则主键。
//
// 返回 Returns:
//   - err (error): 删除失败时返回非 nil。
func (s *Store) RemoveIgnore(id uint) error {
	return s.db.Where("id = ?", id).Delete(&ChangeIgnore{}).Error
}

// SaveSnapshot 写入快照索引。
//
// 参数 Parameters:
//   - snapshot (*ChangeSnapshot): 快照索引。
//
// 返回 Returns:
//   - err (error): 写入失败时返回非 nil。
func (s *Store) SaveSnapshot(snapshot *ChangeSnapshot) error {
	if snapshot == nil {
		return errors.New("快照索引为空")
	}
	snapshot.CreatedAt = time.Now()
	return s.db.Save(snapshot).Error
}

// SnapshotFor 查询某条变更的快照索引。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - changeID (string): 事件标识。
//
// 返回 Returns:
//   - snapshot (ChangeSnapshot): 快照索引。
//   - found (bool): 是否存在。
func (s *Store) SnapshotFor(agentID, changeID string) (ChangeSnapshot, bool) {
	var snapshot ChangeSnapshot
	err := s.db.Where("agent_id = ? AND change_id = ?", agentID, changeID).Limit(1).Find(&snapshot).Error
	if err != nil || snapshot.ChangeID == "" {
		return ChangeSnapshot{}, false
	}
	return snapshot, true
}

// PruneSnapshots 删除超期快照索引并返回待删文件路径。
//
// 参数 Parameters:
//   - days (int): 保留天数。
//
// 返回 Returns:
//   - paths ([]string): 需要删除的实体文件路径。
//   - err (error): 查询失败时返回非 nil。
func (s *Store) PruneSnapshots(days int) ([]string, error) {
	if days <= 0 {
		return nil, nil
	}
	cut := time.Now().AddDate(0, 0, -days)
	rows := make([]ChangeSnapshot, 0, 64)
	if err := s.db.Where("created_at < ?", cut).Find(&rows).Error; err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(rows))
	for _, row := range rows {
		paths = append(paths, row.Path)
	}
	if err := s.db.Where("created_at < ?", cut).Delete(&ChangeSnapshot{}).Error; err != nil {
		return paths, err
	}
	return paths, nil
}

// Stats 是变更统计（面板卡片用）。
type Stats struct {
	// Total 总条数。
	Total int64 `json:"total"`
	// ByKind 按类型计数。
	ByKind map[string]int64 `json:"byKind"`
	// ByVerdict 按判定计数。
	ByVerdict map[string]int64 `json:"byVerdict"`
	// Suspicious24h 近 24 小时可疑条数。
	Suspicious24h int64 `json:"suspicious24h"`
	// LastObservedAt 最近一次变更时间。
	LastObservedAt string `json:"lastObservedAt,omitempty"`
	// Usage 存储用量。
	Usage Usage `json:"usage"`
}

// Stats 统计变更数量分布。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全部）。
//   - since (time.Time): 统计起点。
//
// 返回 Returns:
//   - stats (Stats): 统计结果。
func (s *Store) Stats(agentID string, since time.Time) Stats {
	stats := Stats{
		ByKind:    make(map[string]int64, len(KindLabels)),
		ByVerdict: make(map[string]int64, 3),
		Usage:     s.Usage(),
	}
	scope := func() *gorm.DB {
		query := s.db.Model(&ChangeEvent{})
		if agentID != "" {
			query = query.Where("agent_id = ?", agentID)
		}
		return query
	}
	scope().Count(&stats.Total)

	type kindCount struct {
		Kind  string
		Total int64
	}
	kindRows := make([]kindCount, 0, len(KindLabels))
	scope().Select("kind, count(*) as total").Group("kind").Scan(&kindRows)
	for _, row := range kindRows {
		stats.ByKind[row.Kind] = row.Total
	}

	verdictQuery := s.db.Model(&ChangeReview{})
	if agentID != "" {
		verdictQuery = verdictQuery.Where("agent_id = ?", agentID)
	}
	type verdictCount struct {
		Verdict string
		Total   int64
	}
	verdictRows := make([]verdictCount, 0, 3)
	verdictQuery.Select("verdict, count(*) as total").Group("verdict").Scan(&verdictRows)
	for _, row := range verdictRows {
		stats.ByVerdict[row.Verdict] = row.Total
	}

	suspicious := s.db.Model(&ChangeReview{}).Where("verdict = ?", VerdictSuspicious)
	if agentID != "" {
		suspicious = suspicious.Where("agent_id = ?", agentID)
	}
	if !since.IsZero() {
		suspicious = suspicious.Where("reviewed_at >= ?", since)
	}
	suspicious.Count(&stats.Suspicious24h)

	var last ChangeEvent
	lastQuery := s.db.Order("observed_at desc").Limit(1)
	if agentID != "" {
		lastQuery = s.db.Where("agent_id = ?", agentID).Order("observed_at desc").Limit(1)
	}
	if err := lastQuery.Find(&last).Error; err == nil && last.ID != "" {
		stats.LastObservedAt = last.ObservedAt.Format("2006-01-02 15:04:05")
	}
	return stats
}

// CollectHealth 描述某类采集源的存活状态（面板「采集状态」卡）。
type CollectHealth struct {
	// Source 采集来源。
	Source string `json:"source"`
	// Kind 变更类型。
	Kind string `json:"kind"`
	// Label 中文名。
	Label string `json:"label"`
	// Alive 是否在产数据（近 24h 有事件）。
	Alive bool `json:"alive"`
	// Running Agent 心跳上报的采集源真实启用/运行状态（RunningKnown=false 时未知）。
	Running bool `json:"running"`
	// RunningKnown 是否拿到了 Agent 上报的源状态（旧 Agent / 离线主机为 false）。
	RunningKnown bool `json:"runningKnown"`
	// LastAt 最近一次产出时间。
	LastAt string `json:"lastAt,omitempty"`
	// Count 累计条数。
	Count int64 `json:"count"`
}

// Health 汇总各采集源健康度。
//
// 「存活」的判据是「最近 24 小时有产出」而不是「进程在跑」：变更采集是事件驱动，
// 一台安静的机器一整天没有变更是完全正常的。因此面板上要同时给出计数与最近时间，
// 让人自己判断，而不是替用户下「异常」的结论。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全部）。
//
// 返回 Returns:
//   - items ([]CollectHealth): 各源状态。
func (s *Store) Health(agentID string) []CollectHealth {
	since := time.Now().Add(-24 * time.Hour)
	sourceStatus := s.agentSourceStatus(agentID)
	items := make([]CollectHealth, 0, len(KindLabels))
	for _, kind := range []string{KindConfig, KindPackage, KindService, KindAccount, KindFirewall, KindCron} {
		item := CollectHealth{Kind: kind, Label: KindLabel(kind), Source: sourceOfKind(kind)}
		if status, ok := sourceStatus[kind]; ok {
			item.Running = status
			item.RunningKnown = true
		}
		query := s.db.Model(&ChangeEvent{}).Where("kind = ?", kind)
		if agentID != "" {
			query = query.Where("agent_id = ?", agentID)
		}
		query.Count(&item.Count)
		var last ChangeEvent
		lastQuery := s.db.Where("kind = ?", kind)
		if agentID != "" {
			lastQuery = lastQuery.Where("agent_id = ?", agentID)
		}
		if err := lastQuery.Order("observed_at desc").Limit(1).Find(&last).Error; err == nil && last.ID != "" {
			item.LastAt = last.ObservedAt.Format("2006-01-02 15:04:05")
			item.Alive = last.ObservedAt.After(since)
		}
		items = append(items, item)
	}
	return items
}

// agentSourceStatus 读取 Agent 心跳上报的六源存活状态（agents.change_sources_json）。
//
// agentID 为空（全部主机）时汇总近 5 分钟有心跳的在线主机：任一主机该源启用
// 即视为运行中；没有任何主机上报（旧 Agent / 列不存在）返回空 map（未知）。
func (s *Store) agentSourceStatus(agentID string) map[string]bool {
	out := map[string]bool{}
	if s == nil || s.db == nil {
		return out
	}
	type row struct {
		ChangeSourcesJSON string
	}
	rows := make([]row, 0, 8)
	query := s.db.Table("agents").Select("change_sources_json")
	if strings.TrimSpace(agentID) != "" {
		query = query.Where("id = ?", agentID)
	} else {
		query = query.Where("last_heartbeat_at >= ?", time.Now().Add(-5*time.Minute))
	}
	if err := query.Where("change_sources_json IS NOT NULL").Limit(200).Scan(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		if strings.TrimSpace(r.ChangeSourcesJSON) == "" {
			continue
		}
		var status map[string]bool
		if err := json.Unmarshal([]byte(r.ChangeSourcesJSON), &status); err != nil {
			continue
		}
		for kind, running := range status {
			if prev, ok := out[kind]; ok {
				out[kind] = prev || running
			} else {
				out[kind] = running
			}
		}
	}
	return out
}

// sourceOfKind 返回变更类型对应的采集来源标识。
//
// 参数 Parameters:
//   - kind (string): 变更类型。
//
// 返回 Returns:
//   - source (string): 采集来源。
func sourceOfKind(kind string) string {
	switch kind {
	case KindConfig:
		return "filewatch"
	case KindPackage:
		return "pkglog"
	case KindService:
		return "systemd"
	case KindAccount:
		return "account"
	case KindFirewall:
		return "firewall"
	case KindCron:
		return "cron"
	}
	return kind
}

// dedupeStrings 去重并去空，保持首次出现顺序。
//
// 参数 Parameters:
//   - in ([]string): 原始列表。
//
// 返回 Returns:
//   - out ([]string): 去重后的列表。
func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// orDefault 返回非空值或默认值。
//
// 参数 Parameters:
//   - value (string): 原始值。
//   - fallback (string): 默认值。
//
// 返回 Returns:
//   - result (string): 结果。
func orDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// normalizePage 收敛分页参数。
//
// 参数 Parameters:
//   - page (int): 页码。
//   - size (int): 每页条数。
//
// 返回 Returns:
//   - page (int): 收敛后的页码（最小 1）。
//   - size (int): 收敛后的条数（1~200）。
func normalizePage(page, size int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 10
	}
	if size > 200 {
		size = 200
	}
	return page, size
}

// MarshalReasons 把理由列表编码为 JSON 文本。
//
// 参数 Parameters:
//   - reasons ([]string): 理由列表。
//
// 返回 Returns:
//   - text (string): JSON 文本。
func MarshalReasons(reasons []string) string {
	if len(reasons) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(reasons)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// UnmarshalReasons 把 JSON 文本解码为理由列表。
//
// 参数 Parameters:
//   - text (string): JSON 文本。
//
// 返回 Returns:
//   - reasons ([]string): 理由列表。
func UnmarshalReasons(text string) []string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || trimmed == "[]" {
		return nil
	}
	var reasons []string
	if err := json.Unmarshal([]byte(trimmed), &reasons); err != nil {
		return nil
	}
	return reasons
}
