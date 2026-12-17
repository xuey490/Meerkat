package perception

// 能力声明（对标 OpsMini sentinel/capabilities.go）。
//
// 为什么要有这一层：Windows 上（以及任何平台上）采集器拿不到数据的路径不止
// 一种——平台根本不支持、管理员没开、环境不满足（如 auth.log 不可读）。
// 如果不说出来，界面上的「0 信号」会被读成「一切正常」，实际是「根本没人看」
// ——假阴性比误报危险得多，因为它让人放心。
//
// 能力由 Worker 按平台与当前配置计算，经心跳上报（Heartbeat
// perception_capabilities_json），中心事件中心据此在信号流筛选器里禁用
// 不可用项并给出原因。

// 平台感知信号大类（与中心事件中心 Signal.Kind 同名同义）。
//
// change/config/package/... 六源是变更模块的事，能力声明里合并为 "change"。
const (
	SignalKindChange = "change"
	SignalKindMetric = "metric"
	SignalKindLog    = "log"
	SignalKindAuth   = "auth"
	SignalKindFile   = "file"
	SignalKindProc   = "proc"
	SignalKindNet    = "net"
)

// 平台信号场景（与中心事件中心 Family 同名同义）。
const (
	FamilyProcAnomaly  = "proc.anomaly"
	FamilyNetAnomaly   = "net.anomaly"
	FamilyLogGrowth    = "log_growth"
	FamilyWebshell     = "webshell"
	FamilyFileIntegrity = "file.integrity"
)

// Capability 说明某一类感知能力在当前平台上是否真的在工作。
type Capability struct {
	// Key 是稳定的机器标识（change/log/auth/file/proc/net/metric），
	// 前端用它做判断，不要用本地化名称。
	Key string `json:"key"`
	// Enabled 是否可用。
	Enabled bool `json:"enabled"`
	// Reason 只在不可用时给出，说明为什么、以及能不能补救。
	Reason string `json:"reason,omitempty"`
}

// capabilitiesOf 计算当前平台与配置下的能力表。
//
// 判定顺序：源开关（管理员可关，缺省启用）→ 平台支持。
// metric 与 change 的信号生产不在本机（metric 由中心告警引擎桥接、change 由
// 快照 diff 源产出，均跨平台可用），恒为可用。
func capabilitiesOf(opts Options) []Capability {
	return []Capability{
		{Key: SignalKindChange, Enabled: true},
		{Key: SignalKindMetric, Enabled: true},
		capProc(opts),
		capNet(opts),
		capAuth(opts),
		capFile(opts),
		capLog(opts),
	}
}

// disabledBySwitch 返回「管理员关闭」时的能力条目。
func disabledBySwitch(key string) Capability {
	return Capability{Key: key, Enabled: false, Reason: "已在采集设置中关闭"}
}

func capProc(opts Options) Capability {
	if !sourceEnabled(opts, SignalKindProc) {
		return disabledBySwitch(SignalKindProc)
	}
	// gopsutil 全平台可用（Linux /proc、Windows NtQuerySystemInformation）。
	return Capability{Key: SignalKindProc, Enabled: true}
}

func capNet(opts Options) Capability {
	if !sourceEnabled(opts, SignalKindNet) {
		return disabledBySwitch(SignalKindNet)
	}
	// Linux 读 /proc/net/tcp；Windows 走 gopsutil（GetExtendedTcpTable）。
	if runtimeSupported(SignalKindNet) {
		return Capability{Key: SignalKindNet, Enabled: true}
	}
	return Capability{Key: SignalKindNet, Enabled: false, Reason: "当前平台暂未实现外联采集"}
}

func capAuth(opts Options) Capability {
	if !sourceEnabled(opts, SignalKindAuth) {
		return disabledBySwitch(SignalKindAuth)
	}
	if runtimeSupported(SignalKindAuth) {
		return Capability{Key: SignalKindAuth, Enabled: true}
	}
	return Capability{Key: SignalKindAuth, Enabled: false, Reason: "当前平台暂未实现登录审计采集"}
}

func capFile(opts Options) Capability {
	if !sourceEnabled(opts, SignalKindFile) {
		return disabledBySwitch(SignalKindFile)
	}
	// Linux：WebRoots WebShell 扫描 + authorized_keys 监控；
	// Windows：关键文件（启动项/计划任务/PowerShell profile）FIM。
	return Capability{Key: SignalKindFile, Enabled: true}
}

func capLog(opts Options) Capability {
	if !sourceEnabled(opts, SignalKindLog) {
		return disabledBySwitch(SignalKindLog)
	}
	// Windows 的日志在事件日志（.evtx）里，文本 tail 的增长检测模型套不上去
	//（与 OpsMini 同样的取舍：做不到就如实声明，而不是空转冒充正常）。
	if runtimeSupported(SignalKindLog) {
		return Capability{Key: SignalKindLog, Enabled: true}
	}
	return Capability{
		Key: SignalKindLog, Enabled: false,
		Reason: "Windows 的日志在事件日志（.evtx）里，需要 EvtQuery 读取；当前按文本 tail 实现的增长检测不适用，因此不产生日志信号",
	}
}
