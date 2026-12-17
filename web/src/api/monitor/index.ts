import request from "@/utils/request";
import type {
  AgentAlertRules,
  AlertDetail,
  AlertMetricSpec,
  AlertQueryParams,
  AlertChannel,
  AlertChannelPayload,
  AlertChannelType,
  AlertNotification,
  AlertRule,
  AlertRulePayload,
  DangerousCommand,
  DockerSnapshot,
  Job,
  JobLog,
  MetricPoint,
  MetricQueryParams,
  MonitorAgent,
  MonitorAgentDetail,
  MonitorAlert,
  MonitorHostClock,
  MonitorListeningPort,
  MonitorOverview,
  MonitorProcessDetail,
  MonitorProcessInfo,
  MonitorRestartResult,
  MonitorServiceDetail,
  MonitorServiceLogLine,
  MonitorServiceUnit,
  MonitorSnapshot,
  PageResult,
  RemoteDesktopTicket,
  RemoteSession,
  RemoteEndpoint,
  RemoteEndpointForm,
  SftpFileInfo,
  SshCommand,
  SshSession,
  SystemDisk,
  SystemGroup,
  SystemNetwork,
  SystemPort,
  SystemProcess,
  SystemUser,
  UnifiedSession,
} from "./types";

const BASE_URL = "/api/v1/monitor";

const MonitorAPI = {
  getOverview() {
    return request<unknown, MonitorOverview>({ url: `${BASE_URL}/overview`, method: "get" });
  },
  getAgents(params?: Record<string, string | number>) {
    return request<unknown, PageResult<MonitorAgent>>({
      url: `${BASE_URL}/agents`,
      method: "get",
      params,
    });
  },
  getAgent(id: string) {
    return request<unknown, MonitorAgentDetail>({
      url: `${BASE_URL}/agents/${encodeURIComponent(id)}`,
      method: "get",
    });
  },
  /**
   * 查询时序指标（InfluxDB）。
   *
   * 服务端支持字段过滤、聚合与降采样（详见 MetricQueryParams），
   * 图表页据此按「区间 + 窗口」拉取已经聚合好的点，避免前端处理上万条原始数据。
   */
  getMetrics(id: string, params?: MetricQueryParams) {
    return request<unknown, MetricPoint[]>({
      url: `${BASE_URL}/agents/${encodeURIComponent(id)}/metrics`,
      method: "get",
      params,
    });
  },
  /**
   * 服务器详情「主机概况」的当前值快照。
   *
   * 一次请求返回 CPU / 内存 / 交换分区 / 负载 / 进程 / 连接数 / 磁盘 / 磁盘 IO / 网卡速率，
   * 避免前端为十几张卡片轮流发起 InfluxDB 查询。
   */
  getAgentSnapshot(id: string) {
    return request<unknown, MonitorSnapshot>({
      url: `${BASE_URL}/agents/${encodeURIComponent(id)}/snapshot`,
      method: "get",
    });
  },
  /**
   * 查询指定服务器的 Docker 状态快照。
   *
   * 返回 Docker 守护进程级汇总（容器数、镜像数、网络数、卷数）以及各容器的最新
   * CPU、内存、网络、块设备 IO 与状态。
   */
  getDockerStatus(id: string) {
    return request<unknown, DockerSnapshot>({
      url: `${BASE_URL}/agents/${encodeURIComponent(id)}/docker`,
      method: "get",
    });
  },
  /**
   * 清理指定服务器的采集数据
   *
   * 删除时序库（InfluxDB）中该主机的全部历史指标，以及 PostgreSQL 中该主机的采集回执
   * （metric_receipts，(agent_id, sequence) 幂等表）。不可逆；服务器记录与告警记录不受影响。
   *
   * @param id 主机标识（agent_id）
   */
  cleanAgentMetrics(id: string) {
    return request<
      unknown,
      { agentId: string; influxCleared: boolean; receiptsDeleted: number }
    >({
      url: `${BASE_URL}/agents/${encodeURIComponent(id)}/metrics`,
      method: "delete",
    });
  },

  /**
   * 删除服务器及其全部关联数据。
   *
   * 后端会清理：时序库指标、告警记录与单机规则、事件中心、变更记录、主机安全、
   * AI 助手会话、远程运维记录、采集回执与服务器记录本身；不可恢复。
   */
  purgeAgent(id: string) {
    return request<
      unknown,
      { agentId: string; influxCleared: boolean; total: number; deleted: Record<string, number> }
    >({
      url: `${BASE_URL}/agents/${encodeURIComponent(id)}`,
      method: "delete",
    });
  },

  getAlerts(params?: AlertQueryParams) {
    return request<unknown, PageResult<MonitorAlert>>({
      url: `${BASE_URL}/alerts`,
      method: "get",
      params,
    });
  },
  /** 告警详情：含归因快照与状态流转时间线 */
  getAlertDetail(id: number) {
    return request<unknown, AlertDetail>({
      url: `${BASE_URL}/alerts/${id}`,
      method: "get",
    });
  },
  /** 人工确认告警 */
  ackAlert(id: number) {
    return request({ url: `${BASE_URL}/alerts/${id}/ack`, method: "post" });
  },
  /**
   * 批量清理告警记录
   *
   * @param ids 逗号分隔的告警 ID（与系统模块的批量删除契约一致）
   */
  cleanAlerts(ids: string) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/alerts/${ids}`,
      method: "delete",
    });
  },

  /** 资源告警的指标口径定义（前端据此渲染规则表单） */
  getAlertMetrics() {
    return request<unknown, AlertMetricSpec[]>({
      url: `${BASE_URL}/alert-rules/metrics`,
      method: "get",
    });
  },
  /** 按作用域查询资源告警规则 */
  getAlertRules(params?: { scope?: string; target?: string }) {
    return request<unknown, AlertRule[]>({
      url: `${BASE_URL}/alert-rules`,
      method: "get",
      params,
    });
  },
  /** 覆盖式保存某个层级的规则 */
  saveAlertRules(data: { scope: string; target: string; rules: AlertRulePayload[] }) {
    return request({ url: `${BASE_URL}/alert-rules`, method: "put", data });
  },
  /** 删除单条规则 */
  deleteAlertRule(id: number) {
    return request({ url: `${BASE_URL}/alert-rules/${id}`, method: "delete" });
  },
  /** 单机的规则视图：每个指标的生效值、来源层级与覆盖值 */
  getAgentAlertRules(agentId: string) {
    return request<unknown, AgentAlertRules>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/alert-rules`,
      method: "get",
    });
  },
  /** 保存单机覆盖规则；传空数组表示恢复继承角色/全局 */
  saveAgentAlertRules(agentId: string, rules: AlertRulePayload[]) {
    return request({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/alert-rules`,
      method: "put",
      data: { rules },
    });
  },

  // --- 告警通知渠道 ---

  /** 渠道类型定义（含表单字段元数据，前端不写死字段） */
  getAlertChannelTypes() {
    return request<unknown, AlertChannelType[]>({
      url: `${BASE_URL}/alert-channels/types`,
      method: "get",
    });
  },
  /** 渠道列表（密码/密钥已脱敏） */
  getAlertChannels() {
    return request<unknown, AlertChannel[]>({
      url: `${BASE_URL}/alert-channels`,
      method: "get",
    });
  },
  /** 新建渠道 */
  createAlertChannel(data: AlertChannelPayload) {
    return request<unknown, AlertChannel>({
      url: `${BASE_URL}/alert-channels`,
      method: "post",
      data,
    });
  },
  /** 修改渠道；config 中密码/密钥留空或传掩码表示不修改 */
  updateAlertChannel(id: number, data: AlertChannelPayload) {
    return request<unknown, AlertChannel>({
      url: `${BASE_URL}/alert-channels/${id}`,
      method: "put",
      data,
    });
  },
  /** 删除渠道（内置面板渠道不可删除） */
  deleteAlertChannel(id: number) {
    return request({ url: `${BASE_URL}/alert-channels/${id}`, method: "delete" });
  },
  /** 向渠道发送一条测试消息 */
  testAlertChannel(id: number) {
    return request({ url: `${BASE_URL}/alert-channels/${id}/test`, method: "post" });
  },
  /** 最近的发送记录（排障用） */
  getAlertNotifications(params?: { limit?: number }) {
    return request<unknown, AlertNotification[]>({
      url: `${BASE_URL}/alert-notifications`,
      method: "get",
      params,
    });
  },
  /** 查询规则绑定的渠道 */
  getAlertRuleChannels(ruleId: number) {
    return request<unknown, { ruleId: number; channelIds: number[] }>({
      url: `${BASE_URL}/alert-rules/${ruleId}/channels`,
      method: "get",
    });
  },
  /** 覆盖式设置规则绑定的渠道；空数组表示只剩面板通知 */
  bindAlertRuleChannels(ruleId: number, channelIds: number[]) {
    return request({
      url: `${BASE_URL}/alert-rules/${ruleId}/channels`,
      method: "put",
      data: { channelIds },
    });
  },
  getServerTime() {
    return request<unknown, { status: string; time: string }>({
      url: "/healthz",
      method: "get",
      headers: { Authorization: "no-auth" },
    });
  },

  /**
   * 查询服务器在指定协议下的连接配置（不含明文）。
   *
   * 必须带协议：同一台服务器可以并存 SSH / RDP / VNC 多条配置。
   * 不带协议时服务端按 ssh → rdp → vnc 返回第一条，仅为兼容旧调用。
   */
  getEndpoint(agentId: string, protocol: string) {
    return request<unknown, { configured: boolean; endpoint?: RemoteEndpoint }>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/endpoint`,
      method: "get",
      params: { protocol },
    });
  },

  /** 保存服务器连接配置（secret/passphrase 留空表示不修改） */
  saveEndpoint(agentId: string, data: RemoteEndpointForm) {
    return request({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/endpoint`,
      method: "put",
      data,
    });
  },

  /** 删除服务器在指定协议下的连接配置（只删该协议，同机其它协议不受影响） */
  deleteEndpoint(agentId: string, protocol: string) {
    return request({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/endpoint`,
      method: "delete",
      params: { protocol },
    });
  },

  /** 换取 SSH 一次性连接票据 */
  getSshTicket(agentId: string) {
    return request<unknown, { ticket: string }>({
      url: `${BASE_URL}/ssh/ticket`,
      method: "post",
      data: { agentId },
    });
  },

  /**
   * 换取远程桌面（RDP / VNC）的一次性 WS 票据。
   *
   * protocol 建议传：同一台机器可能 RDP 与 VNC 都配了，不带协议时服务端按 rdp → vnc
   * 探测，于是「点 VNC 却进了 RDP」——从入口传协议才能保证与操作者意图一致。
   * 只有查看器直连（刷新后票据已焚、需要重新取票）这类拿不到协议的场景才留空。
   *
   * 出参不含任何连接凭据：地址、账号、密码都由服务端在握手期注入。
   */
  getRemoteDesktopTicket(agentId: string, protocol?: "rdp" | "vnc") {
    return request<unknown, RemoteDesktopTicket>({
      url: `${BASE_URL}/rdp/token`,
      method: "post",
      data: { agentId, protocol },
    });
  },

  /** 远程桌面会话审计列表（按开始时间倒序） */
  getRemoteSessions(params?: Record<string, string | number>) {
    return request<unknown, PageResult<RemoteSession>>({
      url: `${BASE_URL}/rdp/sessions`,
      method: "get",
      params,
    });
  },

  /** 远程桌面会话录像的相对下载地址（用于回放时取流） */
  remoteSessionRecordingUrl(id: number): string {
    const base = import.meta.env.VITE_APP_BASE_API || "";
    return `${base}${BASE_URL}/rdp/sessions/${encodeURIComponent(id)}/recording`;
  },

  /**
   * 批量清理远程桌面会话记录（连同录像文件）
   *
   * @param ids 逗号分隔的会话 ID
   */
  cleanRemoteSessions(ids: string) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/rdp/sessions/${ids}`,
      method: "delete",
    });
  },

  /** 统一会话审计列表（SSH / RDP / VNC 合并，默认返回全部协议，按开始时间倒序） */
  getUnifiedSessions(params?: Record<string, string | number>) {
    return request<unknown, PageResult<UnifiedSession>>({
      url: `${BASE_URL}/sessions`,
      method: "get",
      params,
    });
  },

  /** 统一会话录像地址（SSH 为 asciinema，RDP / VNC 为 guacamole 指令流） */
  unifiedSessionRecordingUrl(protocol: string, sourceId: number): string {
    const base = import.meta.env.VITE_APP_BASE_API || "";
    return `${base}${BASE_URL}/sessions/${encodeURIComponent(protocol)}/${encodeURIComponent(sourceId)}/recording`;
  },

  /**
   * 批量清理统一会话记录（连同命令流与录像文件）
   *
   * @param items 逗号分隔的「协议:原表主键」，如 ssh:66,rdp:8
   */
  cleanUnifiedSessions(items: string) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/sessions/${items}`,
      method: "delete",
    });
  },

  /** 会话审计列表 */
  getSessions(params?: Record<string, string | number>) {
    return request<unknown, PageResult<SshSession>>({
      url: `${BASE_URL}/audit/sessions`,
      method: "get",
      params,
    });
  },

  /** 会话命令流 */
  getSessionCommands(id: number) {
    return request<unknown, SshCommand[]>({
      url: `${BASE_URL}/audit/sessions/${id}/commands`,
      method: "get",
    });
  },

  /**
   * 批量清理 SSH 会话审计记录（连同命令流与录像文件）
   *
   * @param ids 逗号分隔的会话 ID
   */
  cleanSessions(ids: string) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/audit/sessions/${ids}`,
      method: "delete",
    });
  },

  /** SFTP 列出远程目录 */
  sftpList(agentId: string, path: string) {
    return request<unknown, SftpFileInfo[]>({
      url: `${BASE_URL}/sftp/ls`,
      method: "get",
      params: { agentId, path },
    });
  },

  /** SFTP 上传文件（支持进度回调） */
  sftpUpload(
    agentId: string,
    path: string,
    file: File,
    onProgress?: (loaded: number, total: number) => void
  ) {
    const form = new FormData();
    form.append("agentId", agentId);
    form.append("path", path);
    form.append("file", file);
    return request({
      url: `${BASE_URL}/sftp/upload`,
      method: "post",
      data: form,
      headers: { "Content-Type": "multipart/form-data" },
      onUploadProgress: onProgress ? (e) => onProgress(e.loaded, e.total || file.size) : undefined,
    });
  },

  /** SFTP 下载文件 URL（前端直接通过 a 标签或 window.open 下载） */
  sftpDownloadUrl(agentId: string, path: string) {
    const base = import.meta.env.VITE_APP_BASE_API || "";
    const params = new URLSearchParams({ agentId, path });
    return `${base}${BASE_URL}/sftp/download?${params.toString()}`;
  },

  /** SFTP 重命名文件或目录 */
  sftpRename(agentId: string, oldPath: string, newPath: string) {
    return request({
      url: `${BASE_URL}/sftp/rename`,
      method: "post",
      data: { agentId, oldPath, newPath },
    });
  },

  /** SFTP 删除文件或目录 */
  sftpDelete(agentId: string, path: string) {
    return request({
      url: `${BASE_URL}/sftp/delete`,
      method: "post",
      data: { agentId, path },
    });
  },

  /** SFTP 读取远程文件文本内容 */
  sftpRead(agentId: string, path: string) {
    return request<unknown, { content: string }>({
      url: `${BASE_URL}/sftp/read`,
      method: "get",
      params: { agentId, path },
    });
  },

  /** SFTP 将文本内容写回远程文件 */
  sftpWrite(agentId: string, path: string, content: string) {
    return request({
      url: `${BASE_URL}/sftp/write`,
      method: "post",
      data: { agentId, path, content },
    });
  },

  /**
   * 查询主机进程列表（后端通过 SSH 查询，每次独立建连）。
   *
   * 结果在服务端有短 TTL 缓存（约 8 秒）：抽屉快速重开不必再付一次 SSH 握手。
   * force = true 时带 refresh=1 跳过缓存强制重新采集，供界面的「刷新」按钮使用。
   */
  agentProcesses(agentId: string, options: { force?: boolean } = {}) {
    return request<unknown, MonitorProcessInfo[]>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/processes`,
      method: "get",
      params: options.force ? { refresh: 1 } : {},
    });
  },

  /**
   * 查询主机时区与时钟（后端通过 SSH 实时查询，仅 Linux）。
   *
   * 供 SSH 控制台左侧栏显示时区 / 时钟 / 时钟偏移。与进程列表同理：每次请求都会
   * 独立建立 SSH 连接，因此**不要高频轮询**——打开时取一次、之后低频刷新即可。
   * Windows 主机返回 supported=false，由界面显示「暂不支持」。
   */
  getAgentClock(agentId: string) {
    return request<unknown, MonitorHostClock>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/clock`,
      method: "get",
    });
  },

  /**
   * 查询主机监听端口（后端通过 SSH 实时查询，仅 Linux）。
   *
   * 与进程列表同理：每次请求都会独立建立 SSH 连接，因此界面按需刷新即可，不要轮询。
   */
  getAgentPorts(agentId: string) {
    return request<unknown, MonitorListeningPort[]>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/ports`,
      method: "get",
    });
  },

  /**
   * 查询主机 systemd 服务清单（后端通过 SSH 查询，仅 Linux）。
   *
   * 返回项带 protected / blockReason：能否操作由服务端判定，界面据此禁用入口。
   *
   * 结果在服务端有短 TTL 缓存（约 15 秒）：这条查询要跑两条 systemctl，是 SSH 控制台里
   * 最慢的一次采集。force = true 时带 refresh=1 跳过缓存强制重新采集。
   */
  getAgentServices(agentId: string, options: { force?: boolean } = {}) {
    return request<unknown, MonitorServiceUnit[]>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/services`,
      method: "get",
      params: options.force ? { refresh: 1 } : {},
    });
  },

  /**
   * 对主机上的 systemd 服务执行启停 / 重启 / 设置自启（高危）。
   *
   * 需要独立权限 monitor:ssh:service:manage。核心系统与安全相关的单元会被**服务端**拒绝，
   * 绕过界面直接调接口同样会被拦（拦截不在前端）。
   */
  operateAgentService(agentId: string, unit: string, action: string) {
    return request({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/services/operate`,
      method: "post",
      data: { unit, action },
    });
  },

  /**
   * 查询单个服务的详情（后端通过 SSH 实时查询，仅 Linux）。
   *
   * 点击服务列表某一行时调用。单元名走查询参数而非路径：它带点（acpid.service），
   * 放路径里容易被编码或按扩展名处理。
   */
  getAgentServiceDetail(agentId: string, unit: string) {
    return request<unknown, MonitorServiceDetail>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/services/detail`,
      method: "get",
      params: { unit },
    });
  },

  /**
   * 查询单个服务的日志（后端通过 SSH 实时查询，仅 Linux）。
   *
   * lines 会被服务端夹到上限，界面不必自己校验；日志正文随响应整体返回，
   * 因此只在「打开日志页」与手动刷新时调用，不要轮询。
   */
  getAgentServiceLogs(agentId: string, unit: string, lines = 200) {
    return request<unknown, MonitorServiceLogLine[]>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/services/logs`,
      method: "get",
      params: { unit, lines },
    });
  },

  /**
   * 查询单个进程的详情（后端通过 SSH 读取 /proc/<pid>，仅 Linux）。
   *
   * 点击进程列表某一行时调用。
   */
  getAgentProcessDetail(agentId: string, pid: number) {
    return request<unknown, MonitorProcessDetail>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/processes/detail`,
      method: "get",
      params: { pid },
    });
  },

  /** 结束主机上的进程（高危操作，需要 monitor:ssh:process:kill 权限） */
  killAgentProcess(agentId: string, pid: number) {
    return request({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/processes/kill`,
      method: "post",
      data: { pid },
    });
  },

  /** 重启主机上由 systemd 托管的进程（高危操作，需要 monitor:ssh:process:restart 权限） */
  restartAgentProcess(agentId: string, pid: number) {
    return request<unknown, MonitorRestartResult>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/processes/restart`,
      method: "post",
      data: { pid },
    });
  },

  // ===== 系统管理（服务器列表 → 系统管理）：实时命令采集，SSH 优先 / 无 SSH 走 Agent 控制通道 =====

  /** 系统管理 · 实时进程列表（按内存占用降序） */
  getAgentSysProcesses(agentId: string) {
    return request<unknown, { list: SystemProcess[]; total: number }>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/sys/processes`,
      method: "get",
    });
  },

  /** 系统管理 · 网卡与路由表（含 1 秒采样的收发速率） */
  getAgentSysNetwork(agentId: string) {
    return request<unknown, SystemNetwork>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/sys/network`,
      method: "get",
    });
  },

  /** 系统管理 · 监听端口（TCP / UDP） */
  getAgentSysPorts(agentId: string) {
    return request<unknown, { list: SystemPort[]; total: number }>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/sys/ports`,
      method: "get",
    });
  },

  /** 系统管理 · 磁盘挂载与容量 */
  getAgentSysDisks(agentId: string) {
    return request<unknown, { list: SystemDisk[]; total: number }>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/sys/disks`,
      method: "get",
    });
  },

  /** 系统管理 · 系统用户 */
  getAgentSysUsers(agentId: string) {
    return request<unknown, { list: SystemUser[]; total: number }>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/sys/users`,
      method: "get",
    });
  },

  /** 系统管理 · 用户组 */
  getAgentSysGroups(agentId: string) {
    return request<unknown, { list: SystemGroup[]; total: number }>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/sys/groups`,
      method: "get",
    });
  },

  /** 高危命令规则列表 */
  getDangerousCommands(params?: Record<string, string | number>) {
    return request<unknown, PageResult<DangerousCommand>>({
      url: `${BASE_URL}/dangerous-commands`,
      method: "get",
      params,
    });
  },

  /** 高危命令规则详情 */
  getDangerousCommand(id: number) {
    return request<unknown, DangerousCommand>({
      url: `${BASE_URL}/dangerous-commands/${id}`,
      method: "get",
    });
  },

  /** 新增高危命令规则 */
  createDangerousCommand(data: Omit<DangerousCommand, "id" | "createdAt" | "updatedAt">) {
    return request<unknown, DangerousCommand>({
      url: `${BASE_URL}/dangerous-commands`,
      method: "post",
      data,
    });
  },

  /** 修改高危命令规则 */
  updateDangerousCommand(
    id: number,
    data: Omit<DangerousCommand, "id" | "createdAt" | "updatedAt">
  ) {
    return request({
      url: `${BASE_URL}/dangerous-commands/${id}`,
      method: "put",
      data,
    });
  },

  /** 删除高危命令规则 */
  deleteDangerousCommand(id: number) {
    return request({
      url: `${BASE_URL}/dangerous-commands/${id}`,
      method: "delete",
    });
  },

  /** 启用/禁用高危命令规则 */
  toggleDangerousCommand(id: number, enabled: boolean) {
    return request({
      url: `${BASE_URL}/dangerous-commands/${id}/toggle`,
      method: "patch",
      data: { enabled },
    });
  },

  /** 计划任务列表 */
  getJobs(params?: Record<string, string | number>) {
    return request<unknown, PageResult<Job>>({
      url: `${BASE_URL}/jobs`,
      method: "get",
      params,
    });
  },

  /** 计划任务详情 */
  getJob(id: number) {
    return request<unknown, Job>({
      url: `${BASE_URL}/jobs/${id}`,
      method: "get",
    });
  },

  /** 新增计划任务 */
  createJob(data: Omit<Job, "id" | "createdAt" | "updatedAt" | "delFlag">) {
    return request<unknown, Job>({
      url: `${BASE_URL}/jobs`,
      method: "post",
      data,
    });
  },

  /** 修改计划任务 */
  updateJob(id: number, data: Omit<Job, "id" | "createdAt" | "updatedAt" | "delFlag">) {
    return request({
      url: `${BASE_URL}/jobs/${id}`,
      method: "put",
      data,
    });
  },

  /** 删除计划任务 */
  deleteJob(id: number) {
    return request({
      url: `${BASE_URL}/jobs/${id}`,
      method: "delete",
    });
  },

  /** 启用/禁用计划任务 */
  toggleJob(id: number, enabled: boolean) {
    return request({
      url: `${BASE_URL}/jobs/${id}/toggle`,
      method: "patch",
      data: { enabled },
    });
  },

  /** 立即执行计划任务 */
  runJob(id: number) {
    return request<unknown, { message: string }>({
      url: `${BASE_URL}/jobs/${id}/run`,
      method: "post",
    });
  },

  /** 计划任务执行日志列表 */
  getJobLogs(params?: Record<string, string | number>) {
    return request<unknown, PageResult<JobLog>>({
      url: `${BASE_URL}/job-logs`,
      method: "get",
      params,
    });
  },

  /** 清空计划任务执行日志 */
  cleanJobLogs() {
    return request({
      url: `${BASE_URL}/job-logs/clean`,
      method: "delete",
    });
  },

  /**
   * 批量清理选中的任务执行日志
   *
   * @param ids 逗号分隔的日志 ID
   */
  cleanJobLogsByIds(ids: string) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/job-logs/${ids}`,
      method: "delete",
    });
  },
};

export default MonitorAPI;
export * from "./types";
