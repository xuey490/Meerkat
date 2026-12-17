/** 主机安全中心类型定义：总览评分、基线体检、登录安全、防火墙、FIM、威胁检测、多机扫描。 */

/** 安全总览：总分与五模块得分（基线 40 / 登录 20 / 防火墙 15 / FIM 15 / 威胁 10）。 */
export interface SecurityOverview {
  /** 总分（0-100）。 */
  total: number;
  /** 等级：优秀 / 良好 / 一般 / 危险。 */
  grade: string;
  baseline: number;
  login: number;
  firewall: number;
  fim: number;
  threat: number;
  /** 各模块一句话摘要（键与模块名对应）。 */
  modules: Record<string, string>;
  /** 评分计算时间。 */
  scoredAt: string;
}

/** 一条基线体检结果（pass / warn / fail）。 */
export interface BaselineResult {
  id?: number;
  scanId?: number;
  agentId?: string;
  /** 分类（ssh / password / account 等）。 */
  category: string;
  /** 检查项唯一标识。 */
  itemKey: string;
  title: string;
  status: "pass" | "warn" | "fail";
  detail: string;
  /** 修复建议，通过时为空。 */
  suggestion: string;
  weight: number;
}

/** 登录安全分析报告（数据窗口为最近 24 小时）。 */
export interface LoginReport {
  /** 数据源（认证日志路径，或 Windows 安全事件日志说明）。 */
  logFile: string;
  /** 疑似暴力破解目标（同账户失败 ≥ 5 次）。 */
  bruteForce: { user: string; count: number; ips: string[] }[];
  /** 失败次数最多的前 10 个来源 IP。 */
  topFailedIps: { ip: string; count: number }[];
  /** 异常登录（root / Administrator 远程登录等）。 */
  anomalies: { time: string; user: string; ip: string; reason: string }[];
  failedCount: number;
  successCount: number;
  /** 解释报告为空的原因；为空表示数据正常。 */
  message?: string;
}

/** GET /security/login 的原始 JSON 形态。后端该结构体字段为蛇形 json tag
 * （log_file / brute_force / top_failed_ips / failed_count / success_count），
 * API 层据此做一次归一化再交给页面，两种字段名都兜住。 */
export interface LoginReportWire {
  logFile?: string;
  log_file?: string;
  bruteForce?: { user: string; count: number; ips: string[] }[];
  brute_force?: { user: string; count: number; ips: string[] }[];
  topFailedIps?: { ip: string; count: number }[];
  top_failed_ips?: { ip: string; count: number }[];
  anomalies?: { time: string; user: string; ip: string; reason: string }[];
  failedCount?: number;
  failed_count?: number;
  successCount?: number;
  success_count?: number;
  message?: string;
}

/** 统一结构后的一条防火墙规则。 */
export interface FirewallRule {
  /** 规则标识：ufw/iptables 为编号，Windows 为规则名（删除时使用）。 */
  ref: string;
  proto: string;
  port: string;
  action: string;
  /** 后端原始输出，便于人工核对。 */
  raw: string;
  /** 是否由本面板创建；只有这类规则允许删除。 */
  managed: boolean;
}

/** 防火墙状态与规则列表。 */
export interface FirewallState {
  /** firewalld / ufw / iptables / windows / none。 */
  backend: string;
  enabled: boolean;
  rules: FirewallRule[];
}

/** FIM 基线条目。 */
export interface FimBaseline {
  id: number;
  path: string;
  sha256: string;
  size: number;
  modTime: string;
  enabled: boolean;
}

/** 一条文件完整性变更事件。 */
export interface FimChange {
  id: number;
  path: string;
  oldSha256: string;
  newSha256: string;
  level: "warning" | "critical";
  message: string;
  createdAt: string;
}

/** 一条威胁发现。 */
export interface ThreatFinding {
  id: number;
  agentId: string;
  kind: string;
  name: string;
  detail: string;
  severity: "info" | "warning" | "critical";
  status: "active" | "resolved";
  firstSeen: string;
  lastSeen: string;
  resolvedAt?: string;
}

/** 多机体检的单机行：全部纳管主机（含从未扫描过的）。 */
export interface AgentScanSummary {
  agentId: string;
  /** 主机名（空时后端回退为主机 ID）。 */
  hostname: string;
  /** 当前 IP。 */
  ip: string;
  /** 在线状态：online / suspect / offline。 */
  onlineState: "online" | "suspect" | "offline" | string;
  /** 最近一次基线扫描得分；null 表示从未扫描。 */
  score: number | null;
  /** 最近扫描时间；null 表示从未扫描。 */
  scannedAt: string | null;
}
