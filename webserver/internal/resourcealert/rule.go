package resourcealert

import (
	"encoding/json"
	"strconv"
	"strings"
)

// 指标标识常量：规则与告警都以此为键。
const (
	// MetricCPUUsage CPU 利用率（口径：100 - usage_idle）。
	MetricCPUUsage = "cpu_usage"
	// MetricMemUsage 内存利用率（口径：100 - available_percent）。
	MetricMemUsage = "mem_usage"
	// MetricLoadPerCore 系统负载（口径：load5 / 逻辑核数）。
	//
	// 用 load5 而非 load1：1 分钟负载抖动大，一次编译就能顶到 3.0，
	// 按它告警会产生大量「瞬时尖峰」误报。5 分钟负载才反映真实排队。
	MetricLoadPerCore = "load_per_core"
	// MetricDiskUsage 磁盘利用率（口径：used_percent，按挂载点分别判定）。
	MetricDiskUsage = "disk_usage"
	// MetricDiskInodeUsage 磁盘 inode 利用率（口径：inode_used_percent，按挂载点）。
	//
	// inode 与容量是两件事：容量还剩一半但 inode 用尽时，同样写不进新文件。
	MetricDiskInodeUsage = "disk_inode_usage"
	// MetricSwapUsage Swap 利用率（口径：used_percent）。
	MetricSwapUsage = "swap_usage"
	// MetricDiskIOUtil 磁盘 IO 利用率（口径：io_time 每秒增量 ÷ 10）。
	MetricDiskIOUtil = "disk_io_util"
	// MetricNetErrRate 网卡错误速率（口径：err_in 每秒增量）。
	MetricNetErrRate = "net_err_rate"
	// MetricTCPConn TCP 连接数（口径：netstat.tcp_established）。
	MetricTCPConn = "tcp_conn"
	// MetricCPUTemp CPU 温度（口径：agents.hardware_temperature_c）。
	MetricCPUTemp = "cpu_temp"
	// MetricProcessCount 进程总数（口径：processes.total）。
	//
	// 刻意用 total 而非 running：与 OpsMini 的 process_count 口径一致，
	// 且 running 在各发行版上的定义差异过大。
	MetricProcessCount = "process_count"
	// MetricCtxtRate 上下文切换速率（口径：kernel.context_switches 每秒增量）。
	MetricCtxtRate = "ctxt_rate"
	// MetricZombieCount 僵尸进程数（口径：processes.zombie）。
	MetricZombieCount = "zombie_count"
	// MetricUptime 系统运行时长（口径：agents.system_uptime_seconds，方向为「小于」）。
	MetricUptime = "uptime"
	// MetricNTPOffset NTP 时间偏移绝对值（口径：主机侧采集，单位秒）。
	MetricNTPOffset = "ntp_offset"
	// MetricReadonlyFS 只读文件系统数（口径：主机侧采集，白名单文件系统内的 ro 挂载）。
	MetricReadonlyFS = "readonly_fs"
	// MetricFSErrorCount 文件系统错误数（口径：主机侧 dmesg 滚动 1 小时计数）。
	MetricFSErrorCount = "fs_error_count"
	// MetricOOMCount OOM 事件数（口径：主机侧 dmesg 滚动 1 小时计数）。
	MetricOOMCount = "oom_count"
	// MetricHWErrorCount 硬件/内核错误数（口径：主机侧 dmesg 滚动 24 小时计数）。
	MetricHWErrorCount = "hw_error_count"
	// MetricDockerDown Docker 服务不可用（口径：主机侧探测，1 表示不可用）。
	MetricDockerDown = "docker_down"
	// MetricContainerCrash 容器异常退出数（口径：主机侧统计非 0 退出码容器）。
	MetricContainerCrash = "container_crash"
	// MetricCronFail 计划任务失败数（口径：中心 sa_job_log 滚动窗口内 status=1）。
	MetricCronFail = "cron_fail"
	// MetricBackupFail 备份任务失败数（口径：中心 sa_job_log 中备份类任务失败数）。
	MetricBackupFail = "backup_fail"
	// MetricPodCPU Pod CPU（口径：kubernetes_pod_container.cpu_usage_nanocores 按 Pod 求和后换算为毫核）。
	MetricPodCPU = "pod_cpu"
	// MetricPodMemory Pod 内存（口径：kubernetes_pod_container.memory_working_set_bytes 按 Pod 求和后换算为 MiB）。
	MetricPodMemory = "pod_memory"
)

// 指标数据来源常量。
//
// 分工依据见 AGENT.md §2.1（R11）：
//   - influx：Telegraf 采集的时序指标，走 InfluxDB 查询；
//   - agent：主机侧「运维事实」（快照值 / 事件计数），落 PostgreSQL agents 表；
//   - business：中心侧业务事实（计划任务、备份），直接查业务表。
const (
	// SourceInflux 时序库（Telegraf → InfluxDB）。
	SourceInflux = "influx"
	// SourceAgent 主机侧运维事实（Agent 心跳 → PostgreSQL）。
	SourceAgent = "agent"
	// SourceBusiness 中心侧业务事实（业务表 → PostgreSQL）。
	SourceBusiness = "business"
)

// 比较方向常量。
//
// 绝大多数指标「越大越坏」，但系统运行时长相反：刚重启时数值很小才是问题。
const (
	// OperatorGTE 大于等于（默认）。
	OperatorGTE = ">="
	// OperatorGT 大于。
	OperatorGT = ">"
	// OperatorLT 小于。
	OperatorLT = "<"
	// OperatorLTE 小于等于。
	OperatorLTE = "<="
)

// 指标分类常量（前端按分类分组展示，避免 23 个指标平铺一屏）。
const (
	// CategorySystem 系统类。
	CategorySystem = "system"
	// CategoryDisk 磁盘类。
	CategoryDisk = "disk"
	// CategoryNet 网络类。
	CategoryNet = "net"
	// CategoryContainer 容器类。
	CategoryContainer = "container"
	// CategoryEvent 事件类。
	CategoryEvent = "event"
)

// 平台标识常量（与 agents.os 的取值前缀一致）。
const (
	// PlatformLinux Linux。
	PlatformLinux = "linux"
	// PlatformWindows Windows。
	PlatformWindows = "windows"
)

// 默认阈值与判定期。取值依据：CPU/内存 5 分钟、负载 10 分钟、磁盘 30 分钟；
// 负载用「核数倍数」而非百分比（load5 是绝对值，必须归一化后才能跨机比较）。
const (
	// DefaultCPUWarning CPU 警告阈值（%）。
	DefaultCPUWarning = 85.0
	// DefaultCPUCritical CPU 严重阈值（%）。
	DefaultCPUCritical = 95.0
	// DefaultCPUForSeconds CPU 判定期（秒）。
	DefaultCPUForSeconds = 300

	// DefaultMemWarning 内存警告阈值（%）。
	DefaultMemWarning = 85.0
	// DefaultMemCritical 内存严重阈值（%）。
	DefaultMemCritical = 95.0
	// DefaultMemForSeconds 内存判定期（秒）。
	DefaultMemForSeconds = 300

	// DefaultLoadWarning 负载警告阈值（核数倍数）。
	DefaultLoadWarning = 1.0
	// DefaultLoadCritical 负载严重阈值（核数倍数）。
	DefaultLoadCritical = 2.0
	// DefaultLoadForSeconds 负载判定期（秒）。负载是慢变量，窗口更长。
	DefaultLoadForSeconds = 600

	// DefaultDiskWarning 磁盘警告阈值（%）。
	DefaultDiskWarning = 85.0
	// DefaultDiskCritical 磁盘严重阈值（%）。磁盘到 95% 往往已来不及处置，提前到 92%。
	DefaultDiskCritical = 92.0
	// DefaultDiskForSeconds 磁盘判定期（秒）。
	DefaultDiskForSeconds = 1800

	// DefaultBreachRatio 默认的窗口内超标点占比下限。
	DefaultBreachRatio = 0.9
	// DefaultLoadBreachRatio 负载类指标的占比下限（负载抖动更大，适当放宽）。
	DefaultLoadBreachRatio = 0.8
	// DefaultEventBreachRatio 事件类指标的占比下限。
	//
	// 事件计数是「窗口内发生几次」，采样点之间不连续（这次 2 次、下次 0 次很常见），
	// 用 0.9 会几乎永不触发；0.5 表示「窗口内过半采样点有事件」才升级为严重。
	DefaultEventBreachRatio = 0.5

	// DefaultRemindIntervalSeconds 警告级同级重申间隔（秒）。
	DefaultRemindIntervalSeconds = 1800
	// DefaultRemindIntervalCriticalSeconds 严重级同级重申间隔（秒）。
	//
	// 严重意味着「已经在伤业务」，需要比警告更快把人叫醒，所以默认更短。
	DefaultRemindIntervalCriticalSeconds = 600
	// DefaultCooldownSeconds 恢复后冷却时长（秒）。
	DefaultCooldownSeconds = 600
)

// defaultIgnoreFSTypes 磁盘判定默认忽略的伪文件系统：这些挂载点占用率会剧烈波动，
// 参与判定只会产生噪音。
var defaultIgnoreFSTypes = []string{"tmpfs", "devtmpfs", "overlay", "squashfs", "ramfs", "autofs", "nfs", "nfs4", "cifs"}

// RuleDefaults 是指标的内置默认规则值。
//
// 放在 MetricSpec 里一起下发给前端，好处是规则编辑器不必再硬编码一套兜底值
// （以前前端 fallbackRule 写死 85/95/300/0.9，新增指标后必然与后端不一致）。
type RuleDefaults struct {
	// Warning 默认警告阈值。
	Warning float64 `json:"warning"`
	// Critical 默认严重阈值。
	Critical float64 `json:"critical"`
	// ForSeconds 默认判定期（秒）；0 表示「立即判定」，不等持续。
	ForSeconds int64 `json:"forSeconds"`
	// BreachRatio 默认窗口内超标点占比下限。
	BreachRatio float64 `json:"breachRatio"`
	// Enabled 内置规则是否默认启用。
	Enabled bool `json:"enabled"`
}

// MetricSpec 描述一类可告警指标的口径与展示信息。
type MetricSpec struct {
	// Key 指标标识。
	Key string `json:"key"`
	// Name 中文名称。
	Name string `json:"name"`
	// Unit 单位：% / 倍 / °C / 个 / 次/秒 / 次 / 秒。
	Unit string `json:"unit"`
	// PerMount 是否按挂载点分别判定（仅磁盘类为 true，每个挂载点独立成条告警）。
	PerMount bool `json:"perMount"`
	// Source 数据来源：influx / agent / business。
	Source string `json:"source"`
	// Operator 比较方向：>= / > / < / <=；空视为 >=。
	Operator string `json:"operator"`
	// Category 分类：system / disk / net / container / event。
	Category string `json:"category"`
	// MaxValue 阈值上限；0 表示不限制（计数类、温度类）。
	MaxValue float64 `json:"maxValue"`
	// Platforms 支持的平台；空表示全平台。
	Platforms []string `json:"platforms"`
	// Explain 口径说明（前端展示与日志使用）。
	Explain string `json:"explain"`
	// Defaults 内置默认规则值。
	Defaults RuleDefaults `json:"defaults"`
}

// metricSpecs 内置指标定义，顺序固定（前端按此顺序展示，同分类内保持相邻）。
var metricSpecs = []MetricSpec{
	// --- 系统 ---
	{
		Key: MetricCPUUsage, Name: "CPU 利用率", Unit: "%", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategorySystem, MaxValue: 100,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "100 - usage_idle（整机合计）",
		Defaults:  RuleDefaults{Warning: DefaultCPUWarning, Critical: DefaultCPUCritical, ForSeconds: DefaultCPUForSeconds, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricMemUsage, Name: "内存利用率", Unit: "%", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategorySystem, MaxValue: 100,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "100 - available_percent（不含可回收的 cache）",
		Defaults:  RuleDefaults{Warning: DefaultMemWarning, Critical: DefaultMemCritical, ForSeconds: DefaultMemForSeconds, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricLoadPerCore, Name: "系统负载（5 分钟）", Unit: "倍", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategorySystem,
		Platforms: []string{PlatformLinux},
		Explain:   "load5 / 逻辑核数",
		Defaults:  RuleDefaults{Warning: DefaultLoadWarning, Critical: DefaultLoadCritical, ForSeconds: DefaultLoadForSeconds, BreachRatio: DefaultLoadBreachRatio, Enabled: true},
	},
	{
		Key: MetricSwapUsage, Name: "Swap 利用率", Unit: "%", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategorySystem, MaxValue: 100,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "swap.used_percent",
		Defaults:  RuleDefaults{Warning: 70, Critical: 85, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricCPUTemp, Name: "CPU 温度", Unit: "°C", Source: SourceAgent,
		Operator: OperatorGTE, Category: CategorySystem,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "agents.hardware_temperature_c（Agent 心跳上报的传感器读数）",
		Defaults:  RuleDefaults{Warning: 80, Critical: 90, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricProcessCount, Name: "进程总数", Unit: "个", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategorySystem,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "processes.total（全部进程数，非 running）",
		Defaults:  RuleDefaults{Warning: 500, Critical: 1000, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: false},
	},
	{
		Key: MetricCtxtRate, Name: "上下文切换速率", Unit: "次/秒", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategorySystem,
		Platforms: []string{PlatformLinux},
		Explain:   "kernel.context_switches 每秒增量（原始值是开机累计，直接比阈值会永久告警）",
		Defaults:  RuleDefaults{Warning: 100000, Critical: 300000, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: false},
	},
	{
		Key: MetricZombieCount, Name: "僵尸进程数", Unit: "个", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategorySystem,
		Platforms: []string{PlatformLinux},
		Explain:   "processes.zombie",
		Defaults:  RuleDefaults{Warning: 5, Critical: 20, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricUptime, Name: "系统运行时长", Unit: "秒", Source: SourceAgent,
		Operator: OperatorLT, Category: CategorySystem,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "agents.system_uptime_seconds；方向为「小于」，用于发现意外重启",
		Defaults:  RuleDefaults{Warning: 300, Critical: 120, ForSeconds: 0, BreachRatio: 1, Enabled: true},
	},

	// --- 磁盘 ---
	{
		Key: MetricDiskUsage, Name: "磁盘利用率", Unit: "%", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategoryDisk, MaxValue: 100, PerMount: true,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "used_percent（按挂载点，已排除伪文件系统）",
		Defaults:  RuleDefaults{Warning: DefaultDiskWarning, Critical: DefaultDiskCritical, ForSeconds: DefaultDiskForSeconds, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricDiskInodeUsage, Name: "磁盘 inode 利用率", Unit: "%", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategoryDisk, MaxValue: 100, PerMount: true,
		Platforms: []string{PlatformLinux},
		Explain:   "inode_used_percent（NTFS 无 inode 概念，仅 Linux）",
		Defaults:  RuleDefaults{Warning: 85, Critical: 92, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricDiskIOUtil, Name: "磁盘 IO 利用率", Unit: "%", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategoryDisk, MaxValue: 100,
		Platforms: []string{PlatformLinux},
		Explain:   "io_time 每秒增量 ÷ 10（单设备口径，不跨设备求和）",
		Defaults:  RuleDefaults{Warning: 85, Critical: 95, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: false},
	},

	// --- 网络 ---
	{
		Key: MetricNetErrRate, Name: "网卡错误速率", Unit: "次/秒", Source: SourceInflux,
		Operator: OperatorGT, Category: CategoryNet,
		Platforms: []string{PlatformLinux},
		Explain:   "net.err_in 每秒增量（累计计数器转速率）",
		Defaults:  RuleDefaults{Warning: 0, Critical: 1, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricTCPConn, Name: "TCP 连接数", Unit: "个", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategoryNet,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "netstat.tcp_established（不是监听端口数）",
		Defaults:  RuleDefaults{Warning: 1000, Critical: 5000, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: false},
	},

	// --- 容器 ---
	{
		Key: MetricDockerDown, Name: "Docker 服务不可用", Unit: "个", Source: SourceAgent,
		Operator: OperatorGT, Category: CategoryContainer,
		Platforms: []string{PlatformLinux},
		Explain:   "主机侧探测 docker 守护进程，1 表示不可用（采不到时为「未知」，不按 0 处理）",
		Defaults:  RuleDefaults{Warning: 0, Critical: 1, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricContainerCrash, Name: "容器异常退出数", Unit: "个", Source: SourceAgent,
		Operator: OperatorGT, Category: CategoryContainer,
		Platforms: []string{PlatformLinux},
		Explain:   "主机侧统计非 0 退出码容器数",
		Defaults:  RuleDefaults{Warning: 0, Critical: 1, ForSeconds: 60, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricPodCPU, Name: "Pod CPU", Unit: "毫核", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategoryContainer, PerMount: true,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "节点 Telegraf kubernetes 插件的 cpu_usage_nanocores，按 namespace/Pod 把容器加总后换算为毫核；未启用插件时无数据",
		Defaults:  RuleDefaults{Warning: 500, Critical: 1000, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: false},
	},
	{
		Key: MetricPodMemory, Name: "Pod 内存", Unit: "MiB", Source: SourceInflux,
		Operator: OperatorGTE, Category: CategoryContainer, PerMount: true,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "节点 Telegraf kubernetes 插件的 memory_working_set_bytes，按 namespace/Pod 把容器加总后换算为 MiB；未启用插件时无数据",
		Defaults:  RuleDefaults{Warning: 512, Critical: 1024, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: false},
	},

	// --- 事件 ---
	{
		Key: MetricNTPOffset, Name: "NTP 时间偏移", Unit: "秒", Source: SourceAgent,
		Operator: OperatorGTE, Category: CategoryEvent,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "主机侧取时钟偏移绝对值；未启用时间同步时为「未知」而非 0",
		Defaults:  RuleDefaults{Warning: 5, Critical: 30, ForSeconds: 300, BreachRatio: DefaultBreachRatio, Enabled: true},
	},
	{
		Key: MetricReadonlyFS, Name: "只读文件系统数", Unit: "个", Source: SourceAgent,
		Operator: OperatorGT, Category: CategoryEvent,
		Platforms: []string{PlatformLinux},
		Explain:   "白名单文件系统内的 ro 挂载数（排除 loop 镜像与 snap）",
		Defaults:  RuleDefaults{Warning: 0, Critical: 1, ForSeconds: 60, BreachRatio: DefaultEventBreachRatio, Enabled: true},
	},
	{
		Key: MetricFSErrorCount, Name: "文件系统错误数", Unit: "次", Source: SourceAgent,
		Operator: OperatorGT, Category: CategoryEvent,
		Platforms: []string{PlatformLinux},
		Explain:   "dmesg 中 EXT4/XFS 错误、只读重挂载等关键字，滚动 1 小时计数",
		Defaults:  RuleDefaults{Warning: 0, Critical: 1, ForSeconds: 60, BreachRatio: DefaultEventBreachRatio, Enabled: true},
	},
	{
		Key: MetricOOMCount, Name: "OOM 事件数", Unit: "次", Source: SourceAgent,
		Operator: OperatorGT, Category: CategoryEvent,
		Platforms: []string{PlatformLinux},
		Explain:   "dmesg 中 oom-killer 关键字，滚动 1 小时计数",
		Defaults:  RuleDefaults{Warning: 0, Critical: 1, ForSeconds: 60, BreachRatio: DefaultEventBreachRatio, Enabled: true},
	},
	{
		Key: MetricHWErrorCount, Name: "硬件错误数", Unit: "次", Source: SourceAgent,
		Operator: OperatorGT, Category: CategoryEvent,
		Platforms: []string{PlatformLinux},
		Explain:   "dmesg 中 Machine Check / Hardware Error / EDAC / PCIe 错误，滚动 24 小时计数",
		Defaults:  RuleDefaults{Warning: 0, Critical: 1, ForSeconds: 60, BreachRatio: DefaultEventBreachRatio, Enabled: false},
	},
	{
		Key: MetricCronFail, Name: "计划任务失败数", Unit: "次", Source: SourceBusiness,
		Operator: OperatorGT, Category: CategoryEvent,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "中心 sa_job_log 滚动 1 小时内 status=1 的条数",
		Defaults:  RuleDefaults{Warning: 0, Critical: 1, ForSeconds: 300, BreachRatio: DefaultEventBreachRatio, Enabled: true},
	},
	{
		Key: MetricBackupFail, Name: "备份任务失败数", Unit: "次", Source: SourceBusiness,
		Operator: OperatorGT, Category: CategoryEvent,
		Platforms: []string{PlatformLinux, PlatformWindows},
		Explain:   "中心 sa_job_log 中备份类任务滚动 24 小时内的失败条数",
		Defaults:  RuleDefaults{Warning: 0, Critical: 1, ForSeconds: 300, BreachRatio: DefaultEventBreachRatio, Enabled: true},
	},
}

// Metrics 返回内置指标定义（副本，调用方可安全修改）。
//
// 返回 Returns:
//   - specs ([]MetricSpec): 指标定义列表。
func Metrics() []MetricSpec {
	out := make([]MetricSpec, len(metricSpecs))
	copy(out, metricSpecs)
	return out
}

// MetricSpecOf 按标识查询指标定义。
//
// 参数 Parameters:
//   - key (string): 指标标识。
//
// 返回 Returns:
//   - spec (MetricSpec): 指标定义；未找到时为零值。
//   - found (bool): 是否存在。
func MetricSpecOf(key string) (MetricSpec, bool) {
	for _, spec := range metricSpecs {
		if spec.Key == key {
			return spec, true
		}
	}
	return MetricSpec{}, false
}

// OperatorOrDefault 返回指标的比较方向；未声明时回退到「大于等于」。
//
// 返回 Returns:
//   - operator (string): 比较方向。
func (s MetricSpec) OperatorOrDefault() string {
	if s.Operator == "" {
		return OperatorGTE
	}
	return s.Operator
}

// NormalizeOperator 把比较方向规整为符号形式。
//
// 同时接受英文别名（gte/gt/lt/lte）与符号（>=/>/</<=）：
// 前端下拉里写 "gte" 比写 ">=" 更不容易在 HTML 转义里出问题，
// 但库里统一存符号，避免出现「同一语义两种存储值」导致 Breach 判断走空分支。
//
// 参数 Parameters:
//   - operator (string): 原始比较方向。
//
// 返回 Returns:
//   - normalized (string): 符号形式；无法识别时回退为 OperatorGTE。
func NormalizeOperator(operator string) string {
	switch strings.ToLower(strings.TrimSpace(operator)) {
	case "gte", ">=", "ge":
		return OperatorGTE
	case "gt", ">":
		return OperatorGT
	case "lt", "<":
		return OperatorLT
	case "lte", "<=", "le":
		return OperatorLTE
	default:
		return OperatorGTE
	}
}

// ValidOperator 判断比较方向是否合法。
//
// 参数 Parameters:
//   - operator (string): 比较方向（符号或英文别名）。
//
// 返回 Returns:
//   - ok (bool): 是否合法。
func ValidOperator(operator string) bool {
	switch strings.ToLower(strings.TrimSpace(operator)) {
	case "gte", ">=", "ge", "gt", ">", "lt", "<", "lte", "<=", "le":
		return true
	default:
		return false
	}
}

// SupportsOS 判断该指标在给定操作系统上是否可采集。
//
// 用途：告警规则是全局/角色级的，而主机是 Linux + Windows 混合的。
// 一条「磁盘 inode 利用率」规则若在 Windows 主机上照常判定，只会得到恒 0
// 或「未知」，前者制造假安全、后者制造假故障——两者都比不判定更糟。
//
// 参数 Parameters:
//   - os (string): 主机操作系统标识（agents.os，可能是 "linux"/"windows"/"Windows Server" 等）。
//
// 返回 Returns:
//   - supported (bool): 是否支持；平台列表为空或系统标识为空时视为支持。
func (s MetricSpec) SupportsOS(os string) bool {
	if len(s.Platforms) == 0 || strings.TrimSpace(os) == "" {
		return true
	}
	normalized := strings.ToLower(strings.TrimSpace(os))
	for _, platform := range s.Platforms {
		if strings.HasPrefix(normalized, strings.ToLower(platform)) {
			return true
		}
	}
	return false
}

// CategoryLabel 返回分类的中文名。
//
// 参数 Parameters:
//   - category (string): 分类标识。
//
// 返回 Returns:
//   - label (string): 中文名；未知分类原样返回。
func CategoryLabel(category string) string {
	switch category {
	case CategorySystem:
		return "系统"
	case CategoryDisk:
		return "磁盘"
	case CategoryNet:
		return "网络"
	case CategoryContainer:
		return "容器"
	case CategoryEvent:
		return "事件"
	default:
		return category
	}
}

// RuleParams 是 AlertRule.ParamsJSON 的结构化视图。
type RuleParams struct {
	// IgnoreFSTypes 忽略的文件系统（磁盘指标）；为空时使用内置默认集合。
	IgnoreFSTypes []string `json:"ignoreFstypes,omitempty"`
	// IncludeMounts 仅判定这些挂载点；为空表示全部（排除 IgnoreFSTypes 后）。
	IncludeMounts []string `json:"includeMounts,omitempty"`
	// TopN 归因进程条数；0 表示使用配置段中的默认值。
	TopN int `json:"topN,omitempty"`
}

// ParseParams 解析规则扩展参数。
//
// 参数 Parameters:
//   - raw (string): JSON 文本，可为空或非法。
//
// 返回 Returns:
//   - params (RuleParams): 解析结果；为空或非法时返回内置默认参数。
func ParseParams(raw string) RuleParams {
	params := RuleParams{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return params
	}
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		// 参数非法不应影响告警本身，退化为默认参数。
		return RuleParams{}
	}
	return params
}

// MarshalParams 序列化规则扩展参数；空参数返回空字符串，避免写入无意义的 "{}"。
//
// 参数 Parameters:
//   - params (RuleParams): 参数。
//
// 返回 Returns:
//   - raw (string): JSON 文本。
func MarshalParams(params RuleParams) string {
	if len(params.IgnoreFSTypes) == 0 && len(params.IncludeMounts) == 0 && params.TopN == 0 {
		return ""
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return ""
	}
	return string(raw)
}

// EffectiveIgnoreFSTypes 返回磁盘判定实际使用的忽略文件系统集合。
//
// 参数 Parameters:
//   - params (RuleParams): 规则扩展参数。
//
// 返回 Returns:
//   - fstypes ([]string): 忽略的文件系统（未配置时为内置默认集合）。
func EffectiveIgnoreFSTypes(params RuleParams) []string {
	if len(params.IgnoreFSTypes) == 0 {
		return defaultIgnoreFSTypes
	}
	return params.IgnoreFSTypes
}

// DefaultRules 返回内置默认规则（全局层）。
//
// 首次启动且全局层没有任何规则时落库，保证开箱即可产生告警；之后以数据库为准。
//
// 规则集对齐 OpsMini 的 23 条内置规则（CPU/内存/磁盘/inode/负载/Swap/IO/网卡错误/
// TCP 连接/温度/进程/上下文切换/僵尸/运行时长，以及 NTP/只读挂载/文件系统错误/OOM/
// 硬件错误/Docker/容器退出/计划任务/备份共 9 条事件型规则），阈值映射到本模块的双阈值模型。
//
// 返回 Returns:
//   - rules ([]AlertRule): 默认规则列表。
func DefaultRules() []AlertRule {
	rules := make([]AlertRule, 0, len(metricSpecs))
	for _, spec := range metricSpecs {
		rule := AlertRule{
			Name:                          spec.Name,
			MetricKey:                     spec.Key,
			Operator:                      spec.OperatorOrDefault(),
			WarningThreshold:              spec.Defaults.Warning,
			CriticalThreshold:             spec.Defaults.Critical,
			ForSeconds:                    spec.Defaults.ForSeconds,
			BreachRatio:                   spec.Defaults.BreachRatio,
			RemindIntervalSeconds:         DefaultRemindIntervalSeconds,
			RemindIntervalCriticalSeconds: DefaultRemindIntervalCriticalSeconds,
			CooldownSeconds:               DefaultCooldownSeconds,
			Enabled:                       spec.Defaults.Enabled,
		}
		if spec.PerMount {
			rule.ParamsJSON = MarshalParams(RuleParams{IgnoreFSTypes: defaultIgnoreFSTypes})
		}
		rules = append(rules, rule)
	}
	return rules
}

// EffectiveRule 是一台主机某个指标的最终生效规则，并标注来源层级。
type EffectiveRule struct {
	// AlertRule 生效的规则内容。
	AlertRule
	// Source 生效来源：global / role / agent。
	Source string `json:"source"`
}

// ResolveEffective 按「全局 → 角色 → 单机」优先级合并规则，得到该主机每个指标的生效规则。
//
// 参数 Parameters:
//   - rules ([]AlertRule): 本模块管理的全部规则（含各层级）。
//   - agentID (string): 主机标识。
//   - role (string): 主机角色（Agent 上报的 role 标签，可能为空）。
//
// 返回 Returns:
//   - effective (map[string]EffectiveRule): key 为指标标识。
func ResolveEffective(rules []AlertRule, agentID, role string) map[string]EffectiveRule {
	result := make(map[string]EffectiveRule, len(metricSpecs))
	// 按层级由低到高依次覆盖，保证「单机 > 角色 > 全局」。
	for _, layer := range []string{ScopeGlobal, ScopeRole, ScopeAgent} {
		for _, rule := range rules {
			if rule.Scope != layer || rule.MetricKey == "" {
				continue
			}
			switch layer {
			case ScopeGlobal:
				if rule.Target != "" {
					continue
				}
			case ScopeRole:
				// 角色为空时角色层不参与，避免「空角色」规则误命中全部主机。
				if role == "" || rule.Target != role {
					continue
				}
			case ScopeAgent:
				if rule.Target != agentID {
					continue
				}
			}
			result[rule.MetricKey] = EffectiveRule{AlertRule: rule, Source: layer}
		}
	}
	return result
}

// BuildDedupKey 生成告警去重键：同一主机同一指标（磁盘指标再加挂载点）在持续期间只保留一条，
// 与 collector 端「离线告警」共用同一套去重约定（dedup_key 唯一索引）。
//
// 参数 Parameters:
//   - metricKey (string): 指标标识。
//   - agentID (string): 主机标识。
//   - target (string): 告警目标（磁盘为挂载点，其余为空）。
//
// 返回 Returns:
//   - key (string): 去重键。
func BuildDedupKey(metricKey, agentID, target string) string {
	if target == "" {
		return metricKey + ":agent:" + agentID
	}
	return metricKey + ":agent:" + agentID + ":" + target
}

// FormatThreshold 把「比较方向 + 阈值 + 单位」渲染成规则页「条件」列的文本。
//
// 展示层对齐 OpsMini 的 `> 90%` 写法，但**存储层仍是结构化双阈值**——
// 这里是单向渲染，不做反向解析（OpsMini 的正则解析正是它的技术债来源）。
//
// 参数 Parameters:
//   - spec (MetricSpec): 指标定义。
//   - threshold (float64): 阈值。
//
// 返回 Returns:
//   - text (string): 形如 "> 90%"。
func FormatThreshold(spec MetricSpec, threshold float64) string {
	return spec.OperatorOrDefault() + " " + TrimFloat(threshold) + spec.Unit
}

// FormatDuration 把秒数渲染成「5 分钟」「0 分钟」这类文本（规则页「持续时长」列）。
//
// 参数 Parameters:
//   - seconds (int64): 秒数。
//
// 返回 Returns:
//   - text (string): 人读时长。
func FormatDuration(seconds int64) string {
	if seconds <= 0 {
		return "0 分钟"
	}
	if seconds%3600 == 0 {
		return TrimFloat(float64(seconds/3600)) + " 小时"
	}
	return TrimFloat(float64(seconds)/60) + " 分钟"
}

// TrimFloat 去掉浮点数多余的小数位（85.0 → "85"，1.25 → "1.25"）。
//
// 参数 Parameters:
//   - v (float64): 数值。
//
// 返回 Returns:
//   - text (string): 紧凑文本。
func TrimFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// FormatValue 按指标单位格式化数值。
//
// 单位决定小数位，而不是统一 `%.1f`：进程数写成「487.0 个」、事件数写成「2.0 次」
// 都会让运维怀疑数据精度（OpsMini 把负载渲染成「3.9%」就是同类问题）。
//
// 参数 Parameters:
//   - spec (MetricSpec): 指标定义。
//   - v (float64): 数值。
//
// 返回 Returns:
//   - text (string): 形如 "96.2%" / "487 个" / "100000 次/秒"。
func FormatValue(spec MetricSpec, v float64) string {
	switch spec.Unit {
	case "%", "°C", "倍":
		return strconv.FormatFloat(v, 'f', 1, 64) + spec.Unit
	default:
		return strconv.FormatFloat(v, 'f', 0, 64) + spec.Unit
	}
}

// DecorateRules 为规则填充展示字段（指标名、单位、条件文本、持续时长、通知窗口）。
//
// 前端不再自己拼「>= 80%」这类文本：拼装规则散落在前端后，
// 单位换算（秒→分钟）、方向符号、精度三者必然出现前后端不一致。
//
// 参数 Parameters:
//   - rules ([]AlertRule): 规则列表（就地修改）。
func DecorateRules(rules []AlertRule) {
	for i := range rules {
		spec, ok := MetricSpecOf(rules[i].MetricKey)
		if !ok {
			continue
		}
		rules[i].MetricName = spec.Name
		rules[i].Unit = spec.Unit
		rules[i].Category = spec.Category
		rules[i].Source = spec.Source
		rules[i].Condition = FormatThreshold(spec, rules[i].WarningThreshold) +
			" / " + FormatThreshold(spec, rules[i].CriticalThreshold)
		rules[i].Duration = FormatDuration(rules[i].ForSeconds)
		if rules[i].NotifyWindowSeconds > 0 {
			rules[i].NotifyWindow = FormatDuration(rules[i].NotifyWindowSeconds)
		}
	}
}
