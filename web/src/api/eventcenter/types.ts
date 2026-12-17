/**
 * 事件中心类型定义（与后端 internal/eventcenter 的 JSON 契约对齐）。
 */

/** 信号等级：info / low / medium / high / critical。 */
export type EventSeverity = "info" | "low" | "medium" | "high" | "critical";

/** 信号来源类型：metric / log / auth / file / proc / net / change。 */
export type SignalKind = "metric" | "log" | "auth" | "file" | "proc" | "net" | "change";

/** 感知能力条目（对齐后端 eventcenter.Capability，Agent 心跳上报或按平台推断）。 */
export interface PerceptionCapability {
  key: SignalKind;
  enabled: boolean;
  /** 不可用时的原因说明（平台不支持 / 管理员关闭 / 环境不满足）。 */
  reason?: string;
}

/** 一台主机的感知能力快照。 */
export interface AgentCapabilities {
  agentId: string;
  hostname: string;
  os: string;
  onlineState: string;
  /** 能力来源：heartbeat（Agent 上报，权威）/ platform（旧版 Agent 按平台推断）。 */
  source: "heartbeat" | "platform";
  capabilities: PerceptionCapability[];
}

/** 事件状态机（与后端 Incident 生命周期一致）。 */
export type IncidentStatus =
  | "open"
  | "triggered"
  | "running"
  | "resolved"
  | "ignored"
  | "taken_over"
  | "failed"
  | "resolved_unverified"
  | "awaiting_approval"
  | "skipped";

/** 策略运行模式：shadow 影子 / assist 协助 / auto 自主。 */
export type TriggerMode = "shadow" | "assist" | "auto";

/** 信号：采集源产出的一条归一化观察。 */
export interface EventSignal {
  id: string;
  agentId: string;
  agentName: string;
  kind: SignalKind;
  source: string;
  subject: string;
  severity: EventSeverity;
  fingerprint: string;
  family: string;
  dedupKey: string;
  message: string;
  deviation: number;
  evidence: string;
  tags: string;
  incidentId: string;
  observedAt: string;
  createdAt: string;
}

/** 事件：同源信号聚合出的待处置条目。 */
export interface EventIncident {
  id: string;
  agentId: string;
  agentName: string;
  title: string;
  family: string;
  subject: string;
  groupKey: string;
  /** 聚合成员（JSON 数组文本）。 */
  members: string;
  memberTotal: number;
  severity: EventSeverity;
  status: IncidentStatus;
  count: number;
  firstSeen: string;
  lastSeen: string;
  policyId: number;
  policyName: string;
  mode: TriggerMode | "";
  sessionId: string;
  summary: string;
  verifyState: string;
  campaignId: string;
  shadowVerdict: string;
  approvalId: string;
  ignoredBy: string;
  ignoreNote: string;
  createdAt: string;
  updatedAt: string;
  closedAt?: string;
}

/** 触发策略：决定某类事件以哪种模式处置、给多少预算。 */
export interface TriggerPolicy {
  id: number;
  name: string;
  enabled: boolean;
  family: string;
  minSeverity: EventSeverity;
  mode: TriggerMode;
  cooldownSec: number;
  maxWrites: number;
  maxSteps: number;
  maxSeconds: number;
  allowTools: string;
  denyTools: string;
  autoTools: string;
  verify: string;
  noAutoRollback: boolean;
  notify: string;
  prompt: string;
  description: string;
  consecutiveFailures: number;
  disabledReason: string;
  lastRunAt?: string;
  createdAt: string;
  updatedAt: string;
}

/** 运行记录：一次处置（自动或人工）的执行痕迹。 */
export interface EventRun {
  id: number;
  incidentId: string;
  policyName: string;
  mode: TriggerMode | "";
  status: "running" | "success" | "failed" | "skipped" | "suspended";
  sessionId: string;
  steps: number;
  tools: number;
  writes: number;
  attempt: number;
  skipped: string;
  summary: string;
  error: string;
  operator: string;
  startedAt: string;
  finishedAt?: string;
}

/** 动作审计：每次工具调用/处置动作的裁决与结果。 */
export interface EventAction {
  id: number;
  incidentId: string;
  agentId: string;
  sessionId: string;
  stepNo: number;
  tool: string;
  args: string;
  risk: string;
  /** allow / confirm / deny / shadow。 */
  verdict: string;
  rule: string;
  result: string;
  reversible: boolean;
  operator: string;
  durationMs: number;
  /** ai（审批留痕镜像）/ eventcenter（事件处置）/ manual。 */
  source: string;
  createdAt: string;
}

/** 隔离记录：被移出原位的文件（可还原）。 */
export interface QuarantineItem {
  id: number;
  incidentId: string;
  agentId: string;
  originalPath: string;
  storedPath: string;
  sha256: string;
  size: number;
  mode: number;
  reason: string;
  restoredAt?: string;
  createdAt: string;
}

/** 临时封禁的 IP（带 TTL 到期自动解封）。 */
export interface BlockedIP {
  id: number;
  agentId: string;
  ip: string;
  reason: string;
  incidentId: string;
  source: "agent" | "manual";
  expiresAt: string;
  releasedAt?: string;
  createdAt: string;
}

/** 攻击链：疑似同一次入侵的事件串。 */
export interface EventCampaign {
  id: string;
  agentId: string;
  title: string;
  severity: EventSeverity;
  status: "open" | "closed";
  score: number;
  stageCount: number;
  incidentCount: number;
  stages: string;
  subjects: string;
  narrative: string;
  firstSeen: string;
  lastSeen: string;
  createdAt: string;
  updatedAt: string;
}

/** 看板 KPI。 */
export interface EventCenterStats {
  signals24h: number;
  incidents24h: number;
  actions24h: number;
  incidentsOpen: number;
  incidentsUnresolved: number;
  incidentsTotal: number;
  byStatus: Record<string, number>;
  paused: boolean;
  learning: boolean;
  enabled: boolean;
}

/** 分面计数。 */
export interface EventFacetCount {
  key: string;
  total: number;
  open: number;
}

/** 筛选分面与词汇表。 */
export interface EventFacets {
  families: EventFacetCount[];
  severities: EventFacetCount[];
  knownFamilies: string[];
  responseTools: string[];
  modes: TriggerMode[];
}

/** 主机下拉选项。 */
export interface EventAgentOption {
  id: string;
  hostname: string;
  currentIp: string;
  onlineState: string;
}

/** 事件详情（弹窗全部数据）。 */
export interface IncidentDetail {
  incident: EventIncident;
  signals: EventSignal[];
  actions: EventAction[];
  runs: EventRun[];
  campaign?: EventCampaign;
  quarantine: QuarantineItem[];
  blocks: BlockedIP[];
}

/** 全局降噪与额度设置。 */
export interface NoiseSettings {
  maintenanceStart: string;
  maintenanceEnd: string;
  dailyRuns: number;
}

/** 数据保留策略（天数，0 = 永久保留）。 */
export interface RetentionPolicy {
  signalDays: number;
  incidentDays: number;
  actionDays: number;
  runDays: number;
  quarantineDays: number;
  blockDays: number;
}

/** 保留清理统计（按数据表）。 */
export interface RetentionStat {
  table: string;
  rows: number;
  oldest?: string;
  days: number;
}

/** 事件中心设置聚合。 */
export interface EventCenterSettings {
  noise: NoiseSettings;
  retention: RetentionPolicy;
  stats: RetentionStat[];
  paused: boolean;
  learning: boolean;
  enabled: boolean;
}

/** 保留清理结果。 */
export interface PurgeResult {
  signals: number;
  incidents: number;
  actions: number;
  runs: number;
  quarantine: number;
  blocks: number;
  total: number;
  dryRun: boolean;
}

/** 清空历史结果。 */
export interface ResetResult {
  signals: number;
  incidents: number;
  actions: number;
  runs: number;
  quarantine: number;
  blocks: number;
  total: number;
  dryRun: boolean;
}

/** 列表查询参数。 */
export interface EventCenterQuery {
  pageNum: number;
  pageSize: number;
  agentId?: string;
  status?: string;
  family?: string;
  severity?: string;
  kind?: string;
  tool?: string;
  verdict?: string;
  keyword?: string;
}
