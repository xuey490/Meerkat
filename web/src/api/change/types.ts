/** 变更类型（与后端 change.KindXxx 一致） */
export type ChangeKind = 'config' | 'package' | 'service' | 'account' | 'firewall' | 'cron';

/** 复核判定 */
export type ChangeVerdict = 'normal' | 'unclear' | 'suspicious';

/** 一条变更事实 */
export interface ChangeEvent {
  id: string;
  agentId: string;
  kind: ChangeKind;
  source: string;
  objectType: string;
  objectKey: string;
  objectLabel?: string;
  actorKind?: string;
  actorUser?: string;
  actorIp?: string;
  actorHow?: string;
  confidence?: string;
  message?: string;
  count: number;
  labels?: string;
  fields?: string;
  added: number;
  removed: number;
  hashFrom?: string;
  hashTo?: string;
  truncated: boolean;
  observedAt: string;
  detectedAt?: string;
  prevHash?: string;
  chainHash?: string;
  /** 类型中文名（后端填充） */
  kindLabel?: string;
  /** 判定中文名（后端填充） */
  verdictLabel?: string;
  /** 复核结果 */
  review?: ChangeReview;
  /** 复核理由（已解码） */
  reasons?: string[];
  /** 攻击链阶段（仅可疑变更可能非空） */
  chainStage?: string;
  /** 事件中心关联事件 ID（为空表示信号尚未进入事件中心） */
  incidentId?: string;
  /** 已并入的攻击链 ID（为空表示未并入） */
  campaignId?: string;
  /** 事件中心事件状态摘要（列表项填充） */
  incidentState?: IncidentState;
  /** 攻击链摘要（已并入时填充） */
  campaign?: CampaignInfo;
}

/** 事件中心事件状态摘要 */
export interface IncidentState {
  status: string;
  summary?: string;
  campaignId?: string;
  mode?: string;
  policyName?: string;
}

/** 攻击链摘要 */
export interface CampaignInfo {
  id: string;
  title: string;
  severity: string;
  stageCount: number;
  incidentCount: number;
  stages?: string[];
}

/** 规则复核结果 */
export interface ChangeReview {
  agentId: string;
  changeId: string;
  verdict: ChangeVerdict;
  score: number;
  reasons: string;
  reviewedAt: string;
}

/** 差异正文 */
export interface ChangeDiff {
  agentId: string;
  changeId: string;
  body: string;
  truncated: boolean;
  createdAt?: string;
}

/** 关联变更 */
export interface ScoredChange {
  event: ChangeEvent;
  score: number;
  reasons: string[];
}

/** 变更详情 */
export interface ChangeDetail {
  event: ChangeEvent;
  diff: ChangeDiff;
  review?: ChangeReview;
  reasons?: string[];
  chainStage?: string;
  snapshotAvailable: boolean;
  restorable: boolean;
  related?: ScoredChange[];
  kindLabel?: string;
  /** 事件中心关联事件 ID */
  incidentId?: string;
  /** 已并入的攻击链 ID */
  campaignId?: string;
  /** 事件中心事件状态摘要 */
  incidentState?: IncidentState;
  /** 攻击链摘要 */
  campaign?: CampaignInfo;
}

/** 分页结果 */
export interface ChangePage {
  list: ChangeEvent[];
  total: number;
}

/** 存储用量 */
export interface ChangeUsage {
  events: number;
  diffs: number;
  diffBytes: number;
  snapshots: number;
  snapshotBytes: number;
  oldestAt?: string;
}

/** 变更统计 */
export interface ChangeStats {
  total: number;
  byKind: Record<string, number>;
  byVerdict: Record<string, number>;
  suspicious24h: number;
  lastObservedAt?: string;
  usage: ChangeUsage;
}

/** 采集源健康度 */
export interface CollectHealth {
  source: string;
  kind: ChangeKind;
  label: string;
  alive: boolean;
  /** Agent 心跳上报的源真实运行状态（runningKnown=false 时未知） */
  running: boolean;
  runningKnown: boolean;
  lastAt?: string;
  count: number;
}

/** 统计接口返回 */
export interface ChangeStatsResult {
  stats: ChangeStats;
  health: CollectHealth[];
  /** 哈希链校验摘要（常驻徽标用） */
  chain?: ChainStatus;
}

/** 时间轴样本 */
export interface TimelineSample {
  id: string;
  kind: ChangeKind;
  objectKey: string;
  actorUser?: string;
  at: string;
}

/** 时间轴时间片 */
export interface TimelineBucket {
  start: string;
  count: number;
  byKind: Record<string, number>;
  suspicious: number;
  samples: TimelineSample[];
}

/** 时间轴 */
export interface ChangeTimeline {
  from: string;
  to: string;
  bucket: string;
  total: number;
  truncated: boolean;
  buckets: TimelineBucket[];
}

/** 窗口统计 */
export interface WindowStat {
  n: number;
  avg: number;
  max: number;
  min: number;
}

/** 单个指标的窗口对比 */
export interface WindowMetric {
  key: string;
  label: string;
  unit: string;
  before: WindowStat;
  after: WindowStat;
  deltaPct: number;
  worsened: boolean;
  note?: string;
}

/** 前后窗口对比结果 */
export interface WindowResult {
  changeId: string;
  objectKey: string;
  t0: number;
  beforeSec: number;
  afterSec: number;
  partial: boolean;
  metrics: WindowMetric[];
  /** 同期信号：变更前后窗口内的信号计数与变更后代表信号 */
  signals: { before: number; after: number; items?: string[] };
  /** degraded / stable / insufficient */
  verdict: string;
  reasons: string[];
}

/** 哈希链校验结果 */
export interface ChainStatus {
  ok: boolean;
  checked: number;
  breaks?: string[];
  lastHash?: string;
}

/** 忽略规则列表结果 */
export interface IgnoreListResult {
  list: IgnoreRule[];
  blocked: string[];
}

/** 保存采集设置结果 */
export interface SaveSettingsResult {
  pushed: number;
  failed: number;
}

/** 忽略规则 */
export interface IgnoreRule {
  id: number;
  agentId: string;
  pattern: string;
  note: string;
  createdBy: string;
  createdAt: string;
}

/** 采集设置 */
export interface ChangeSettings {
  agentId: string;
  /** 规则适用平台（后端按主机 os 解析；全局默认可指定 linux / windows） */
  platform?: string;
  watchDirs: string[];
  excludeGlobs: string[];
  /** 六源独立开关：config/package/service/account/firewall/cron，缺省启用 */
  sources?: Record<string, boolean>;
  realtime: boolean;
  scanIntervalSeconds: number;
  maxFileBytes: number;
  metaRetentionDays: number;
  diffRetentionDays: number;
  snapshotRetentionDays: number;
  diffQuotaBytes: number;
  updatedAt?: string;
}

/** 回滚结果 */
export interface RestoreResult {
  objectKey: string;
  bytes: number;
  preSnapshotPath?: string;
  message: string;
}
