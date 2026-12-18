import request from "@/utils/request";
import type {
  AgentScanSummary,
  BaselineResult,
  FimBaseline,
  FimChange,
  FirewallState,
  LoginReport,
  LoginReportWire,
  SecurityOverview,
  ThreatFinding,
} from "./types";

const BASE_URL = "/api/v1/security";

/** 把登录安全报告的蛇形字段归一化为页面使用的驼峰结构。 */
function normalizeLoginReport(raw: LoginReportWire): LoginReport {
  return {
    logFile: raw.logFile ?? raw.log_file ?? "",
    bruteForce: raw.bruteForce ?? raw.brute_force ?? [],
    topFailedIps: raw.topFailedIps ?? raw.top_failed_ips ?? [],
    anomalies: raw.anomalies ?? [],
    failedCount: raw.failedCount ?? raw.failed_count ?? 0,
    successCount: raw.successCount ?? raw.success_count ?? 0,
    message: raw.message,
  };
}

/** 主机安全中心 API：总览评分、基线体检、登录安全、防火墙、FIM、威胁检测、多机扫描。 */
const SecurityAPI = {
  /** 总评分与五模块摘要（实时计算）。 */
  getSecurityOverview() {
    return request<unknown, SecurityOverview>({ url: `${BASE_URL}/overview`, method: "get" });
  },

  /** 执行一次基线体检（落库为新批次，并返回本批结果）。 */
  /** 管理员手动触发重算：重跑基线体检 + 登录/防火墙分析 + 重新评分（数秒）。 */
  refreshSecurityOverview() {
    return request<unknown, SecurityOverview>({
      url: `${BASE_URL}/overview/refresh`,
      method: "post",
    });
  },
  runBaselineScan() {
    return request<unknown, { scanId: number; list: BaselineResult[] }>({
      url: `${BASE_URL}/baseline/scan`,
      method: "post",
    });
  },
  /** 最新一批体检结果。 */
  getLatestBaseline() {
    return request<unknown, { list: BaselineResult[]; total: number }>({
      url: `${BASE_URL}/baseline/latest`,
      method: "get",
    });
  },

  /** 登录安全分析（最近 24 小时）。 */
  async getLoginReport() {
    const raw = await request<unknown, LoginReportWire>({
      url: `${BASE_URL}/login`,
      method: "get",
    });
    return normalizeLoginReport(raw);
  },

  /** 防火墙状态与规则列表。 */
  getFirewallState() {
    return request<unknown, FirewallState>({ url: `${BASE_URL}/firewall`, method: "get" });
  },
  /** 放行 / 封禁端口。 */
  changeFirewallPort(data: { port: number; proto: string; action: "allow" | "block" }) {
    return request<unknown, null>({ url: `${BASE_URL}/firewall/port`, method: "post", data });
  },
  /** 删除端口规则（后端从 JSON body 取 port / proto）。 */
  deleteFirewallPort(data: { port: number; proto: string }) {
    return request<unknown, null>({ url: `${BASE_URL}/firewall/port`, method: "delete", data });
  },
  /** 启用防火墙（内部先放行面板端口防锁死）。 */
  enableFirewall() {
    return request<unknown, null>({ url: `${BASE_URL}/firewall/enable`, method: "post" });
  },
  /** 停用防火墙（iptables 后端不支持）。 */
  disableFirewall() {
    return request<unknown, null>({ url: `${BASE_URL}/firewall/disable`, method: "post" });
  },

  /** FIM 基线列表。 */
  getFimBaselines() {
    return request<unknown, { list: FimBaseline[]; total: number }>({
      url: `${BASE_URL}/fim/baselines`,
      method: "get",
    });
  },
  /** 文件完整性变更事件。 */
  getFimEvents() {
    return request<unknown, { list: FimChange[]; total: number }>({
      url: `${BASE_URL}/fim/events`,
      method: "get",
    });
  },
  /** 重建 FIM 基线（以当前文件状态为新的可信基准）。 */
  rebuildFim() {
    return request<unknown, null>({ url: `${BASE_URL}/fim/rebuild`, method: "post" });
  },

  /** 威胁台账；activeOnly 为 true 只看未处理。 */
  getThreats(activeOnly = true) {
    return request<unknown, { list: ThreatFinding[]; total: number }>({
      url: `${BASE_URL}/threats`,
      method: "get",
      params: { status: activeOnly ? "active" : "all" },
    });
  },
  /** 立即扫描一轮威胁，返回本批发现。 */
  scanThreats() {
    return request<unknown, { list: ThreatFinding[]; total: number }>({
      url: `${BASE_URL}/threats/scan`,
      method: "post",
    });
  },
  /** 标记威胁已处理。 */
  resolveThreat(id: number) {
    return request<unknown, null>({
      url: `${BASE_URL}/threats/${id}/resolve`,
      method: "post",
    });
  },

  /** 多机体检列表：全部纳管主机（含未扫描）+ 全平台基线均分与扫描覆盖数。 */
  getAgentScans() {
    return request<
      unknown,
      { list: AgentScanSummary[]; total: number; avgScore: number; scanned: number }
    >({
      url: `${BASE_URL}/agents`,
      method: "get",
    });
  },
  /** 某主机最新一批基线明细。 */
  getAgentBaseline(agentId: string) {
    return request<unknown, { list: BaselineResult[]; total: number }>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/baseline`,
      method: "get",
    });
  },
  /** 下发远程基线扫描（经 collector 通道，结果异步回传）。 */
  triggerAgentScan(agentId: string) {
    return request<unknown, null>({
      url: `${BASE_URL}/agents/${encodeURIComponent(agentId)}/scan`,
      method: "post",
    });
  },
};

export default SecurityAPI;

export * from "./types";
