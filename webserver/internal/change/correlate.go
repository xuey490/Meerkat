package change

import (
	"strings"
	"time"
)

// 第二层关联：把**已判定可疑**的变更视为攻击链的一个阶段。
//
// 「变更事件永不开启攻击链」这条规则保持不变。「有人改了 nginx.conf」是关于运维的
// 一个事实，把它升格成攻击阶段会让正常维护变成入侵报告 —— 而这正是让运维
// 干脆不再读关联输出的那种失败模式。
//
// 真正值得连起来的范围要窄得多、也具体得多：规则已经判定为可疑的变更，
// 目标是能在重启或重新登录后继续生效的机制，且发生在观察到执行行为之后。
// 这种形状下它就不是「一次配置编辑」，而是入侵的持久化步骤；
// 把它与之前的 webshell 归到一起，是「读三个不相关的症状」与
// 「读一个完整故事」的差别。
//
// 这里全部是 (kind, path, verdict) 的纯函数，可单测，也可被运维反驳。

// persistencePaths 是「原始立足点消失后仍能重建访问或代码执行」的机制。
//
// 刻意比 sensitivePaths 更窄：/etc/hosts 或 /etc/sysctl.conf 虽然敏感，
// 但它们本身不持久化任何东西，把它们算进来会让普通的网络调优并入攻击链。
var persistencePaths = []string{
	// 凭据与提权
	"/etc/passwd", "/etc/shadow", "/etc/gshadow", "/etc/group",
	"/etc/sudoers", "/etc/sudoers.d", "/etc/security",
	// 远程登录
	"/etc/ssh/sshd_config", "/root/.ssh", "/home", "/etc/pam.d",
	// 向所有进程注入代码
	"/etc/ld.so.preload", "/etc/ld.so.conf", "/etc/ld.so.conf.d",
	// 定时与开机执行
	"/etc/crontab", "/etc/cron.d", "/etc/cron.hourly", "/etc/cron.daily",
	"/var/spool/cron", "/etc/systemd/system", "/lib/systemd/system",
	"/usr/lib/systemd/system", "/etc/rc.local", "/etc/init.d", "/etc/rc.d",
	// 登录时执行的脚本
	"/etc/profile", "/etc/profile.d", "/etc/bash.bashrc", "/etc/bashrc",
	"/etc/environment", "/etc/zsh",
	// 内核模块
	"/etc/modules", "/etc/modprobe.d", "/etc/modules-load.d",
}

// ChainStage 判断这条变更能否作为杀伤链的一个阶段，以及是哪一段。
//
// 只会返回 "persistence"。变更不可能是 initial access（那是一次登录，不是一次编辑），
// 不可能是 execution（采集器会看到进程），也不可能是 c2（那是网络流量）。
// 其余一律返回 false，意思是「保持独立」—— 这是正常且诚实的答案。
//
// 参数 Parameters:
//   - kind (string): 变更类型。
//   - objectKey (string): 对象标识。
//   - verdict (string): 复核判定。
//
// 返回 Returns:
//   - stage (string): 阶段名（"persistence"）。
//   - ok (bool): 是否构成阶段。
func ChainStage(kind, objectKey, verdict string) (string, bool) {
	// 「未复核」不等于「已排除」，但也不构成证据：没有可疑判定，这就是一次被记录下来的编辑。
	if verdict != VerdictSuspicious {
		return "", false
	}
	switch kind {
	case KindAccount, KindCron:
		// 账号或计划任务按定义就是持久化机制，路径长什么样都不影响。
		return "persistence", true
	case KindConfig:
		if pathUnderAny(strings.TrimSpace(objectKey), persistencePaths) {
			return "persistence", true
		}
	}
	return "", false
}

// ScoredChange 是带关联得分的变更。
type ScoredChange struct {
	// Event 变更事件。
	Event ChangeEvent `json:"event"`
	// Score 关联得分。
	Score float64 `json:"score"`
	// Reasons 关联理由。
	Reasons []string `json:"reasons"`
}

// Related 返回与某条变更在时间上邻近、内容上相关的其他变更。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - event (ChangeEvent): 基准变更。
//   - window (time.Duration): 时间窗口（默认 30 分钟）。
//   - limit (int): 最多返回条数（默认 8）。
//
// 返回 Returns:
//   - related ([]ScoredChange): 关联变更（按得分降序）。
func (s *Store) Related(agentID string, event ChangeEvent, window time.Duration, limit int) []ScoredChange {
	if window <= 0 {
		window = 30 * time.Minute
	}
	if limit <= 0 {
		limit = 8
	}
	from := event.ObservedAt.Add(-window)
	to := event.ObservedAt.Add(window)
	rows := make([]ChangeEvent, 0, 64)
	query := s.db.Where("agent_id = ? AND observed_at >= ? AND observed_at <= ? AND id <> ?",
		agentID, from, to, event.ID)
	if err := query.Order("observed_at desc").Limit(200).Find(&rows).Error; err != nil {
		return nil
	}
	reviews := s.ReviewsFor(agentID, changeIDsOf(rows))

	scored := make([]ScoredChange, 0, len(rows))
	for _, row := range rows {
		verdict := VerdictNormal
		if review, ok := reviews[row.ID]; ok {
			verdict = review.Verdict
		}
		value, reasons := scoreRelated(event, row, verdict)
		if value < 0.3 {
			continue
		}
		scored = append(scored, ScoredChange{Event: row, Score: value, Reasons: reasons})
	}
	// 得分降序；同分按时间降序，让最近的排前面。
	for i := 1; i < len(scored); i++ {
		for j := i; j > 0 && lessRelated(scored[j], scored[j-1]); j-- {
			scored[j], scored[j-1] = scored[j-1], scored[j]
		}
	}
	if len(scored) > limit {
		scored = scored[:limit]
	}
	return scored
}

// lessRelated 判断 a 是否应排在 b 之前。
//
// 参数 Parameters:
//   - a (ScoredChange): 左侧。
//   - b (ScoredChange): 右侧。
//
// 返回 Returns:
//   - less (bool): a 是否更靠前。
func lessRelated(a, b ScoredChange) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	return a.Event.ObservedAt.After(b.Event.ObservedAt)
}

// scoreRelated 计算两条变更的关联得分与理由。
//
// 分层取值（照搬 OpsMini 的档位，语义清晰且可解释）：
//
//	1.0 同一对象；0.9 同目录同类型；0.8 同类且路径根相同；
//	 0.7 同一操作者；0.6 同类型；0.4 同标签。
//
// 参数 Parameters:
//   - base (ChangeEvent): 基准变更。
//   - other (ChangeEvent): 对比变更。
//   - otherVerdict (string): 对比变更的判定。
//
// 返回 Returns:
//   - score (float64): 关联得分。
//   - reasons ([]string): 关联理由。
func scoreRelated(base, other ChangeEvent, otherVerdict string) (float64, []string) {
	var reasons []string
	score := 0.0
	if base.ObjectKey != "" && base.ObjectKey == other.ObjectKey {
		score = 1.0
		reasons = append(reasons, "同一对象被反复修改")
	} else if pathRoot(base.ObjectKey) != "" && pathRoot(base.ObjectKey) == pathRoot(other.ObjectKey) {
		if base.Kind == other.Kind {
			score = 0.9
			reasons = append(reasons, "同目录下同类变更")
		} else {
			score = 0.8
			reasons = append(reasons, "同目录下不同类变更")
		}
	} else if base.ActorUser != "" && base.ActorUser == other.ActorUser {
		score = 0.7
		reasons = append(reasons, "同一操作者（"+base.ActorUser+"）")
	} else if base.Kind == other.Kind {
		score = 0.6
		reasons = append(reasons, "同一类变更")
	} else if shared := sharedLabels(base.Labels, other.Labels); len(shared) > 0 {
		score = 0.4
		reasons = append(reasons, "共享标签："+strings.Join(shared, ","))
	}
	if otherVerdict == VerdictSuspicious && score > 0 {
		// 邻近的另一条也可疑时略微加权：两条可疑变更挨在一起比一条更值得读。
		score += 0.05
		reasons = append(reasons, "邻近变更同样被判定为可疑")
	}
	if score > 1 {
		score = 1
	}
	return score, reasons
}

// scoreIncidentChange 计算事件与一条变更的关联得分（对标 OpsMini Correlator.score）。
//
// 分层：1.0 同对象；0.9 同路径根；0.8 服务名/标签匹配；0.7 软件包匹配；
// 0.6 端口匹配；0.4 类别相关。输出的是「相关性」，不是因果。
func scoreIncidentChange(ref IncidentRef, ev ChangeEvent) (float64, []string) {
	var reasons []string
	best := 0.0
	labels := splitLabels(ev.Labels)
	subj := strings.ToLower(strings.TrimSpace(ref.Subject))
	title := strings.ToLower(strings.TrimSpace(ref.Title))
	obj := strings.ToLower(strings.TrimSpace(ev.ObjectKey))
	if subj != "" && obj != "" && (subj == obj || strings.Contains(subj, obj) || strings.Contains(obj, subj)) {
		best = 1.0
		reasons = append(reasons, "事件对象与被变更对象相同")
	}
	if best < 0.9 {
		if a, b := pathRoot(ev.ObjectKey), pathRoot(ref.Subject); a != "" && a == b {
			best = 0.9
			reasons = append(reasons, "同一路径根："+a)
		}
	}
	if best < 0.8 {
		for _, label := range labels {
			if label == "" || strings.HasPrefix(label, "port:") || strings.HasPrefix(label, "domain:") {
				continue
			}
			lower := strings.ToLower(label)
			if strings.Contains(subj, lower) || strings.Contains(title, lower) {
				best = 0.8
				reasons = append(reasons, "服务名匹配："+label)
				break
			}
		}
	}
	if best < 0.7 && ev.Kind == KindPackage {
		for _, label := range labels {
			lower := strings.ToLower(label)
			if strings.Contains(subj, lower) || strings.Contains(title, lower) {
				best = 0.7
				reasons = append(reasons, "软件包匹配："+label)
				break
			}
		}
	}
	if best < 0.6 {
		for _, label := range labels {
			if !strings.HasPrefix(label, "port:") {
				continue
			}
			port := strings.TrimPrefix(label, "port:")
			if strings.Contains(subj, ":"+port) || strings.Contains(title, port+" ") || strings.HasSuffix(title, port) {
				best = 0.6
				reasons = append(reasons, "端口匹配："+port)
				break
			}
		}
	}
	if best < 0.4 && categoryRelated(ref.Family, ev.Kind) {
		best = 0.4
		reasons = append(reasons, "类别相关："+ref.Family+" ↔ "+ev.Kind)
	}
	return best, reasons
}

// categoryRelated 是事件场景与变更类型的少量跨类关系（对齐 OpsMini）。
func categoryRelated(family, kind string) bool {
	switch kind {
	case KindAccount:
		return family == "auth" || strings.HasPrefix(family, "auth")
	case KindFirewall:
		return family == "net" || strings.HasPrefix(family, "net")
	case KindCron:
		return family == "proc" || strings.HasPrefix(family, "proc")
	case KindConfig:
		return family == "log" || family == "metric" || strings.HasPrefix(family, "log")
	case KindService:
		return family == "metric" || family == "net" || strings.HasPrefix(family, "metric")
	}
	return false
}

// splitLabels 把逗号分隔标签切成列表。
func splitLabels(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// Brief 返回变更的元数据摘要（不含正文）。
//
// 用途：关联列表与 Agent 提示词只拿这个 —— 变更正文默认不进模型，
// 需要正文时必须显式调用工具去取。
//
// 参数 Parameters:
//   - verdict (string): 判定结果。
//   - reasons ([]string): 判定理由。
//
// 返回 Returns:
//   - brief (string): 一行摘要。
func (c ScoredChange) Brief(verdict string, reasons []string) string {
	var builder strings.Builder
	builder.WriteString(KindLabel(c.Event.Kind))
	builder.WriteString(" · ")
	builder.WriteString(c.Event.ObjectKey)
	if c.Event.ActorUser != "" {
		builder.WriteString(" · 操作者 ")
		builder.WriteString(c.Event.ActorUser)
	}
	builder.WriteString(" · 判定 ")
	builder.WriteString(VerdictLabel(verdict))
	if len(reasons) > 0 {
		builder.WriteString("（")
		builder.WriteString(reasons[0])
		builder.WriteString("）")
	}
	return builder.String()
}

// sharedLabels 返回两个逗号分隔标签串的交集。
//
// 参数 Parameters:
//   - a (string): 标签串 A。
//   - b (string): 标签串 B。
//
// 返回 Returns:
//   - shared ([]string): 交集。
func sharedLabels(a, b string) []string {
	if a == "" || b == "" {
		return nil
	}
	set := make(map[string]struct{}, 8)
	for _, item := range strings.Split(a, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			set[trimmed] = struct{}{}
		}
	}
	shared := make([]string, 0, 4)
	for _, item := range strings.Split(b, ",") {
		trimmed := strings.TrimSpace(item)
		if _, ok := set[trimmed]; ok && trimmed != "" {
			shared = append(shared, trimmed)
		}
	}
	return shared
}

// pathRoot 取路径的父目录（关联判断用）。
//
// 参数 Parameters:
//   - p (string): 路径。
//
// 返回 Returns:
//   - root (string): 父目录；无分隔符时返回空。
func pathRoot(p string) string {
	if i := strings.LastIndex(p, "/"); i > 0 {
		return p[:i]
	}
	return ""
}

// changeIDsOf 提取事件标识列表。
//
// 参数 Parameters:
//   - events ([]ChangeEvent): 事件列表。
//
// 返回 Returns:
//   - ids ([]string): 标识列表。
func changeIDsOf(events []ChangeEvent) []string {
	ids := make([]string, 0, len(events))
	for _, event := range events {
		ids = append(ids, event.ID)
	}
	return ids
}
