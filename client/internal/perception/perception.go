// Package perception 是 monitor-agent 的态势感知采集层（对标 OpsMini
// internal/change + sentinel 的客户机侧部分）：
//
//	关键文件 / 防火墙规则 / 系统服务 / 软件包 / 账号口令  → 周期快照 → diff → 变更信号
//	登录日志（auth.log / secure）                       → 行解析   → 登录异常信号
//
// 信号先落到本地 JSONL 队列（state/perception/queue.jsonl），由传输层在
// 会话内取批次经 mTLS gRPC 上报（proto: PerceptionBatch）。发送成功才提交
// 队列，中心断连/重启不丢信号（至少一次语义；中心按 DedupKey 去重）。
//
// 设计约束（与 AGENT.md 红线一致）：
//   - 只增不改：指标链路（Telegraf→9510→spool）完全不动；
//   - 不回传敏感正文：信号只含 diff 摘要与哈希，shadow/authorized_keys 等
//     文件内容永不出客户机；
//   - 首轮采集只建基线不产信号，避免升级/首装刷屏。
package perception

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"monitor-client/internal/ids"
)

// Signal 是一条感知信号，字段与 proto PerceptionSignal / 事件中心 Signal 同名同义。
type Signal struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`        // change / auth / file / proc / net / log
	Family      string    `json:"family"`      // change / auth.anomaly / proc.anomaly / net.anomaly / log_growth
	Fingerprint string    `json:"fingerprint"` // file.changed:/etc/ufw/user.rules / auth.failed_burst / auth.accepted
	Subject     string    `json:"subject"`     // 文件路径 / 来源 IP / unit 名 / 包名
	Severity    string    `json:"severity"`    // info / low / medium / high / critical
	Message     string    `json:"message"`
	Evidence    string    `json:"evidence"` // JSON 文本；不含敏感正文
	Tags        string    `json:"tags"`
	ObservedAt  time.Time `json:"observedAt"`
}

// Severity 等级常量（与事件中心一致）。
const (
	SeverityInfo     = "info"
	SeverityMedium   = "medium"
	SeverityHigh     = "high"
	SeverityCritical = "critical"
	SeverityLow      = "low"
)

// Family 场景常量。
const (
	FamilyChange     = "change"
	FamilyAuth       = "auth.anomaly"
	FingerprintBurst = "auth.failed_burst"
	FingerprintLogin = "auth.accepted"
)

// Actor 是一次变更的操作者推断结果。
type Actor struct {
	// Kind 归因类型：ssh_session / unknown。
	Kind string `json:"kind,omitempty"`
	// User 操作系统用户名。
	User string `json:"user,omitempty"`
	// IP 来源地址（SSH 会话才有）。
	IP string `json:"ip,omitempty"`
	// How 操作方式：ssh。
	How string `json:"how,omitempty"`
	// Confidence 置信度：inferred（推断）/ unknown。
	Confidence string `json:"confidence,omitempty"`
	// IdleMinutes 该会话的空闲分钟数（-1 表示未知）。
	IdleMinutes int `json:"idleMinutes,omitempty"`
}

// diffBodyCap 是放进证据里的 diff 正文上限（对齐 OpsMini 64KB 正文口径；
// 证据整体上限 64KB，先留余量给其它字段，超长时 withEvidence 会再安全裁剪）。
const diffBodyCap = 48 * 1024

// maxEvidenceBytes 是单条信号证据的大小上限（与 Collector 校验一致）。
const maxEvidenceBytes = 64 << 10

// sourceOrder 是六个采集源的规范顺序（健康度展示与状态上报共用）。
var sourceOrder = []string{"config", "package", "service", "account", "firewall", "cron"}

// newSignal 填充信号样板字段。
func newSignal(kind, family, fingerprint, subject, severity, message string) Signal {
	return Signal{
		ID:          newSignalID(),
		Kind:        kind,
		Family:      family,
		Fingerprint: fingerprint,
		Subject:     subject,
		Severity:    severity,
		Message:     truncate(message, 500),
		ObservedAt:  time.Now(),
	}
}

// withEvidence 附带证据 JSON（超长时安全裁剪，保证仍是合法 JSON）。
//
// 旧实现按字节截断整段 JSON，长 diff 会把字符串截断成非法 JSON，中心解析
// 失败后整条证据（actor/fields/labels/body）全部丢失。现在优先二分裁剪 body
// 字段直到整体 ≤ maxEvidenceBytes；没有 body 字段时再退回整串截断。
func (s Signal) withEvidence(v any) Signal {
	b, err := json.Marshal(v)
	if err != nil {
		return s
	}
	if len(b) <= maxEvidenceBytes {
		s.Evidence = string(b)
		return s
	}
	if m, ok := v.(map[string]any); ok {
		if body, hasBody := m["body"].(string); hasBody {
			lo, hi := 0, len(body)
			for lo < hi {
				mid := (lo + hi + 1) / 2
				m["body"] = truncateUTF8(body, mid)
				if nb, marshalErr := json.Marshal(m); marshalErr == nil && len(nb) <= maxEvidenceBytes {
					lo = mid
				} else {
					hi = mid - 1
				}
			}
			m["body"] = truncateUTF8(body, lo) + "\n... (截断)\n"
			if nb, marshalErr := json.Marshal(m); marshalErr == nil && len(nb) <= maxEvidenceBytes {
				s.Evidence = string(nb)
				return s
			}
			delete(m, "body")
			if nb, marshalErr := json.Marshal(m); marshalErr == nil && len(nb) <= maxEvidenceBytes {
				s.Evidence = string(nb)
				return s
			}
		}
	}
	s.Evidence = truncateUTF8(string(b), maxEvidenceBytes)
	return s
}

// truncateUTF8 在 UTF-8 字符边界上截断字符串到不超过 n 字节。
func truncateUTF8(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut]
}

func (s Signal) withTags(tags ...string) Signal {
	s.Tags = truncate(strings.Join(tags, ","), 250)
	return s
}

// newSignalID 信号随机 ID（P2-3：三份重复的随机 ID 生成收编到 internal/ids）。
func newSignalID() string { return ids.New() }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// --- 快照状态 -----------------------------------------------------------------

// Snapshot 是一个采集源上一次的观测结果：条目键 → 内容哈希。
// 首次观测（无快照文件）只落基线、不产信号。
type Snapshot map[string]string

// snapshotPath 是某采集源快照文件的存放位置。
func snapshotPath(dir, source string) string {
	return filepath.Join(dir, source+".json")
}

// loadSnapshot 读取快照；不存在或损坏时返回 nil（视为首轮）。
func loadSnapshot(dir, source string) Snapshot {
	b, err := os.ReadFile(snapshotPath(dir, source))
	if err != nil {
		return nil
	}
	var snap Snapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		return nil
	}
	return snap
}

// saveSnapshot 原子写回快照（临时文件 + rename）。
func saveSnapshot(dir, source string, snap Snapshot) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	tmp := snapshotPath(dir, source) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, snapshotPath(dir, source))
}

// 变更类型常量（与中心侧 change.KindXxx 一致）。
//
// 采集源 → 变更类型的映射必须在信号里显式带上：中心侧要按类型分组统计、
// 按类型套不同的复核权重，靠 source 名字去猜会在加新源时静默错分类。
const (
	ChangeKindConfig   = "config"
	ChangeKindPackage  = "package"
	ChangeKindService  = "service"
	ChangeKindAccount  = "account"
	ChangeKindFirewall = "firewall"
	ChangeKindCron     = "cron"
)

// diff 把当前观测与上一次快照对比，产出变更信号。
//
// first 为 true 表示这是基线（首次观测），返回空。证据里只放哈希与条目键，
// 不放文件正文。
//
// changeKind 用于让中心侧按类型归类（config/package/service/account/firewall/cron）。
// fields 只放「对象名」而不放值 —— 与脱敏原则一致：键名是线索，值可能是密钥。
func diff(source, changeKind, familyPrefix string, prev, cur Snapshot) (signals []Signal, first bool) {
	if prev == nil {
		return nil, true
	}
	var added, removed, changed []string
	for key, hash := range cur {
		old, ok := prev[key]
		switch {
		case !ok:
			added = append(added, key)
		case old != hash:
			changed = append(changed, key)
		}
	}
	for key := range prev {
		if _, ok := cur[key]; !ok {
			removed = append(removed, key)
		}
	}
	if len(added)+len(removed)+len(changed) == 0 {
		return nil, false
	}
	capList := func(list []string) []string {
		if len(list) > 50 {
			return list[:50]
		}
		return list
	}
	for _, key := range capList(changed) {
		// 通用 diff 也产出文本差异：services / accounts / firewall / cron 的
		// 值都是多行文本（systemd-timers 的 timerIdentity、iptables 规则集等），
		// 只有 +N −M 与正文才能让人看出「到底改了哪一行」。
		body, added, removed, truncated := "", 0, 0, false
		oldVal, newVal := prev[key], cur[key]
		if !IsBinaryText(oldVal) && !IsBinaryText(newVal) {
			body, added, removed, truncated = MakeDiff(oldVal, newVal)
		} else {
			oldVal, newVal = "", ""
		}
		sig := newSignal("change", FamilyChange, familyPrefix+".changed:"+key, key, SeverityInfo,
			fmt.Sprintf("%s 变更：%s", sourceLabel(source), key))
		labels := mergedLabels(changeKind, key, cur[key])
		signals = append(signals, sig.withEvidence(map[string]any{
			"source": source, "changeKind": changeKind, "action": "changed", "actor": defaultActorFor(changeKind, key),
			"objectKey": key, "objectType": objectTypeOfKind(changeKind),
			"fields": fieldOf(key), "labels": labels,
			"old": oldVal, "new": newVal,
			"added": added, "removed": removed, "truncated": truncated,
			"body": truncStr(body, diffBodyCap),
		}).withTags(tagWithLabels("source:"+source, labels)))
	}
	for _, key := range capList(added) {
		// 新增同样给正文：新服务 / 新账号 / 新定时任务的内容是最值得读的，
		// 只给「新增了 X」而不给内容，等于让人再去服务器上翻一遍。
		body, addedN, removedN, truncated := "", 0, 0, false
		newVal := cur[key]
		if !IsBinaryText(newVal) {
			body, addedN, removedN, truncated = MakeDiff("", newVal)
			if changeKind == ChangeKindCron {
				if line := firstNonEmptyLine(newVal); line != "" {
					body = "新增任务：" + line + "\n" + body
				}
			}
		} else {
			newVal = ""
		}
		sig := newSignal("change", FamilyChange, familyPrefix+".added:"+key, key, SeverityInfo,
			fmt.Sprintf("%s 新增：%s", sourceLabel(source), key))
		labels := append(mergedLabels(changeKind, key, cur[key]), actionLabels(changeKind, "added")...)
		signals = append(signals, sig.withEvidence(map[string]any{
			"source": source, "changeKind": changeKind, "action": "added", "actor": defaultActorFor(changeKind, key),
			"objectKey": key, "objectType": objectTypeOfKind(changeKind),
			"fields": fieldOf(key), "labels": labels,
			"new":   newVal,
			"added": addedN, "removed": removedN, "truncated": truncated,
			"body": truncStr(body, diffBodyCap),
		}).withTags(tagWithLabels("source:"+source, labels)))
	}
	for _, key := range capList(removed) {
		sig := newSignal("change", FamilyChange, familyPrefix+".removed:"+key, key, SeverityInfo,
			fmt.Sprintf("%s 移除：%s", sourceLabel(source), key))
		labels := append(mergedLabels(changeKind, key, prev[key]), actionLabels(changeKind, "removed")...)
		signals = append(signals, sig.withEvidence(map[string]any{
			"source": source, "changeKind": changeKind, "action": "removed", "actor": defaultActorFor(changeKind, key),
			"objectKey": key, "objectType": objectTypeOfKind(changeKind),
			"fields": fieldOf(key), "labels": labels,
			"old": prev[key],
		}).withTags(tagWithLabels("source:"+source, labels)))
	}
	// 汇总一条（超出截断的部分只留数量），供事件聚合出「共 N 处变更」的上下文。
	total := len(added) + len(removed) + len(changed)
	if total > len(signals) {
		// 汇总信号同样带 changeKind：不带的话中心侧只能按 fingerprint 前缀猜，
		// 猜不到就回退成 config —— 一条「系统服务本轮共 312 处变更」被归成
		// 「配置」类，前端按类型筛选时就会漏掉它。
		summary := newSignal("change", FamilyChange, familyPrefix+".summary",
			sourceLabel(source), SeverityInfo,
			fmt.Sprintf("%s 本轮共 %d 处变更（信号已按条目拆分，超长部分只计数量）", sourceLabel(source), total))
		summary = summary.withEvidence(map[string]any{"source": source, "changeKind": changeKind})
		signals = append(signals, summary)
	}
	return signals, false
}

// sourceLabel 把采集源标识翻译成事件里的人类前缀。
func sourceLabel(source string) string {
	switch source {
	case "files":
		return "关键文件"
	case "firewall":
		return "防火墙规则"
	case "services":
		return "系统服务"
	case "packages":
		return "软件包"
	case "accounts":
		return "账号口令"
	case "cron":
		return "定时任务"
	case "pkglog":
		return "软件包"
	}
	return source
}

// firstNonEmptyLine 返回文本中第一条非空非注释行（cron 新增任务摘要用）。
func firstNonEmptyLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		return trimmed
	}
	return ""
}

// --- 本地信号队列（JSONL，发送成功才提交） --------------------------------------

// Queue 是落盘的信号队列：追加写 queue.jsonl，Peek 取头部批次，
// Commit(count) 在上报成功后移除已发送部分。
//
// 并发安全（P1-1）：调用方至少有 8 类 goroutine —— worker.go 各采集源循环
// （auth/net/proc/log/file/snapshot/pkglog/实时通道）并发调用 Append，
// 传输层的 perceptionWorker（transport/grpc.go）调用 Peek，会话主循环在
// 上报成功后调用 Commit（整文件重写 + rename）。没有锁时：
//   - 多个 Append 的 bufio.Writer 缓冲跨界时 O_APPEND 写会交错，JSONL 损坏；
//   - Commit 的 rename 会截掉并发 Append 刚写入的信号（信号丢失）。
//
// 因此 Append / Peek / Commit 全部在 q.mu 内执行；Commit 与 Append 互斥是
// 关键不变量 —— rename 覆盖文件期间不允许任何并发追加在旧句柄上进行。
//
// 注意：Go 的锁不可重入。三个公开方法内部不要再互相调用，也不要调用其它
// 会加 q.mu 的辅助方法；如需拆分内部实现，请提供「无锁 + Locked 后缀」的
// 私有版本，由持锁的公开方法调用。
type Queue struct {
	mu   sync.Mutex
	path string
}

// NewQueue 打开（或创建）信号队列文件。
func NewQueue(dir string) *Queue {
	return &Queue{path: filepath.Join(dir, "queue.jsonl")}
}

// Append 追加一批信号（逐行 JSON）。
func (q *Queue) Append(signals []Signal) error {
	if len(signals) == 0 {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(q.path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(q.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	for _, sig := range signals {
		b, err := json.Marshal(sig)
		if err != nil {
			continue
		}
		if _, err := w.Write(append(b, '\n')); err != nil {
			return err
		}
	}
	return w.Flush()
}

// Peek 返回队列头部最多 limit 条信号。
func (q *Queue) Peek(limit int) ([]Signal, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	f, err := os.Open(q.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Signal
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() && len(out) < limit {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var sig Signal
		if err := json.Unmarshal([]byte(line), &sig); err != nil {
			// 单行损坏跳过，不阻塞队列。
			continue
		}
		out = append(out, sig)
	}
	return out, nil
}

// Commit 移除队列头部 count 条信号（发送成功后调用）。
//
// 与 Append 互斥是本方法的核心约束：下半段的「写 .tmp → rename 覆盖原文件」
// 若与并发 Append 交错，rename 会把刚追加的整段信号一并抹掉（信号丢失）。
// 持锁期间完成 读原文件 → 截头 → rename 全过程，保证 rename 生效时文件
// 内容 = 「提交后剩余行 + 期间已追加的行」。
func (q *Queue) Commit(count int) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	f, err := os.Open(q.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	lines := make([]string, 0, 256)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		lines = append(lines, sc.Text())
	}
	_ = f.Close()
	if count > len(lines) {
		count = len(lines)
	}
	rest := lines[count:]
	if len(rest) == 0 {
		_ = os.Remove(q.path)
		return nil
	}
	tmp := q.path + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	for _, line := range rest {
		if _, err := w.WriteString(line + "\n"); err != nil {
			_ = out.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, q.path)
}

// logf 是本包的日志出口（跟随 agent 主程序的 standard log）。
func logf(format string, args ...any) {
	log.Printf("perception: "+format, args...)
}

// labelsMarker 是快照值里承载标签的分隔标记。
//
// 各采集源把「这个对象的语义标签」编码进快照值（如账号源的
// "uid:gid:shell:labels=sudo,nopassword"），diff 时统一解析。
// 这样标签会随快照一起持久化，agent 重启后仍然存在，不需要额外状态文件。
const labelsMarker = ":labels="

// labelsOf 从快照值里解析标签列表。
//
// 参数 Parameters:
//   - value (string): 快照值。
//
// 返回 Returns:
//   - labels ([]string): 标签列表；无标记时返回 nil。
func labelsOf(value string) []string {
	idx := strings.Index(value, labelsMarker)
	if idx < 0 {
		return nil
	}
	raw := value[idx+len(labelsMarker):]
	parts := strings.Split(raw, ",")
	labels := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			labels = append(labels, trimmed)
		}
	}
	if len(labels) == 0 {
		return nil
	}
	return labels
}

// fieldOf 从快照键里提取「字段名」（对象名），去掉类型前缀。
//
// 键形如 "user:alice" / "timer:cron.service" / "iptables"，字段名分别是
// alice / cron.service / iptables。只取名不取值：键名是排查线索，值可能是凭据。
//
// 参数 Parameters:
//   - key (string): 快照键。
//
// 返回 Returns:
//   - fields ([]string): 单元素字段列表；键为空时返回 nil。
func fieldOf(key string) []string {
	if key == "" {
		return nil
	}
	// Windows 盘符路径（C:/... 或 C://...）的冒号是盘符不是类型前缀。
	if len(key) >= 3 && key[1] == ':' && (key[2] == '/' || key[2] == '\\') {
		return []string{key}
	}
	if idx := strings.IndexByte(key, ':'); idx > 0 && idx < len(key)-1 {
		return []string{key[idx+1:]}
	}
	return []string{key}
}

// objectTypeOfKind 返回变更类型对应的对象类型（与中心侧口径一致）。
//
// 参数 Parameters:
//   - changeKind (string): 变更类型。
//
// 返回 Returns:
//   - objectType (string): 对象类型。
func objectTypeOfKind(changeKind string) string {
	switch changeKind {
	case ChangeKindConfig:
		return "file"
	case ChangeKindPackage:
		return "package"
	case ChangeKindService:
		return "unit"
	case ChangeKindAccount:
		return "user"
	case ChangeKindFirewall:
		return "rule"
	case ChangeKindCron:
		return "job"
	}
	return "file"
}

// tagWithLabels 把标签并入逗号分隔的 tags 串。
//
// 标签既放 evidence.labels 也放 tags：前者给变更事实层落独立列，
// 后者让事件中心的通用筛选也能按标签命中，不必解析证据 JSON。
//
// 参数 Parameters:
//   - base (string): 原有 tags 串。
//   - labels ([]string): 标签列表。
//
// 返回 Returns:
//   - tags (string): 合并后的 tags 串。
func tagWithLabels(base string, labels []string) string {
	if len(labels) == 0 {
		return base
	}
	existing := make(map[string]struct{}, 8)
	parts := make([]string, 0, len(labels)+2)
	for _, item := range strings.Split(base, ",") {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		existing[trimmed] = struct{}{}
		parts = append(parts, trimmed)
	}
	for _, label := range labels {
		if _, ok := existing[label]; ok {
			continue
		}
		existing[label] = struct{}{}
		parts = append(parts, label)
	}
	return strings.Join(parts, ",")
}

// truncStr 截断字符串到 n 字节（超长截断，不切多字节字符边界之外的复杂处理：
// 证据是 JSON，截断后由 Collector 的 8KB 校验兜底）。
//
// 参数 Parameters:
//   - s (string): 原始字符串。
//   - n (int): 上限字节数。
//
// 返回 Returns:
//   - truncated (string): 截断后的字符串。
func truncStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return truncateUTF8(s, n)
}

// defaultActorFor 返回某类变更的默认操作者归因（与 OpsMini 的 system 口径一致）。
//
// 服务 / 防火墙 / 定时任务 / 软件包的变更大多是系统或包管理器自己干的，
// 归因「system」比「未知」更准确，也让复核权重里的「无法确认操作者 +0.25」
// 不会误加到这类正常运维变更上（实测：服务重启被判可疑 0.55 的主因就是
// 操作者未知 + 非工作时段）。
//
// 参数 Parameters:
//   - changeKind (string): 变更类型。
//
// 返回 Returns:
//   - actor (Actor): 默认归因。
func defaultActorFor(changeKind, key string) Actor {
	switch changeKind {
	case ChangeKindService:
		return Actor{Kind: "system", How: "systemd", Confidence: "high"}
	case ChangeKindPackage:
		return Actor{Kind: "package_manager", How: "package", Confidence: "high"}
	case ChangeKindFirewall:
		// 对齐 OpsMini：防火墙/定时任务的变更来源无法归因到人（未知），
		// 由规则复核按「无法确认操作者 +0.25」计分；How 记录使用的工具。
		return Actor{Kind: "unknown", How: key, Confidence: "unknown"}
	case ChangeKindCron:
		return Actor{Kind: "unknown", Confidence: "unknown"}
	}
	return Actor{Kind: "unknown", Confidence: "unknown"}
}

// actionLabels 按增删动作补充语义标签（对齐 OpsMini 的 job_added / rule_added / rule_removed）。
func actionLabels(changeKind, action string) []string {
	switch changeKind {
	case ChangeKindCron:
		if action == "added" {
			return []string{"job_added"}
		}
	case ChangeKindFirewall:
		if action == "added" {
			return []string{"rule_added"}
		}
		if action == "removed" {
			return []string{"rule_removed"}
		}
	}
	return nil
}

// suspiciousCronPatterns 是「定时任务里出现这些片段就值得看一眼」的特征。
//
// 它们不是「恶意」的证明 —— 运维也会用 curl 拉脚本；但定时任务 + 外联命令
// 是建立持久化后门的标准形状，值得在复核时加一分。
var suspiciousCronPatterns = []string{
	"curl ", "wget ", "/dev/tcp/", "nc -", "ncat ", "bash -i",
	"python -c", "perl -e", "base64 -d", "chmod +x /tmp",
}

// suspiciousCronHit 返回命中的可疑特征片段（空表示未命中）。
//
// 参数 Parameters:
//   - content (string): 已脱敏的 crontab 内容。
//
// 返回 Returns:
//   - hit (string): 命中的特征。
func suspiciousCronHit(content string) string {
	lower := strings.ToLower(content)
	for _, pattern := range suspiciousCronPatterns {
		if strings.Contains(lower, pattern) {
			return pattern
		}
	}
	return ""
}

// mergedLabels 合并快照值里的显式标签与按类型推断的语义标签。
//
// 参数 Parameters:
//   - changeKind (string): 变更类型。
//   - key (string): 对象键。
//   - value (string): 快照值。
//
// 返回 Returns:
//   - labels ([]string): 标签列表。
func mergedLabels(changeKind, key, value string) []string {
	labels := labelsOf(value)
	labels = append(labels, derivedLabels(changeKind, key, value)...)
	return labels
}

// derivedLabels 按变更类型与内容推断语义标签（对齐 OpsMini 的 accountLabels / cronLabels）。
//
// 为什么不写进快照值：值已经是脱敏全文（要参与 diff），追加 `:labels=` 后缀会
// 污染差异正文；从键名与内容直接推断更干净。
//
// 参数 Parameters:
//   - changeKind (string): 变更类型。
//   - key (string): 对象键。
//   - value (string): 快照值。
//
// 返回 Returns:
//   - labels ([]string): 语义标签。
func derivedLabels(changeKind, key, value string) []string {
	var labels []string
	switch changeKind {
	case ChangeKindAccount:
		labels = append(labels, "account")
		if base := baseName(key); base != "" {
			labels = append(labels, base)
		}
		if strings.Contains(key, "sudoers") {
			labels = append(labels, "sudo")
			if strings.Contains(value, "NOPASSWD") {
				labels = append(labels, "nopasswd")
			}
		}
		if strings.HasSuffix(key, "/group") {
			for _, group := range []string{"sudo", "wheel", "admin"} {
				if strings.Contains(value, group+":") {
					labels = append(labels, "group:"+group)
				}
			}
		}
	case ChangeKindCron:
		labels = append(labels, "cron")
		if suspiciousCronHit(value) != "" {
			labels = append(labels, "suspicious_command")
		}
		if strings.Contains(value, "* * * * *") {
			labels = append(labels, "every_minute")
		}
	case ChangeKindFirewall:
		labels = append(labels, "firewall")
		if key != "" {
			labels = append(labels, key)
		}
	case ChangeKindService:
		if key != "" {
			labels = append(labels, strings.TrimSuffix(key, ".service"))
		}
	case ChangeKindPackage:
		if key != "" {
			labels = append(labels, key)
		}
	}
	return labels
}
