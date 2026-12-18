// Package security 提供主机安全检查的纯函数实现（移植自 opsmini 的主机安全模块，
// 剥离存储与 API 层），覆盖安全基线、登录安全、防火墙、文件完整性（FIM）、
// 威胁扫描五个模块，并给出统一的安全评分模型。
//
// 约定：
//   - 平台差异只出现在带 //go:build windows / !windows 标签的文件里，
//     无标签文件中不写 runtime.GOOS 分支；
//   - 所有外部命令一律 exec.CommandContext + 参数数组执行，不经 shell，均带超时；
//   - 仅依赖标准库与 golang.org/x/sys，不使用 CGO；
//   - 本包不做任何数据库读写，去重、持久化与 last_seen 维护由调用方负责。
package security

import "time"

// 基线检查项的三种结果状态（与 opsmini 保持一致）。
const (
	// StatusPass 表示检查通过，评分时计全权重。
	StatusPass = "pass"
	// StatusWarn 表示存在风险但不致命，评分时计半权重。
	StatusWarn = "warn"
	// StatusFail 表示检查不通过，权重全部扣除。
	StatusFail = "fail"
)

// ItemResult 是单个基线检查项的执行结果。
type ItemResult struct {
	Key        string `json:"key"`        // 检查项唯一标识
	Category   string `json:"category"`   // 分类（ssh / password / account 等）
	Title      string `json:"title"`      // 展示用标题
	Status     string `json:"status"`     // pass / warn / fail
	Detail     string `json:"detail"`     // 检查明细说明
	Suggestion string `json:"suggestion"` // 修复建议，通过时为空
	Weight     int    `json:"weight"`     // 评分权重
}

// Item 定义一个基线检查项：描述性字段加一个只读检查函数 Run。
type Item struct {
	Key      string            // 检查项唯一标识
	Category string            // 分类
	Title    string            // 展示用标题
	Weight   int               // 评分权重
	Run      func() ItemResult // 执行检查（纯函数，只读系统状态，不做任何写操作）
}

// newItem 把 opsmini 风格的 (status, detail, suggestion) 检查函数包装成 Item，
// 使 Run 返回带完整描述字段的 ItemResult，各检查项自身不必重复填写标识字段。
func newItem(key, category, title string, weight int, run func() (string, string, string)) Item {
	return Item{
		Key:      key,
		Category: category,
		Title:    title,
		Weight:   weight,
		Run: func() ItemResult {
			status, detail, sug := run()
			return ItemResult{
				Key:        key,
				Category:   category,
				Title:      title,
				Status:     status,
				Detail:     detail,
				Suggestion: sug,
				Weight:     weight,
			}
		},
	}
}

// BruteTarget 是一个疑似暴力破解目标（同一账户失败登录次数过多）。
type BruteTarget struct {
	User  string   `json:"user"`  // 被爆破的账户名
	Count int      `json:"count"` // 关联来源 IP 的失败总次数
	IPs   []string `json:"ips"`   // 参与爆破的来源 IP 列表（升序）
}

// IPCount 是一个来源 IP 的失败登录次数统计。
type IPCount struct {
	IP    string `json:"ip"`    // 来源 IP
	Count int    `json:"count"` // 失败次数
}

// LoginAnomaly 是一条异常登录记录。
type LoginAnomaly struct {
	Time   string `json:"time"`   // 登录时间（日志原文格式）
	User   string `json:"user"`   // 登录账户
	IP     string `json:"ip"`     // 来源 IP
	Reason string `json:"reason"` // 判定为异常的原因
}

// LoginReport 是登录安全分析报告（数据窗口为最近 24 小时）。
type LoginReport struct {
	LogFile      string         `json:"log_file"`       // 数据源（认证日志路径，或 Windows 安全事件日志说明）
	BruteForce   []BruteTarget  `json:"brute_force"`    // 疑似暴力破解目标（同账户失败 ≥ 5 次），按失败次数降序
	TopFailedIPs []IPCount      `json:"top_failed_ips"` // 失败次数最多的前 10 个来源 IP
	Anomalies    []LoginAnomaly `json:"anomalies"`      // 异常登录（root / Administrator 远程登录）
	FailedCount  int            `json:"failed_count"`   // 24 小时失败登录总次数
	SuccessCount int            `json:"success_count"`  // 24 小时成功登录总次数（只统计"人真正登录"的类型）
	// Message 解释报告为空的原因：平台没有认证日志，或 Windows 安全事件日志
	// 需要管理员权限。没有它，一屏 0 会被读成"什么都没发生"而不是"读不到"。
	Message string `json:"message,omitempty"`
}

// FirewallRule 是统一结构后的防火墙规则。
type FirewallRule struct {
	Ref    string `json:"ref"`    // 规则标识：ufw/iptables 为编号，Windows 为规则名（删除时使用）
	Proto  string `json:"proto"`  // 协议（tcp / udp，解析不出时为空）
	Port   string `json:"port"`   // 端口（可能是 "80" 或逗号分隔的列表）
	Action string `json:"action"` // allow / deny
	Raw    string `json:"raw"`    // 后端原始输出，便于人工核对
	// Managed 标记该规则是否由本面板（本包的写操作）创建；只有这类规则允许
	// 删除。Windows 自带数百条内置规则，按名删除既容易误触又难以复原。
	Managed bool `json:"managed"`
}

// FirewallState 是防火墙状态与规则列表。
type FirewallState struct {
	Backend string         `json:"backend"` // firewalld / ufw / iptables / windows / none
	Enabled bool           `json:"enabled"` // 是否处于启用状态
	Rules   []FirewallRule `json:"rules"`   // 规则列表（Windows 截取前 60 条，面板规则优先）
}

// Options 是防火墙写操作（AllowPort / BlockPort / EnableFirewall 等）的调用选项。
type Options struct {
	// PanelPort 是面板自身监听端口。启用防火墙前会先放行该端口（tcp），
	// 避免防火墙开启后把面板锁死；BlockPort 拒绝关闭它。
	PanelPort int
	// Privileged 覆盖默认的权限判断（Unix 为 uid 0，Windows 为提权令牌），
	// 供调用方在外部已确认权限时注入；nil 表示使用默认判断。
	Privileged func() bool
}

// FimFile 是一个被监控文件的完整性快照。
type FimFile struct {
	Path    string `json:"path"`     // 文件路径
	SHA256  string `json:"sha256"`   // 内容 SHA256（十六进制小写）
	Size    int64  `json:"size"`     // 字节数
	ModTime int64  `json:"mod_time"` // 修改时间（Unix 秒）
}

// FimChange 是一轮 FIM 对比发现的变更事件。
type FimChange struct {
	Path      string    `json:"path"`       // 文件路径
	OldSHA256 string    `json:"old_sha256"` // 基线哈希（新增时为空）
	NewSHA256 string    `json:"new_sha256"` // 当前哈希（删除时为空）
	Level     string    `json:"level"`      // critical / warning
	Message   string    `json:"message"`    // 文件被删除 / 文件内容发生变化 / 新增文件
	At        time.Time `json:"at"`         // 变更发现时间
}

// ThreatFinding 是一轮威胁扫描发现的单条结果。
//
// 去重、FirstSeen/LastSeen 与"重新扫描未再命中自动关闭"由调用方维护，
// 本包只返回本轮命中，时间字段保持零值。
type ThreatFinding struct {
	Kind      string    `json:"kind"`       // process / cron / startup / config
	Name      string    `json:"name"`       // 进程名 / 计划任务命令 / 注册表值名等
	Detail    string    `json:"detail"`     // 命中明细
	Severity  string    `json:"severity"`   // critical / warning
	FirstSeen time.Time `json:"first_seen"` // 首次发现时间（由调用方填写，本包留零值）
	LastSeen  time.Time `json:"last_seen"`  // 最近发现时间（由调用方填写，本包留零值）
}

// Score 是安全总评分与各模块得分。
type Score struct {
	Total    int    `json:"total"`    // 总分（0-100）
	Grade    string `json:"grade"`    // ≥90 优秀 / ≥75 良好 / ≥60 一般 / <60 危险
	Baseline int    `json:"baseline"` // 基线得分，满分 40
	Login    int    `json:"login"`    // 登录安全得分，满分 20
	Firewall int    `json:"firewall"` // 防火墙得分，满分 15
	Fim      int    `json:"fim"`      // 文件完整性得分，满分 15
	Threat   int    `json:"threat"`   // 威胁得分，满分 10
}
