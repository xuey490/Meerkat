package change

import (
	"fmt"
	"net"
	"path"
	"strings"
	"time"
)

// 规则复核：先规则、后模型。
//
// 为什么规则优先：绝大多数变更不需要模型就能定性。「工作时间内 dpkg 升级了 nginx」
// 不可疑，为此一天付 200 次模型调用既慢又贵。规则这一遍是确定的、可解释的、免费的，
// 而且它给出的每条理由都是运维能反驳的一句话。只有它定不了的才交给模型。
//
// 判定只是建议，这里没有任何能力去改文件。

// 权重表。**刻意写在这里并注释**：运维不同意某个判定时，需要看到是哪一项把它推过线的；
// 后来的维护者也需要知道这些是调出来的，不是推导出来的。
const (
	// WeightSensitivePath 改的是 /etc/passwd 这类高危对象。
	WeightSensitivePath = 0.45
	// WeightMediumPath 重要但常改的配置。
	WeightMediumPath = 0.20
	// WeightLowPath 包管理/系统目录，通常是副作用。
	WeightLowPath = -0.10
	// WeightNoActor 完全不知道谁改的。
	WeightNoActor = 0.25
	// WeightInferredActor 操作者是推断出来的。
	WeightInferredActor = 0.10
	// WeightPublicActorIP 从公网地址改的。
	WeightPublicActorIP = 0.30
	// WeightSSHRoot root 通过 SSH 直接改。
	WeightSSHRoot = 0.15
	// WeightPackage 包管理器干的，通常正常。
	WeightPackage = -0.35
	// WeightOffHours 非工作时段。
	WeightOffHours = 0.15
	// WeightWeekend 周末。
	WeightWeekend = 0.05
	// WeightFlapping 一小时内同一对象反复改。
	WeightFlapping = 0.15
	// WeightNearbyEvent 同期有高危事件。
	WeightNearbyEvent = 0.35
	// WeightFirstByActor 该操作者首次改此对象。
	WeightFirstByActor = 0.10
)

// 阈值。可疑会消耗 token，所以门槛刻意设高：
// 误判「正常」只是让人在列表里照样看到它，而误判「可疑」会白烧一次模型调用，
// 还会教会运维忽略这个标记。
const (
	// ThresholdSuspicious 可疑阈值。
	ThresholdSuspicious = 0.55
	// ThresholdUnclear 待观察阈值。
	ThresholdUnclear = 0.30
)

// ReviewContext 是评分依赖的历史事实。
//
// 单独传入而不是在评分函数里查库，是为了让评分本身成为纯函数、可单测。
type ReviewContext struct {
	// RecentSame 一小时内同一对象的其他变更次数。
	RecentSame int
	// ActorHistory 同一操作者对该对象的历史变更次数。
	ActorHistory int
	// NearbyIncidents 30 分钟内的高危（非变更类）事件数。
	NearbyIncidents int
}

// sensitivePaths 是「改动本身就是值得读一遍的事件」的文件：
// 往 /etc/passwd 里加个账号，正是建立持久化后门的标准做法。
var sensitivePaths = []string{
	"/etc/passwd", "/etc/shadow", "/etc/gshadow", "/etc/group",
	"/etc/sudoers", "/etc/sudoers.d",
	"/etc/ssh/sshd_config", "/root/.ssh/authorized_keys", "/etc/ssh",
	"/etc/pam.d", "/etc/ld.so.preload", "/etc/ld.so.conf",
	"/etc/crontab", "/etc/cron.d", "/etc/cron.hourly", "/etc/cron.daily",
	"/var/spool/cron", "/etc/systemd/system", "/lib/systemd/system",
	"/etc/rc.local", "/etc/profile", "/etc/bash.bashrc", "/etc/environment",
	"/etc/security", "/etc/modules", "/etc/init.d",
}

// mediumPaths 是重要但日常就在改的配置。
var mediumPaths = []string{
	"/etc/nginx", "/etc/apache2", "/etc/httpd", "/etc/my.cnf", "/etc/mysql",
	"/etc/redis", "/etc/php", "/etc/hosts", "/etc/resolv.conf", "/etc/fstab",
	"/etc/sysctl.conf", "/etc/logrotate.d", "/etc/docker", "/etc/ssl",
}

// noisyPaths 是包管理正常操作带来的副作用路径。
var noisyPaths = []string{
	"/var/lib/dpkg", "/var/lib/rpm", "/var/cache", "/var/lib/apt",
	"/var/log", "/usr/share", "/usr/lib", "/usr/local/lib",
}

// ScoreChange 对一条变更评分。纯函数：同样的输入给同样的判定，不做任何 I/O。
//
// 参数 Parameters:
//   - ev (Event): 变更事件。
//   - ctx (ReviewContext): 历史上下文。
//   - now (time.Time): 当前时间。
//
// 返回 Returns:
//   - review (ChangeReview): 判定结果（不含 AgentID 等落库字段）。
//   - reasons ([]string): 可解释理由。
func ScoreChange(ev Event, ctx ReviewContext, now time.Time) (ChangeReview, []string) {
	var reasons []string
	score := 0.0

	objectKey := ev.Object.Key

	switch {
	case pathUnderAny(objectKey, sensitivePaths):
		score += WeightSensitivePath
		reasons = append(reasons, "高危路径："+objectKey)
	case pathUnderAny(objectKey, mediumPaths):
		score += WeightMediumPath
		reasons = append(reasons, "重要配置："+objectKey)
	case pathUnderAny(objectKey, noisyPaths):
		score += WeightLowPath
		reasons = append(reasons, "包管理/系统目录，通常由软件包操作产生")
	}

	// 谁改的：信息量最大、也最常缺失的一项。
	actor := strings.TrimSpace(ev.Actor.User)
	if ev.Kind == KindPackage || ev.Source == "pkg" || ev.Source == "pkglog" {
		score += WeightPackage
		reasons = append(reasons, "由包管理器产生")
	}
	switch {
	case actor == "" && ev.Actor.Confidence == ConfidenceUnknown:
		score += WeightNoActor
		reasons = append(reasons, "无法确认操作者")
	case actor == "":
		score += WeightInferredActor
		reasons = append(reasons, "操作者未确定，仅由旁证推断")
	case ev.Actor.Confidence == ConfidenceInferred:
		score += WeightInferredActor
		reasons = append(reasons, "操作者为推断值（"+actor+"）")
	}
	if ip := strings.TrimSpace(ev.Actor.IP); ip != "" && !isPrivateIP(ip) {
		score += WeightPublicActorIP
		reasons = append(reasons, "来自公网地址 "+ip)
	}
	if actor == "root" && ev.Actor.How == "ssh" {
		score += WeightSSHRoot
		reasons = append(reasons, "root 通过 SSH 直接修改")
	}

	// 什么时候改的：敏感文件在非工作时段被改是典型信号，但单凭这一条只能算轻微
	// —— 很多团队本来就在夜里发布。
	if hour := now.Hour(); hour < 7 || hour >= 20 {
		score += WeightOffHours
		reasons = append(reasons, fmt.Sprintf("非工作时段（%02d 时）", hour))
	}
	if weekday := now.Weekday(); weekday == time.Saturday || weekday == time.Sunday {
		score += WeightWeekend
		reasons = append(reasons, "周末变更")
	}

	// 重复：一小时内改五次的文件，要么是在跟一个拼写错误搏斗，要么是有人在擦痕迹。
	if ctx.RecentSame >= 3 {
		score += WeightFlapping
		reasons = append(reasons, fmt.Sprintf("1 小时内同一对象已变更 %d 次", ctx.RecentSame+1))
	}

	// 同期共现是最强的可得证据：没人会恰好在 webshell 落地的同时去改 sshd_config。
	if ctx.NearbyIncidents > 0 {
		score += WeightNearbyEvent
		reasons = append(reasons, fmt.Sprintf("30 分钟内有 %d 个高危事件", ctx.NearbyIncidents))
	}

	if ctx.ActorHistory == 0 && actor != "" && pathUnderAny(objectKey, sensitivePaths) {
		score += WeightFirstByActor
		reasons = append(reasons, "该操作者首次修改此对象")
	}

	if score < 0 {
		score = 0
	}
	if score > 1 {
		score = 1
	}

	verdict := VerdictNormal
	switch {
	case score >= ThresholdSuspicious:
		verdict = VerdictSuspicious
	case score >= ThresholdUnclear:
		verdict = VerdictUnclear
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "未发现可疑信号")
	}

	return ChangeReview{Verdict: verdict, Score: score}, reasons
}

// IncidentLookup 按变更对象反查事件中心的事件 ID。
//
// 定义成接口而不是直接查 ec_signals：事实层不该依赖信号层的表名。
// 由 app 层注入实现（按 agent + subject + family=change 匹配最近的 incident）。
type IncidentLookup interface {
	// IncidentIDs 返回每条事件对应的 incident ID（key 为 change 事件 ID）。
	// 查不到的不出现在结果里。
	IncidentIDs(events []ChangeEvent) map[string]string
	// CampaignIDs 返回 incident ID → 攻击链 ID（仅已并入攻击链的事件）。
	CampaignIDs(incidentIDs []string) map[string]string
	// IncidentStates 返回事件状态摘要（status/summary/campaignId/mode/policyName）。
	IncidentStates(incidentIDs []string) map[string]IncidentState
	// CampaignInfos 返回攻击链摘要（标题/严重级/阶段数/事件数/阶段列表）。
	CampaignInfos(campaignIDs []string) map[string]CampaignInfo
	// IncidentRef 返回事件最小信息（按 incident_id 反查相关变更用）。
	IncidentRef(incidentID string) (IncidentRef, bool)
}

// IncidentCounter 统计「附近的高危事件数」。
//
// 定义成接口而不是直接查 ec_incidents 表，是为了不让 change 包依赖事件中心的表名：
// 事实层与信号层的边界要清楚，表名变更不该穿透到这边。
type IncidentCounter interface {
	// CountNearby 返回 [from, to] 内、同一 Agent 的高危（非变更类）事件数。
	CountNearby(agentID string, from, to time.Time) int64
}

// Reviewer 对变更评分并落库判定结果。
type Reviewer struct {
	// store 变更事实层存储。
	store *Store
	// incidents 高危事件计数（可为 nil，此时该项恒为 0）。
	incidents IncidentCounter
	// Window 界定「附近事件」的时间窗口。
	Window time.Duration
}

// NewReviewer 创建复核器。
//
// 参数 Parameters:
//   - store (*Store): 变更事实层存储。
//   - incidents (IncidentCounter): 高危事件计数器，可为 nil。
//
// 返回 Returns:
//   - reviewer (*Reviewer): 复核器。
func NewReviewer(store *Store, incidents IncidentCounter) *Reviewer {
	return &Reviewer{store: store, incidents: incidents, Window: 30 * time.Minute}
}

// Review 对一条变更评分、落库并返回判定。
//
// 在持久化协程上调用：三次小索引查询，无模型调用，不会拖慢采集。
//
// 参数 Parameters:
//   - ev (Event): 变更事件。
//   - changeID (string): 已落库的事件标识。
//
// 返回 Returns:
//   - review (ChangeReview): 判定结果。
//   - err (error): 写入失败时返回非 nil。
func (r *Reviewer) Review(ev Event, changeID string) (ChangeReview, error) {
	if r == nil || r.store == nil || r.store.db == nil {
		return ChangeReview{}, ErrReviewerUnavailable
	}
	now := time.Now()
	window := r.Window
	if window <= 0 {
		window = 30 * time.Minute
	}

	recent := r.store.CountRecentByObject(ev.AgentID, ev.Object.Key, now.Add(-time.Hour), changeID)
	history := r.store.CountActorHistory(ev.AgentID, ev.Object.Key, ev.Actor.User, changeID)

	var nearby int64
	if r.incidents != nil {
		nearby = r.incidents.CountNearby(ev.AgentID, now.Add(-window), now.Add(window))
	}

	review, reasons := ScoreChange(ev, ReviewContext{
		RecentSame:      int(recent),
		ActorHistory:    int(history),
		NearbyIncidents: int(nearby),
	}, now)

	review.AgentID = ev.AgentID
	review.ChangeID = changeID
	review.Reasons = MarshalReasons(reasons)
	review.ReviewedAt = now
	// Save 是 upsert 语义：一条变更只评一次，但同一事件的重试不能因唯一索引失败。
	if err := r.store.SaveReview(&review); err != nil {
		return review, err
	}
	return review, nil
}

// pathUnderAny 判断路径是否落在任一前缀之下。
//
// 参数 Parameters:
//   - p (string): 路径。
//   - prefixes ([]string): 前缀列表。
//
// 返回 Returns:
//   - under (bool): 是否命中。
func pathUnderAny(p string, prefixes []string) bool {
	p = path.Clean("/" + strings.TrimPrefix(p, "/"))
	for _, prefix := range prefixes {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

// isPrivateIP 刻意做得很粗糙：只需要区分「本机/自己网段」与「互联网上的某个地址」。
//
// 参数 Parameters:
//   - ip (string): 地址。
//
// 返回 Returns:
//   - private (bool): 是否内网地址。
func isPrivateIP(ip string) bool {
	if ip == "127.0.0.1" || ip == "::1" || ip == "localhost" {
		return true
	}
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false
	}
	return parsed.IsPrivate() || parsed.IsLoopback() || parsed.IsLinkLocalUnicast()
}
