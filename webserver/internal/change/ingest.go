package change

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// 中心侧摄入：把 Agent 上报的感知信号转成变更事实。
//
// 为什么在 webserver 消费而不是 Collector：Collector 只负责把信号写进
// ec_signal_queue（薄管道），变更事实层完全在中心侧。这样 Collector 不需要
// 知道 change_events 的哈希链、脱敏、复核，符合「PG 存元数据」的分工（R8）。
//
// 协议零变更：信号沿用既有 PerceptionSignal，actor / fields / labels 放在
// evidence_json 里，这里解析后落独立列。好处是客户端与服务端可以独立发版，
// 不必为省一次 JSON 解析去触发 R7（proto 唯一源）的三方同步。

// SignalInput 是一条待摄入的变更信号（与 eventcenter.PerceptionQueueRow 解耦）。
//
// 用独立结构体而不是直接引用事件中心的表模型：事实层不该依赖信号层的表结构，
// 那边改字段名不应该编译到这边来。
type SignalInput struct {
	// AgentID 上报主机。
	AgentID string
	// Kind 信号大类（change / file / …）。
	Kind string
	// Family 事件场景（change / auth.anomaly / …）。
	Family string
	// Fingerprint 稳定指纹，形如 "change.config:/etc/ssh/sshd_config"。
	Fingerprint string
	// Subject 对象标识（文件路径 / 包名 / unit 名 / 账户名）。
	Subject string
	// Message 人读描述。
	Message string
	// EvidenceJSON 证据元数据（含 actor / fields / labels / diff 摘要）。
	EvidenceJSON string
	// Tags 逗号分隔标签。
	Tags string
	// Severity 等级。
	Severity string
	// ObservedAt 客户机观测时间。
	ObservedAt time.Time
}

// IsChangeSignal 判断一条信号是否属于变更类。
//
// 判据同时看 family 与 kind：采集器可能把变更报成 family=change、kind=change，
// 也可能用更具体的 kind（file）。只认 family 会漏掉后一种。
//
// 参数 Parameters:
//   - family (string): 事件场景。
//   - kind (string): 信号大类。
//
// 返回 Returns:
//   - isChange (bool): 是否变更类。
func IsChangeSignal(family, kind string) bool {
	return strings.EqualFold(strings.TrimSpace(family), "change") ||
		strings.EqualFold(strings.TrimSpace(kind), "change")
}

// changeEvidence 是 evidence_json 里与变更相关的字段。
//
// 全部可选：老版本 Agent 只上报 body/added/removed/actor，新版本补 fields/labels。
// 解析时缺什么就用默认值，不能因为一个字段缺失就丢掉整条变更事实。
type changeEvidence struct {
	// Kind 更具体的变更类型（config / package / service / account / firewall / cron）。
	Kind string `json:"changeKind"`
	// ObjectType 对象类型。
	ObjectType string `json:"objectType"`
	// ObjectLabel 对象展示名。
	ObjectLabel string `json:"objectLabel"`
	// Actor 操作者归因。
	Actor struct {
		Kind       string `json:"kind"`
		User       string `json:"user"`
		IP         string `json:"ip"`
		How        string `json:"how"`
		Confidence string `json:"confidence"`
	} `json:"actor"`
	// Fields 变化的键名（只取名不取值）。
	Fields []string `json:"fields"`
	// Labels 标签。
	Labels []string `json:"labels"`
	// Added 新增行数。
	Added int `json:"added"`
	// Removed 删除行数。
	Removed int `json:"removed"`
	// HashFrom 变更前哈希。
	HashFrom string `json:"hashFrom"`
	// HashTo 变更后哈希。
	HashTo string `json:"hashTo"`
	// HashFromLegacy 变更前哈希（Agent 侧历史命名 hash_from）。
	//
	// 同时支持两种命名是刻意的：Agent 已经在发 snake_case，而中心侧新代码
	// 用 camelCase 更符合 Go 的 JSON 习惯。两边都认，升级顺序就不再重要。
	HashFromLegacy string `json:"hash_from"`
	// HashToLegacy 变更后哈希（Agent 侧历史命名 hash_to）。
	HashToLegacy string `json:"hash_to"`
	// AddedLegacy 新增行数（兼容字段，命名与 camelCase 相同，无需别名）。
	// PathLegacy 文件路径（Agent 侧放在 path，这里统一读）。
	// Body 已脱敏的差异正文。
	Body string `json:"body"`
	// Truncated 正文是否被截断。
	Truncated bool `json:"truncated"`
	// Source 采集来源。
	Source string `json:"source"`
	// Path 文件路径（部分采集器放在这里而不是 subject）。
	Path string `json:"path"`
	// SnapshotID 变更前快照标识（Agent 本机保存后随证据上报；为空表示无快照）。
	SnapshotID string `json:"snapshotId"`
	// SnapshotSize 变更前快照字节数（展示/统计用）。
	SnapshotSize int64 `json:"snapshotSize"`
}

// Ingest 把一条变更信号转成变更事实并落库，随后执行规则复核。
//
// 幂等：同一信号重复上报只会命中已存在的行（Append 内部按 ID 判重）。
//
// 参数 Parameters:
//   - input (SignalInput): 变更信号。
//
// 返回 Returns:
//   - event (*ChangeEvent): 落库后的事件；非变更信号或被忽略规则过滤时返回 nil。
//   - review (*ChangeReview): 规则复核结果（未复核时为 nil）。
//   - err (error): 写入失败时返回非 nil。
func (s *Service) Ingest(input SignalInput) (*ChangeEvent, *ChangeReview, error) {
	if !IsChangeSignal(input.Family, input.Kind) {
		return nil, nil, nil
	}
	if strings.TrimSpace(input.AgentID) == "" {
		return nil, nil, fmt.Errorf("变更信号缺少 agent_id")
	}

	evidence := changeEvidence{}
	if raw := strings.TrimSpace(input.EvidenceJSON); raw != "" {
		// 解析失败不丢事实：正文与结构化字段缺失时，subject + message 仍然构成一条可读的变更。
		_ = json.Unmarshal([]byte(raw), &evidence)
	}

	objectKey := strings.TrimSpace(input.Subject)
	if objectKey == "" {
		objectKey = strings.TrimSpace(evidence.Path)
	}
	if objectKey == "" {
		return nil, nil, fmt.Errorf("变更信号缺少对象标识（subject 与 evidence.path 均为空）")
	}
	// 用户忽略规则（中心侧兜底）：Agent 文件源已过滤一遍，这里覆盖非文件源与
	// 旧版本 Agent；硬黑名单在采集端代码级屏蔽，不在此列。
	for _, pattern := range s.store.IgnorePatterns(input.AgentID) {
		if MatchGlob(pattern, objectKey) {
			return nil, nil, nil
		}
	}

	kind := resolveKind(evidence.Kind, input.Fingerprint, input.Kind)
	source := strings.TrimSpace(evidence.Source)
	if source == "" {
		source = sourceOfKind(kind)
	}

	event := NewEvent(input.AgentID, kind, source, Object{
		Type:   orDefault(evidence.ObjectType, objectTypeOf(kind)),
		Key:    objectKey,
		Labels: evidence.Labels,
	}, input.ObservedAt)
	if event.At.IsZero() {
		event.At = time.Now()
	}
	event.Actor = Actor{
		Kind:       evidence.Actor.Kind,
		User:       evidence.Actor.User,
		IP:         evidence.Actor.IP,
		How:        evidence.Actor.How,
		Confidence: orDefault(evidence.Actor.Confidence, ConfidenceUnknown),
	}
	event.Object.Label = evidence.ObjectLabel
	event.Message = strings.TrimSpace(input.Message)

	// 标签：signal.tags 与 evidence.labels 取并集。前者是事件中心的通用标签，
	// 后者是变更模块的语义标签（persistence / sudo / nopassword / suspicious_command）。
	event.Object.Labels = dedupeStrings(append(append([]string{}, splitComma(input.Tags)...), evidence.Labels...))

	hashFrom := orDefault(evidence.HashFrom, evidence.HashFromLegacy)
	hashTo := orDefault(evidence.HashTo, evidence.HashToLegacy)
	// 服务端二次脱敏/注入中和（纵深防御：不信任 Agent 上报的正文）。
	body, _, filtered := SanitizeText(evidence.Body)
	if filtered > 0 {
		body += "\n(已过滤可疑提示文本)\n"
	}
	body = StoreableDiffBody(body)
	if body != "" || hashFrom != "" || hashTo != "" {
		event.Diff = &Diff{
			Changed:   hashFrom != hashTo || evidence.Added > 0 || evidence.Removed > 0,
			Added:     evidence.Added,
			Removed:   evidence.Removed,
			Fields:    evidence.Fields,
			HashFrom:  hashFrom,
			HashTo:    hashTo,
			Body:      body,
			Truncated: evidence.Truncated,
		}
	}

	record, err := s.store.Append(event)
	if err != nil {
		return nil, nil, err
	}

	// 快照索引：Agent 已在本地保存变更前快照并随证据上报 snapshotId；
	// 中心只存索引（不搬运正文），回滚时下发 Agent 按 snapshotId 写回。
	if record.ID != "" && strings.TrimSpace(evidence.SnapshotID) != "" && !IsBlocked(objectKey, nil) {
		_ = s.store.SaveSnapshot(&ChangeSnapshot{
			AgentID:   input.AgentID,
			ChangeID:  record.ID,
			ObjectKey: objectKey,
			Path:      strings.TrimSpace(evidence.SnapshotID),
			Size:      evidence.SnapshotSize,
			SHA256:    hashFrom,
		})
	}

	// 复核失败不阻断摄入：判定缺失只是列表里少一个徽标，
	// 而丢掉一条变更事实是不可恢复的。
	var review *ChangeReview
	if s.reviewer != nil && record.ID != "" {
		if result, reviewErr := s.reviewer.Review(event, record.ID); reviewErr != nil {
			s.logger.Warn("变更复核失败", "change_id", record.ID, "error", reviewErr)
		} else {
			review = &result
		}
	}
	return record, review, nil
}

// resolveKind 推导变更类型。
//
// 优先级：evidence 里显式的 changeKind > fingerprint 的 "change.<kind>:" 前缀 > 信号 kind。
// 三条来源依次回退，任何一条可用就不必猜。
//
// 参数 Parameters:
//   - explicit (string): evidence 里的显式类型。
//   - fingerprint (string): 稳定指纹。
//   - signalKind (string): 信号大类。
//
// 返回 Returns:
//   - kind (string): 变更类型。
func resolveKind(explicit, fingerprint, signalKind string) string {
	if kind := strings.TrimSpace(explicit); kind != "" && KindLabels[kind] != "" {
		return kind
	}
	// 指纹形如 "change.config:/etc/passwd"。
	if strings.HasPrefix(fingerprint, "change.") {
		rest := strings.TrimPrefix(fingerprint, "change.")
		if idx := strings.IndexByte(rest, ':'); idx > 0 {
			if kind := rest[:idx]; KindLabels[kind] != "" {
				return kind
			}
		}
	}
	if kind := strings.TrimSpace(signalKind); KindLabels[kind] != "" {
		return kind
	}
	return KindConfig
}

// objectTypeOf 返回变更类型对应的对象类型。
//
// 参数 Parameters:
//   - kind (string): 变更类型。
//
// 返回 Returns:
//   - objectType (string): 对象类型。
func objectTypeOf(kind string) string {
	switch kind {
	case KindConfig:
		return "file"
	case KindPackage:
		return "package"
	case KindService:
		return "unit"
	case KindAccount:
		return "user"
	case KindFirewall:
		return "rule"
	case KindCron:
		return "job"
	}
	return "file"
}

// splitComma 把逗号分隔串切成列表。
//
// 参数 Parameters:
//   - raw (string): 原始串。
//
// 返回 Returns:
//   - items ([]string): 去空后的列表。
func splitComma(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			items = append(items, value)
		}
	}
	return items
}
