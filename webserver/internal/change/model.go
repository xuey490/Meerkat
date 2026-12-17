// Package change 实现「变更感知」：检测、归一化、存储与关联主机上发生过的修改。
//
// 三条设计不变量（改动前必须理解，破坏它们等于毁掉这个模块的价值）：
//
//  1. **变更是事实，不是判断**。采集器只记录「什么对象、什么时候、从什么变成什么」。
//     它是不是问题，由规则复核（review）与人工判断，绝不在这里下结论。
//  2. **变更永不触发动作**。变更事件进入事件中心时 family=change、severity=info，
//     触发层强制把这类事件降级为 shadow（见 eventcenter/engine.go 的硬降级）。
//     一次 nginx.conf 编辑是运维事实，把它升格成「攻击阶段」会让正常运维变成入侵报告。
//  3. **内容不可信**。文件正文可能含密钥与提示注入载荷；必须**先脱敏、后 diff**，
//     且正文默认不进入 Agent 提示词（只给元数据）。
//
// 与 OpsMini 的关键差异：OpsMini 是单机（change_events 无 agent_id），
// 我方是「中心 + 多 Agent」。因此所有表都带 agent_id，且**哈希链按 agent 分链**
// （prev_hash 指向同一 agent 的上一行 chain_hash）。单 agent 场景下语义退化等价。
package change

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// 变更类型常量（与前端 chip 分组、review 权重表共用）。
const (
	// KindConfig 配置文件变更。
	KindConfig = "config"
	// KindPackage 软件包安装/升级/卸载。
	KindPackage = "package"
	// KindService 服务状态变更。
	KindService = "service"
	// KindAccount 账号与权限变更。
	KindAccount = "account"
	// KindFirewall 防火墙规则变更。
	KindFirewall = "firewall"
	// KindCron 定时任务变更。
	KindCron = "cron"
)

// KindLabels 是变更类型的中文名（前端下拉与列表共用，避免前端硬编码）。
var KindLabels = map[string]string{
	KindConfig:   "配置",
	KindPackage:  "软件包",
	KindService:  "服务",
	KindAccount:  "账号",
	KindFirewall: "防火墙",
	KindCron:     "定时任务",
}

// KindLabel 返回变更类型的中文名。
//
// 参数 Parameters:
//   - kind (string): 变更类型。
//
// 返回 Returns:
//   - label (string): 中文名；未知类型原样返回。
func KindLabel(kind string) string {
	if label, ok := KindLabels[kind]; ok {
		return label
	}
	return kind
}

// 复核判定常量。
const (
	// VerdictNormal 正常（无风险信号）。
	VerdictNormal = "normal"
	// VerdictUnclear 待观察（有信号但不足以定性）。
	VerdictUnclear = "unclear"
	// VerdictSuspicious 可疑（达到可疑阈值）。
	VerdictSuspicious = "suspicious"
)

// VerdictLabels 是判定结果的中文名。
var VerdictLabels = map[string]string{
	VerdictNormal:     "正常",
	VerdictUnclear:    "待观察",
	VerdictSuspicious: "可疑",
}

// VerdictLabel 返回判定结果的中文名。
//
// 参数 Parameters:
//   - verdict (string): 判定结果。
//
// 返回 Returns:
//   - label (string): 中文名；未知值原样返回。
func VerdictLabel(verdict string) string {
	if label, ok := VerdictLabels[verdict]; ok {
		return label
	}
	return verdict
}

// 归因置信度常量。
const (
	// ConfidenceHigh 高（有明确的登录会话与命令线索）。
	ConfidenceHigh = "high"
	// ConfidenceMedium 中（有旁证）。
	ConfidenceMedium = "medium"
	// ConfidenceLow 低（仅凭时间与文件属性推测）。
	ConfidenceLow = "low"
	// ConfidenceUnknown 未知（完全没有操作者线索）。
	ConfidenceUnknown = "unknown"
	// ConfidenceInferred 推断值。
	ConfidenceInferred = "inferred"
)

// Object 是「什么被改了」。
type Object struct {
	// Type 对象类型：file / package / unit / user / rule / job。
	Type string
	// Key 对象标识：绝对路径 / 包名 / unit 名 / 用户名 / 规则标识 / cron 标识。
	Key string
	// Label 对象展示名（可为空，前端回退到 Key）。
	Label string
	// Labels 用于关联的标签（服务名、端口、域名）。
	Labels []string
}

// Actor 是「谁改的」。归因尽力而为，置信度见 ConfidenceXxx。
type Actor struct {
	// Kind 归因类型：ssh_session / panel / agent / cron / package_manager / system / unknown。
	Kind string
	// User 操作系统用户。
	User string
	// IP 来源地址（已知时）。
	IP string
	// How 操作方式：vim / sed / apt / systemctl / panel …
	How string
	// Confidence 置信度。
	Confidence string
}

// Diff 描述变更的形状，不携带完整正文。
type Diff struct {
	// Changed 内容是否真的变了（touch/chmod/备份还原 不应产生事件）。
	Changed bool
	// Added 新增行数。
	Added int
	// Removed 删除行数。
	Removed int
	// Fields 变化的键名（已脱敏，只取 key 名不取值）。
	Fields []string
	// HashFrom 变更前内容哈希。
	HashFrom string
	// HashTo 变更后内容哈希。
	HashTo string
	// Body 已脱敏的 unified diff 正文（单独存储）。
	Body string
	// Truncated 是否因超限被截断。
	Truncated bool
}

// Event 是采集器产出的内存事件（落库前形态）。
type Event struct {
	// AgentID 所属 Agent（我方多机架构新增；OpsMini 单机无此字段）。
	AgentID string
	// Kind 变更类型。
	Kind string
	// Source 采集来源：filewatch / pkglog / systemd / account / firewall / cron。
	Source string
	// Object 变更对象。
	Object Object
	// Actor 操作者归因。
	Actor Actor
	// Diff 变更形状。
	Diff *Diff
	// At 变更发生时间。
	At time.Time
	// Message 人读摘要（采集器可覆盖默认 Summary）。
	Message string
}

// NewEvent 构造带默认值的事件。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - kind (string): 变更类型。
//   - source (string): 采集来源。
//   - obj (Object): 变更对象。
//   - at (time.Time): 变更时间。
//
// 返回 Returns:
//   - event (Event): 事件。
func NewEvent(agentID, kind, source string, obj Object, at time.Time) Event {
	return Event{
		AgentID: agentID,
		Kind:    kind,
		Source:  source,
		Object:  obj,
		At:      at,
		Actor:   Actor{Kind: "unknown", Confidence: ConfidenceUnknown},
	}
}

// Fingerprint 是变更对象的归一化身份，用于趋势聚合（「这个文件本月改了 12 次」）。
//
// 返回 Returns:
//   - fingerprint (string): 形如 "change.config:/etc/ssh/sshd_config"。
func (e Event) Fingerprint() string {
	return fmt.Sprintf("change.%s:%s", e.Kind, e.Object.Key)
}

// DedupKey 把同一对象在 10 分钟桶内的重复变更折叠为同一条。
//
// 返回 Returns:
//   - key (string): 去重键。
func (e Event) DedupKey() string {
	return fmt.Sprintf("%s:%d", e.Fingerprint(), e.At.Truncate(10*time.Minute).Unix())
}

// Summary 返回事件列表里的一行人读消息。
//
// 返回 Returns:
//   - message (string): 摘要文本。
func (e Event) Summary() string {
	switch e.Kind {
	case KindConfig:
		if e.Diff != nil && e.Diff.Changed {
			return fmt.Sprintf("%s 被修改（+%d −%d）", baseName(e.Object.Key), e.Diff.Added, e.Diff.Removed)
		}
		return fmt.Sprintf("%s 被修改", baseName(e.Object.Key))
	case KindPackage:
		return fmt.Sprintf("软件包变更：%s", e.Object.Key)
	case KindService:
		return fmt.Sprintf("服务状态变更：%s", e.Object.Key)
	case KindAccount:
		return fmt.Sprintf("账号/权限变更：%s", e.Object.Key)
	case KindFirewall:
		return "防火墙规则变更"
	case KindCron:
		return fmt.Sprintf("定时任务变更：%s", e.Object.Key)
	}
	return fmt.Sprintf("%s 变更：%s", e.Kind, e.Object.Key)
}

// ID 由去重键 + 精确时间派生，保证「同一次检测重试」不产生重复行，
// 而「同一文件在不同时间桶的两次修改」得到不同 id。
//
// 返回 Returns:
//   - id (string): 形如 "chg_1a2b3c4d5e6f7a8b"。
func (e Event) ID() string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", e.DedupKey(), e.At.UnixNano())))
	return "chg_" + hex.EncodeToString(h[:8])
}

// ChainHash 计算一行的防篡改哈希。
//
// **哈希输入集合必须与 OpsMini 保持一致**（prev/id/kind/object_key/hash_from/
// hash_to/added/removed/at），否则两边 VerifyChain 语义不同，迁移后无法对账。
// 这也解释了为什么本模块刻意不做「时间桶合并」：合并要改 hash_to/added/removed，
// 而这些字段参与摘要，改一行就会让后续所有行校验失败。
//
// 参数 Parameters:
//   - prev (string): 同一 agent 上一行的 chain_hash。
//   - ev (ChangeEvent): 事件行。
//
// 返回 Returns:
//   - hash (string): 十六进制 sha256。
func ChainHash(prev string, ev ChangeEvent) string {
	payload := strings.Join([]string{
		prev,
		ev.ID,
		ev.Kind,
		ev.ObjectKey,
		ev.HashFrom,
		ev.HashTo,
		fmt.Sprintf("%d", ev.Added),
		fmt.Sprintf("%d", ev.Removed),
		fmt.Sprintf("%d", ev.ObservedAt.Unix()),
	}, "|")
	h := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(h[:])
}

// baseName 取路径的最后一段。
//
// 参数 Parameters:
//   - p (string): 路径。
//
// 返回 Returns:
//   - name (string): 最后一段；无分隔符时原样返回。
func baseName(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 && i < len(p)-1 {
		return p[i+1:]
	}
	return p
}
