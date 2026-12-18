package resourcealert

// Notifier 是告警通知的分发接口。
//
// 接口定义在 resourcealert 内、实现放在 `internal/notify` 包，是为了避免循环依赖：
// 通知实现需要读渠道配置（PG）、写发送日志，而 resourcealert 只需「把消息交出去」。
//
// 照搬 OpsMini 的渠道划分：面板 / 邮件 / 企业微信 / 钉钉 / 飞书，
// 但**面板渠道始终保留**——即使一个外部渠道都没配，告警也必须在系统里留痕。
type Notifier interface {
	// Send 按规则绑定的渠道分发一条通知。
	Send(message NotifyMessage) NotifyResult
}

// NotifyMessage 是一条待分发的通知。
type NotifyMessage struct {
	// RuleID 规则主键（用于查规则绑定的渠道）。
	RuleID uint
	// AlertID 告警主键（用于写发送日志）。
	AlertID uint
	// Level 级别：warning / critical。
	Level string
	// Event 事件类型：fired / upgraded / recovered。
	Event string
	// Title 标题（面板铃铛与邮件主题用）。
	Title string
	// Body 正文（面板与邮件用，可含换行）。
	Body string
	// Text 纯文本（IM 群机器人用，单段更适合手机阅读）。
	Text string
	// Agent 主机名（便于在通知里定位）。
	Agent string
}

// NotifyResult 是一次分发的汇总结果。
type NotifyResult struct {
	// Delivered 是否至少有一个渠道成功送达。
	//
	// 只有它为 true 时调用方才写 alerts.notified_at：一次全部失败的推送
	// 不该把后续告警一起吞掉（否则「没配好渠道」等于「永久静音」）。
	Delivered bool
	// Channels 成功送达的渠道标识。
	Channels []string
	// Errors 各渠道的失败原因（便于排障）。
	Errors []string
}
