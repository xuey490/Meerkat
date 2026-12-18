export interface MonitorOverview {
  total: number;
  online: number;
  suspect: number;
  offline: number;
  activeAlerts: number;
  telegrafStale: number;
  telegrafDown: number;
}

export interface MonitorAgent {
  id: string;
  hostname: string;
  currentIp: string;
  os: string;
  osVersion: string;
  architecture: string;
  environment: string;
  site: string;
  role: string;
  agentVersion: string;
  telegrafVersion: string;
  onlineState: string;
  telegrafState: string;
  lastHeartbeatAt: string;
  lastMetricAt: string;
  memoryTotalBytes: number;
  memoryUsedBytes: number;
  processCount: number;
  listeningPortCount: number;
  queueBytes: number;
  queueCapacityBytes: number;
  queueUsagePercent: number;
  load1: number;
  systemUptimeSeconds: number;
  cpuModel: string;
  physicalCpuCores: number;
  logicalCpuCores: number;
  hardwareTemperatureC: number;
}

export interface PageResult<T> {
  list: T[];
  total: number;
}

export interface MonitorAlert {
  id: number;
  agentId: string;
  targetId: string;
  dedupKey: string;
  state: string;
  currentValue: number;
  firstFiredAt: string;
  recoveredAt?: string;
  acknowledged: boolean;
  silencedUntil?: string;
  updatedAt: string;
  /** 指标标识（仅资源告警；历史数据为空） */
  metricKey?: string;
  /** 告警级别：warning / critical */
  level?: string;
  /** 归因与系统上下文快照（JSON 文本） */
  detailsJson?: string;
  /** 最近一次评估仍处于该状态的时间 */
  lastSeenAt?: string;
  /** 本轮告警期间的重申次数（级别变化或恢复时清零） */
  repeatCount?: number;
  /** 最近一次重申时间；为空表示尚未重申过 */
  lastRepeatedAt?: string;
  /**
   * 告警结束时间；为空表示仍在活动。
   *
   * 结束有两种来源：人工在告警中心确认，或指标自动回落正常。
   * 它只标记「这条告警结束了」——`state` 仍如实反映指标状态，
   * 所以被确认结束的告警 state 可能仍是 critical。
   */
  closedAt?: string;
  /** 结束原因：acknowledged（人工确认）/ recovered（自动恢复）/ unavailable（指标不可用）；未结束时为空 */
  closeReason?: string;
  /** 触发该告警的规则名称（指标中文名 + 级别）；历史数据可能为空 */
  ruleName?: string;
  /** 告警内容（人读一句话，如「CPU 利用率 92.5% 超过阈值 90%」） */
  message?: string;
  /** 最近一次成功推送的时间；为空表示尚未推送出去（仅面板可见） */
  notifiedAt?: string;
}

/** 指标取值来源 */
export type AlertMetricSource = "influx" | "agent" | "business";

/** 指标分类 */
export type AlertMetricCategory = "system" | "disk" | "net" | "container" | "event";

/** 比较方向 */
export type AlertOperator = ">=" | ">" | "<" | "<=";

/** 指标的默认规则（新增指标时按此初始化，前端不再硬编码兜底值） */
export interface AlertRuleDefaults {
  warning: number;
  critical: number;
  forSeconds: number;
  breachRatio: number;
  enabled: boolean;
}

/** 资源告警的指标口径定义 */
export interface AlertMetricSpec {
  key: string;
  name: string;
  unit: string;
  perMount: boolean;
  explain: string;
  /** 取值来源：influx（Telegraf→时序库）/ agent（Agent 心跳）/ business（中心业务表） */
  source: AlertMetricSource;
  /** 比较方向 */
  operator: AlertOperator;
  /** 分类，前端按分类分组展示 */
  category: AlertMetricCategory;
  /** 阈值上限；0 表示不限制（速率、连接数这类指标远超 100） */
  maxValue: number;
  /** 支持的操作系统前缀（linux / windows），用于提示「本指标在该平台不可采集」 */
  platforms: string[];
  /** 默认规则 */
  defaults: AlertRuleDefaults;
}

/** 资源告警规则（全局 / 角色 / 单机三层共用同一结构） */
export interface AlertRule {
  id?: number;
  metricKey: string;
  scope: string;
  target: string;
  warningThreshold: number;
  criticalThreshold: number;
  forSeconds: number;
  breachRatio: number;
  remindIntervalSeconds: number;
  /** 严重级（critical）的重申间隔（秒），0 表示不重申 */
  remindIntervalCriticalSeconds: number;
  cooldownSeconds: number;
  /** 通知抑制窗口（秒）：同一告警在窗口内只推送一次，0 表示每次都推 */
  notifyWindowSeconds: number;
  paramsJson: string;
  enabled: boolean;
  createdAt?: string;
  updatedAt?: string;
  /** 比较方向（>= / > / < / <=） */
  operator?: AlertOperator;
  // --- 以下为后端填充的展示字段，前端不再自行拼接 ---
  /** 指标中文名 */
  metricName?: string;
  /** 单位 */
  unit?: string;
  /** 分类 */
  category?: AlertMetricCategory;
  /** 取值来源 */
  source?: AlertMetricSource;
  /** 阈值条件可读文本，如「>= 80% / >= 90%」 */
  condition?: string;
  /** 判定期可读文本，如「5 分钟」 */
  duration?: string;
  /** 通知抑制窗口可读文本 */
  notifyWindow?: string;
  /** 绑定的通知渠道主键 */
  channelIds?: number[];
}

/** 保存规则的请求体 */
export interface AlertRulePayload {
  metricKey: string;
  warningThreshold: number;
  criticalThreshold: number;
  forSeconds: number;
  breachRatio: number;
  remindIntervalSeconds: number;
  /** 严重级（critical）的重申间隔（秒），0 表示不重申 */
  remindIntervalCriticalSeconds: number;
  cooldownSeconds: number;
  /** 通知抑制窗口（秒） */
  notifyWindowSeconds: number;
  /** 比较方向；留空按指标默认方向 */
  operator?: AlertOperator;
  paramsJson: string;
  enabled: boolean;
}

/** 单机规则视图中的单个指标 */
export interface AgentAlertRuleItem {
  metric: AlertMetricSpec;
  /** 当前生效规则 */
  effective: AlertRule;
  /** 生效来源：global / role / agent；为空表示三级都未配置 */
  source: string;
  /** 单机覆盖值；为空表示继承 */
  override: AlertRule | null;
}

/** 单机规则视图 */
export interface AgentAlertRules {
  agentId: string;
  role: string;
  items: AgentAlertRuleItem[];
}

/** 进程归因项 */
export interface AlertAttribution {
  process: string;
  pid?: number;
  user?: string;
  cpuPercent: number;
  memoryRssMb: number;
  memoryPercent?: number;
  /** 数据来源：procstat / heartbeat */
  source: string;
}

/** 系统上下文 */
export interface AlertSystemContext {
  load1: number;
  cpuCores: number;
  loadPerCore: number;
  memoryUsedPercent: number;
  swapUsedPercent?: number;
  iowaitPercent?: number;
  processCount?: number;
}

/** 告警详情快照（details_json 的结构） */
export interface AlertReport {
  ts: string;
  event: string;
  level: string;
  agent: { id: string; hostname?: string; ip?: string; role?: string };
  metric: {
    key: string;
    name: string;
    unit: string;
    explain: string;
    value: number;
    warning: number;
    critical: number;
    threshold: number;
    target?: string;
    windowSeconds: number;
    sustainedSeconds: number;
    breachPoints: number;
    totalPoints: number;
    breachRatio: number;
  };
  ruleSource: string;
  cpuDetail?: { user: number; system: number; iowait: number };
  attribution?: AlertAttribution[];
  context: AlertSystemContext;
  correlated?: string[];
  message: string;
}

/** 告警状态流转事件 */
export interface AlertEvent {
  id: number;
  alertId: number;
  event: string;
  fromState: string;
  toState: string;
  value: number;
  message: string;
  createdAt: string;
}

/** 告警详情（含流转时间线） */
export interface AlertDetail {
  alert: MonitorAlert;
  events: AlertEvent[];
}

export interface MetricPoint {
  time: string;
  field: string;
  value: string | number;
  tags: Record<string, string>;
}

/**
 * 时序查询参数。
 *
 * 取值一律以字符串/数字传递（空值由调用方剔除）：
 * - measurement：指标类型，必须在后端白名单内；
 * - start / end：查询区间，如 `-30m`、`-1h` 或 RFC3339；
 * - field：字段白名单，逗号分隔；
 * - aggregate：mean / max / min / sum / last / first / count，或 rate（计数器转每秒速率）；
 * - window：聚合窗口，如 `1m`、`5m`（有 aggregate 时生效）；
 * - limit：单序列点数上限。
 */
export type MetricQueryParams = Record<string, string | number>;

/** 指标聚合方式：rate 表示把累计计数器换算为每秒速率。 */
export type MetricAggregate =
  "mean" | "median" | "max" | "min" | "sum" | "first" | "last" | "count" | "rate";

/** CPU 使用率构成（百分比）。 */
export interface MonitorCPUSnapshot {
  total: number;
  user: number;
  system: number;
  /** 等待 IO 占比，仅 Linux 采集 */
  iowait: number;
  /** 空闲占比，仅 Linux 采集 */
  idle: number;
  /** 取数口径：取到数据时为 "cpu"（Telegraf 原生 cpu 插件，两端通用）；为空表示该主机没采到 cpu 指标 */
  source: string;
}

/** 物理内存用量（字节）。 */
export interface MonitorMemorySnapshot {
  totalBytes: number;
  usedBytes: number;
  availableBytes: number;
  usedPercent: number;
}

/** 交换分区用量（字节）；Windows 未采集，字段为 0。 */
export interface MonitorSwapSnapshot {
  totalBytes: number;
  usedBytes: number;
  freeBytes: number;
  usedPercent: number;
}

/** 系统负载与系统级计数。 */
export interface MonitorLoadSnapshot {
  load1: number;
  load5: number;
  load15: number;
  /** 处理器队列长度，仅 Windows 采集 */
  queueLength: number;
  /** 处理器队列长度是否真的采到；false 时不要把它当成 0（应显示暂无数据） */
  hasQueue: boolean;
  uptimeSeconds: number;
  /** 登录用户数，仅 Linux 采集 */
  users: number;
  cpuCores: number;
}

/** 进程状态计数。 */
export interface MonitorProcessesSnapshot {
  total: number;
  running: number;
  sleeping: number;
  blocked: number;
  zombies: number;
}

/**
 * 连接数统计。
 *
 * 三项全为 0 表示该主机未启用 Telegraf netstat 插件，展示层应回退到心跳上报的监听端口数。
 */
export interface MonitorNetstatSnapshot {
  tcp: number;
  udp: number;
  total: number;
}

/** 单个挂载点的容量与使用率。 */
export interface MonitorDiskSnapshot {
  path: string;
  fstype: string;
  device: string;
  totalBytes: number;
  usedBytes: number;
  freeBytes: number;
  usedPercent: number;
}

/** 单个块设备的实时吞吐与 IOPS。 */
export interface MonitorDiskIOSnapshot {
  name: string;
  readBytesPerSec: number;
  writeBytesPerSec: number;
  readIops: number;
  writeIops: number;
}

/** 单个网卡的实时上下行速率（字节/秒）。 */
export interface MonitorNetworkSnapshot {
  name: string;
  upBytesPerSec: number;
  downBytesPerSec: number;
}

/** 服务器详情「主机概况」的当前值快照。 */
export interface MonitorSnapshot {
  cpu: MonitorCPUSnapshot;
  memory: MonitorMemorySnapshot;
  swap: MonitorSwapSnapshot;
  load: MonitorLoadSnapshot;
  processes: MonitorProcessesSnapshot;
  netstat: MonitorNetstatSnapshot;
  /** 挂载点容量列表，按使用率倒序 */
  disks: MonitorDiskSnapshot[];
  /** 块设备吞吐列表，按读写合计倒序 */
  diskIo: MonitorDiskIOSnapshot[];
  /** 网卡速率列表，按上下行合计倒序 */
  networks: MonitorNetworkSnapshot[];
  collectedAt: string;
}

/**
 * 目标主机的时区与时钟（SSH 实时采集，仅 Linux）。
 *
 * 与 MonitorSnapshot 的区别：快照来自 Telegraf 上报（10~30 秒粒度、Linux/Windows 通用），
 * 本结构只能走 SSH 实时取——时区和时钟偏移不在 Telegraf 的采集范围内。
 */
export interface MonitorHostClock {
  /** 目标机是否支持采集；Windows 为 false，此时只用 reason。 */
  supported: boolean;
  /** 不支持的原因（supported 为 false 时非空）。 */
  reason: string;
  /** 时区名，如 Asia/Shanghai；取不到时为空串（界面应显示「未知」）。 */
  timezone: string;
  /** UTC 偏移，形如 +0800；取不到时为空串。 */
  utcOffset: string;
  /** 远端 Unix 时间（秒，含小数）。界面据此让钟面时间继续走字。 */
  remoteEpoch: number;
  /** 远端时间（按远端自己的 UTC 偏移渲染的 RFC3339）。 */
  remoteTime: string;
  /** 远端时钟相对服务端的偏移（秒，正数表示远端更快）。精度约 ±RTT/2，属估算值。 */
  offsetSeconds: number;
  /** 本次采集的 SSH 往返耗时（毫秒），即上面误差量级的来源。 */
  roundTripMs: number;
  /**
   * 发行版名称，如 Ubuntu 20.04.3 LTS；取不到时为空串。
   *
   * 只能从目标机取：agents 表的 osVersion 存的是内核串（Linux 5.15.0-139-generic）。
   */
  osName: string;
  /** 机器架构（uname -m），如 x86_64；取不到时为空串。 */
  machine: string;
}

/** 目标主机上的一条监听端口（SSH 实时查询）。 */
export interface MonitorListeningPort {
  /** 协议：tcp / udp。 */
  protocol: string;
  /** 本地地址:端口，如 0.0.0.0:22、[::]:5902。 */
  local: string;
  /** 监听进程，形如 99113/sshd；多进程共享同一端口时以逗号分隔；非 root 时为空。 */
  process: string;
}

/** 目标主机上的一个 systemd 服务单元（SSH 实时查询）。 */
export interface MonitorServiceUnit {
  /** 单元名，如 ssh.service。 */
  unit: string;
  /** 运行状态：active / inactive / failed。 */
  active: string;
  /** 细分状态：running / exited / dead / failed。 */
  sub: string;
  /** 自启状态：enabled / disabled / static / generated；取不到时为空串。 */
  startup: string;
  /** 单元描述。 */
  description: string;
  /**
   * 是否禁止在界面上操作。
   *
   * 由**服务端**判定（核心系统、网络、防火墙、审计相关服务为 true）：
   * 判定与放行共用同一份规则，不存在绕过界面就绕过限制的可能。
   */
  protected: boolean;
  /** 禁止操作的原因；可操作时为空串。 */
  blockReason: string;
}

/** 服务单元的详细信息（SSH 实时查询，仅 Linux）。 */
export interface MonitorServiceDetail {
  /** 单元名，如 acpid.service。 */
  unit: string;
  /** 单元描述。 */
  description: string;
  /** 加载状态：loaded / not-found / masked。 */
  loadState: string;
  /** 运行状态：active / inactive / failed。 */
  activeState: string;
  /** 细分状态：running / exited / dead / failed。 */
  subState: string;
  /** 自启状态：enabled / disabled / static；取不到时为空串。 */
  unitFileState: string;
  /** 主进程号；0 表示当前没有主进程。 */
  mainPID: number;
  /** 当前内存占用（字节）；未知时为 0。 */
  memoryBytes: number;
  /** 内存是否不受限（MemoryCurrent=infinity）。界面上必须与「占用 0 字节」区分开。 */
  memoryUnlimited: boolean;
  /** 单元文件路径；未落盘时为空串。 */
  fragmentPath: string;
  /** 启动命令（systemd 的原始描述串）。 */
  execStart: string;
  /** 主进程启动时间（2006-01-02 15:04:05）；未知时为空串。 */
  startedAt: string;
  /** 已自动重启次数。 */
  restarts: number;
  /** 是否禁止在界面上操作（与列表同一判定）。 */
  protected: boolean;
  /** 禁止操作的原因；可操作时为空串。 */
  blockReason: string;
}

/** 服务日志的一行。 */
export interface MonitorServiceLogLine {
  /** 时间戳（目标机本地时间，形如 2026-10-06T23:02:15-0700）；无时间戳的行（如 "-- Reboot --"）为空串。 */
  time: string;
  /** 日志正文（不含时间戳）。 */
  message: string;
}

/** 进程的 IO 计数。 */
export interface MonitorProcessIO {
  /** 读出的字节总数（含缓存命中）。 */
  rchar: number;
  /** 写入的字节总数（含缓存命中）。 */
  wchar: number;
  /** 真正从存储层读到的字节数。 */
  readBytes: number;
  /** 真正写到存储层的字节数。 */
  writeBytes: number;
}

/** 进程文件描述符按类型的计数。 */
export interface MonitorProcessFDCounts {
  /** 总数。 */
  total: number;
  /** 普通文件数。 */
  file: number;
  /** 套接字数。 */
  socket: number;
  /** 管道数。 */
  pipe: number;
  /** 匿名 inode 数（eventfd、epoll 等内核对象）。 */
  anon: number;
  /** 设备文件数。 */
  device: number;
  /** 无法归类的数量。 */
  other: number;
}

/** 进程的详细信息（SSH 实时查询，仅 Linux）。 */
export interface MonitorProcessDetail {
  /** 进程号。 */
  pid: number;
  /** 进程名（内核视角的 comm）。 */
  name: string;
  /** 状态原文，如 "S (sleeping)"。 */
  state: string;
  /** 父进程号。 */
  ppid: number;
  /** 线程数。 */
  threads: number;
  /** 可执行文件路径；内核线程或权限不足时为空串。 */
  exe: string;
  /** 工作目录；权限不足时为空串。 */
  cwd: string;
  /** 完整命令行；内核线程为空。 */
  command: string;
  /** 启动时间（2006-01-02 15:04:05）；未知时为空串。 */
  startedAt: string;
  /** 物理内存占用（字节）。 */
  rssBytes: number;
  /** 虚拟内存占用（字节）。 */
  vszBytes: number;
  /** 累计 CPU 时间片（内核时钟滴答）。 */
  cpuTicks: number;
  /** 主动上下文切换次数。 */
  voluntaryCtxSwitches: number;
  /** 被动上下文切换次数。 */
  nonVoluntaryCtxSwitches: number;
  /** IO 计数。 */
  io: MonitorProcessIO;
  /** 文件描述符分类计数。 */
  fds: MonitorProcessFDCounts;
  /** 描述符统计是否被截断（达到上限，此时是"至少这么多"）。 */
  fdTruncated: boolean;
}

/**
 * 告警列表查询参数。
 *
 * 声明为类型别名而非接口：请求封装把 params 收敛为 Record<string, string | number>，
 * 类型别名才具备隐式索引签名，接口则会因缺少索引签名而无法赋值。
 */
export type AlertQueryParams = {
  pageNum?: number;
  pageSize?: number;
  agentId?: string;
  /** 告警状态：warning / critical / ok / offline */
  state?: string;
  /** 告警级别：warning / critical */
  level?: string;
  /** 确认状态：true / false，缺省表示全部 */
  acknowledged?: string;
  /** 告警范围：active（活动，列表默认）/ history（历史，已结束）；缺省表示全部 */
  scope?: "active" | "history";
  /** 关键字：模糊匹配主机标识、指标标识与告警目标 */
  keyword?: string;
};

export interface MonitorService {
  id: number;
  agentId: string;
  targetId: string;
  name: string;
  state: string;
  checkStage: string;
  latencyMs: number;
  lastCheckedAt: string;
  lastError: string;
}

export interface MonitorContainer {
  id: number;
  agentId: string;
  containerId: string;
  name: string;
  image: string;
  state: string;
  lastSeenAt: string;
}

export interface MonitorAgentDetail {
  agent: MonitorAgent;
  services: MonitorService[];
  containers: MonitorContainer[];
  processes: MonitorProcess[];
  temperatures: MonitorTemperature[];
}

export interface MonitorProcess {
  pid: number;
  name: string;
  memoryBytes: number;
}

/**
 * 远程主机上的一条进程信息（SSH 实时查询）。
 *
 * 与上面的 MonitorProcess 是两回事：那个是 agent 定期上报的本机快照，
 * 没有属主与 CPU 字段、最多滞后 30 秒；这个是打开面板时实时查询的结果。
 */
export interface MonitorProcessInfo {
  pid: number;
  /** 进程属主；Windows 的 tasklist 不提供该字段，此时为空 */
  user: string;
  /** CPU 占用百分比；Windows 上不可用，固定为 0 */
  cpuPercent: number;
  /** 内存占用百分比；Windows 上不可用，固定为 0 */
  memPercent: number;
  /** 常驻内存字节数 */
  rssBytes: number;
  /** 完整启动命令 */
  command: string;
  /** 进程名 */
  name: string;
}

/**
 * 重启 systemd 服务的结果。
 *
 * 存在的意义：只回一句「重启成功」时，操作者看到界面上还是原来的进程号，
 * 会误以为没生效。回传新进程号后，「到底起没起作用」一眼可判。
 */
export interface MonitorRestartResult {
  /** 被重启的 systemd unit */
  unit: string;
  /** 重启后的主进程号；0 表示查询不到（按「未知」处理，不代表失败） */
  mainPID: number;
  /** 重启前的进程号 */
  previousPID: number;
  /** 主进程号是否已变化；mainPID > 0 且为 false 时通常意味着没真正重启 */
  changed: boolean;
}

/**
 * 远程桌面（RDP / VNC）的一次性连接票据。
 *
 * 只包含票据与 WS 路径：连接地址、账号、密码由服务端在握手期注入 guacd，
 * 浏览器全程拿不到凭据。
 */
export interface RemoteDesktopTicket {
  /** 一次性票据，30 秒内有效且取用即焚 */
  ticket: string;
  /** 协议：rdp / vnc */
  protocol: string;
  /** WebSocket 端点路径 */
  wsPath: string;
  /** 服务端是否开启会话录像（用于提示操作人本次操作正在被记录） */
  recording: boolean;
}

/** 一次远程桌面会话记录 */
export interface RemoteSession {
  id: number;
  agentId: string;
  /** 协议：rdp / vnc */
  protocol: string;
  /** 操作人账号 */
  operator: string;
  /** 登录目标机的用户名 */
  username: string;
  /** 操作人来源地址 */
  clientIp: string;
  /** 状态：active / closed / failed */
  status: string;
  /** 断开原因 */
  closeReason: string;
  /** 录像相对路径；为空表示没有录像 */
  recordingPath: string;
  bytesIn: number;
  bytesOut: number;
  /** 持续时长（秒） */
  durationSec: number;
  startedAt: string;
  /** 结束时间；进行中为 null */
  endedAt?: string;
}

/** 统一会话审计条目（SSH / RDP / VNC 合并视图） */
export interface UnifiedSession {
  /** 统一行标识：协议:原表主键，如 ssh:66 / rdp:8 / vnc:3 */
  key: string;
  /** 协议：ssh / rdp / vnc */
  protocol: string;
  /** 原表主键（命令流 / 录像回放 / 清理时使用） */
  sourceId: number;
  /** 目标资产主键 */
  agentId: string;
  /** 目标资产主机名（关联 agents 表，可能为空） */
  hostname: string;
  /** 操作人账号 */
  operator: string;
  /** 登录目标机的用户名 */
  username: string;
  /** 操作人来源 IP */
  clientIp: string;
  /** 状态：active / closed / failed */
  status: string;
  /** 断开原因 */
  closeReason: string;
  /** 录像相对路径；为空表示没有录像 */
  recordingPath: string;
  bytesIn: number;
  bytesOut: number;
  /** 持续时长（秒） */
  durationSec: number;
  startedAt: string;
  endedAt?: string;
}

export interface MonitorTemperature {
  name: string;
  celsius: number;
}

/** Docker 守护进程级汇总统计。 */
export interface DockerSummary {
  totalContainers: number;
  runningContainers: number;
  pausedContainers: number;
  stoppedContainers: number;
  totalImages: number;
  totalNetworks: number;
  totalVolumes: number;
}

/** 单个容器的最新资源使用。 */
export interface DockerContainerStat {
  name: string;
  image: string;
  state: string;
  cpuUsage: number;
  memUsage: number;
  memLimit: number;
  memPercent: number;
  netRx: number;
  netTx: number;
  blkioRead: number;
  blkioWrite: number;
  restarts: number;
}

/** Docker 状态快照。 */
export interface DockerSnapshot {
  summary: DockerSummary;
  containers: DockerContainerStat[];
  collectedAt: string;
}

/** 服务器远程连接配置（不含明文） */
export interface RemoteEndpoint {
  agentId: string;
  protocol: string;
  host: string;
  port: number;
  username: string;
  authType: string;
  hasSecret: boolean;
  enabled: boolean;
  remark: string;
}

/** 服务器远程连接配置表单（secret/passphrase 仅在提交时传明文） */
export interface RemoteEndpointForm {
  protocol: string;
  host: string;
  port: number;
  username: string;
  authType: string;
  secret?: string;
  passphrase?: string;
  enabled: boolean;
  remark: string;
}

/** SSH/RDP 会话记录 */
export interface SshSession {
  id: number;
  agentId: string;
  operator: string;
  username: string;
  clientIp: string;
  status: string;
  closeReason: string;
  recordingPath: string;
  bytesIn: number;
  bytesOut: number;
  startedAt: string;
  endedAt?: string;
}

/** SSH 会话中的命令记录 */
export interface SshCommand {
  id: number;
  sessionId: number;
  seq: number;
  command: string;
  recordedAt: string;
}

/** SFTP 文件列表项 */
export interface SftpFileInfo {
  name: string;
  path: string;
  size: number;
  mode: string;
  modTime: string;
  isDir: boolean;
}

/** 高危命令规则 */
export interface DangerousCommand {
  id: number;
  name: string;
  pattern: string;
  matchType: "exact" | "prefix" | "regex";
  enabled: boolean;
  description: string;
  createdAt: string;
  updatedAt: string;
}

/** 计划任务 */
export interface Job {
  id: number;
  name: string;
  group: string;
  invokeTarget: string;
  cronExpression: string;
  misfirePolicy: string;
  concurrent: string;
  status: string;
  remark: string;
  delFlag: string;
  createdBy: string;
  createdAt: string;
  updatedBy: string;
  updatedAt: string;
  /** AI 巡检任务：提示词（invokeTarget 为 aiAgentTask 时使用）。 */
  agentPrompt?: string;
  /** AI 巡检任务：代理最大步数（默认 12）。 */
  agentMaxSteps?: number;
  /** AI 巡检任务：单次运行超时（秒，默认 600）。 */
  agentTimeoutSeconds?: number;
  /** 最近一次运行结果：success / failed；空表示从未运行。 */
  lastStatus?: string;
  /** 最近一次运行生成的报告文件名；空表示没有报告。 */
  lastReport?: string;
  /** 最近一次运行时间。 */
  lastRunAt?: string;
  /** 最近一次运行被策略跳过的工具（逗号分隔）。 */
  skippedTools?: string;
  /** 连续失败计数。 */
  failCount?: number;
}

/** 计划任务执行日志 */
export interface JobLog {
  id: number;
  name: string;
  group: string;
  invokeTarget: string;
  jobMessage: string;
  status: string;
  exceptionInfo: string;
  createdAt: string;
}

/** 渠道配置表单字段定义（由后端下发，前端不写死） */
export interface AlertChannelField {
  key: string;
  label: string;
  /** 控件类型：text / password / number / switch / list */
  type: "text" | "password" | "number" | "switch" | "list";
  required: boolean;
  placeholder?: string;
  help?: string;
  default?: unknown;
}

/** 通知渠道类型定义 */
export interface AlertChannelType {
  type: string;
  label: string;
  description: string;
  /** 是否需要配置；面板渠道为 false */
  configurable: boolean;
  fields: AlertChannelField[];
}

/** 通知渠道（配置已脱敏） */
export interface AlertChannel {
  id: number;
  name: string;
  type: string;
  typeLabel: string;
  config: Record<string, unknown>;
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
}

/** 新建/修改渠道的请求体 */
export interface AlertChannelPayload {
  name: string;
  type: string;
  /** 密码/密钥留空或传掩码表示不修改 */
  config: Record<string, unknown>;
  enabled: boolean;
}

/** 通知发送记录 */
export interface AlertNotification {
  id: number;
  alertId: number;
  ruleId: number;
  channelId: number;
  channelType: string;
  /** 触发事件：fired / upgraded / recovered */
  event: string;
  /** 发送状态：sent / failed / skipped */
  status: string;
  errorMessage: string;
  createdAt: string;
}

/** 系统管理 · 进程 */
export interface SystemProcess {
  pid: number;
  name: string;
  /** 进程类型：app 应用进程 / system 系统进程 */
  kind: string;
  user: string;
  memPercent: number;
  rssBytes: number;
  /** running / sleeping / waiting / zombie / stopped / idle / not_responding / unknown */
  status: string;
  command?: string;
}

/** 系统管理 · 网卡 */
export interface SystemNetworkInterface {
  name: string;
  description?: string;
  mac: string;
  ipv4: string[];
  ipv6: string[];
  rxRateBps: number;
  txRateBps: number;
  up: boolean;
}

/** 系统管理 · 路由表 */
export interface SystemRoute {
  destination: string;
  gateway: string;
  mask: string;
  metric: number;
  iface: string;
}

/** 系统管理 · 网络 */
export interface SystemNetwork {
  interfaces: SystemNetworkInterface[];
  routes: SystemRoute[];
}

/** 系统管理 · 监听端口 */
export interface SystemPort {
  port: number;
  protocol: string;
  process: string;
  pid: number;
  address: string;
}

/** 系统管理 · 磁盘 */
export interface SystemDisk {
  device: string;
  mountPoint: string;
  fsType: string;
  totalBytes: number;
  usedBytes: number;
  usagePercent: number;
}

/** 系统管理 · 用户 */
export interface SystemUser {
  username: string;
  uid: string;
  gid?: string;
  home: string;
  shell: string;
  description: string;
  disabled: boolean;
  system: boolean;
}

/** 系统管理 · 用户组 */
export interface SystemGroup {
  name: string;
  gid: string;
  members: string[];
}
