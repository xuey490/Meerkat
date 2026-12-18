import { computed, onActivated, onMounted, onUnmounted, ref, watch } from "vue";
import MonitorAPI from "@/api/monitor";
import type { Job, MonitorAgent, MonitorAlert, MonitorOverview } from "@/api/monitor";
import SecurityAPI from "@/api/security";
import type { SecurityOverview } from "@/api/security";
import EventCenterAPI from "@/api/eventcenter";
import type { EventCenterStats, EventFacets, EventIncident } from "@/api/eventcenter/types";
import ChangeAPI from "@/api/change";
import type { ChangeStatsResult } from "@/api/change/types";
import LogAPI from "@/api/system/log";
import type { LogItem, VisitOverviewDetail, VisitTrendDetail } from "@/api/system/log";
import OnlineUserAPI from "@/api/system/online-user";
import type { OnlineOverview } from "@/api/system/online-user";
import { SseTopics } from "@/enums/sse";
import { useSse } from "@/utils/sse";
import { formatBinarySize, formatDateTime as formatDateTimeBase } from "@/utils/format";

const CHANGE_KIND_LABELS: Record<string, string> = {
  config: "配置",
  package: "软件包",
  service: "服务",
  account: "账号",
  firewall: "防火墙",
  cron: "定时任务",
};

const EVENT_FAMILY_LABELS: Record<string, string> = {
  change: "变更事件",
  metric: "指标异常",
  "net.anomaly": "网络异常",
  "auth.anomaly": "认证异常",
  webshell: "WebShell",
  "proc.anomaly": "进程异常",
  log_growth: "日志异常",
  security: "安全基线",
};

const INCIDENT_SEVERITY_LABELS: Record<string, string> = {
  critical: "严重",
  high: "高危",
  medium: "中危",
  low: "低危",
  info: "提示",
};

const LOG_MODULE_LABELS: Record<string, string> = {
  monitor: "监控",
  eventcenter: "事件",
  security: "安全",
  system: "系统",
  auth: "认证",
  user: "用户",
  role: "角色",
  menu: "菜单",
  notice: "公告",
  workflow: "流程",
  ai: "AI",
  change: "变更",
  alert: "告警",
  job: "任务",
};

const JOB_TARGET_LABELS: Record<string, string> = {
  aiAgentTask: "AI 智能巡检",
  backupPostgres: "PostgreSQL 备份",
};

const METRIC_LABELS: Record<string, string> = {
  cpu_usage: "CPU 利用率",
  mem_usage: "内存利用率",
  disk_usage: "磁盘利用率",
  swap_usage: "Swap 利用率",
  load1: "1 分钟负载",
  tcp_conn: "TCP 连接数",
};

const ENV_LABELS: Record<string, string> = {
  production: "生产",
  prod: "生产",
  staging: "预发",
  test: "测试",
  dev: "开发",
};

function pad2(n: number) {
  return String(n).padStart(2, "0");
}

function toDateStr(d: Date) {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
}

export function parseTime(value?: string): Date | null {
  if (!value) return null;
  const normalized = value.includes("T") ? value : value.replace(" ", "T");
  const date = new Date(normalized);
  return Number.isNaN(date.getTime()) ? null : date;
}

/**
 * formatDateTime（P2-3 收编）：委托给 @/utils/format 的统一实现。
 * 本仪表盘的历史口径 = 解析为本地时间、不带秒，故固定传
 * { local: true, withSeconds: false }；空值由统一实现返回 "-"（原为 "—"）。
 */
export function formatDateTime(value?: string) {
  return formatDateTimeBase(value, { local: true, withSeconds: false });
}

export function formatTimeShort(value?: string) {
  const date = parseTime(value);
  if (!date) return "—";
  return `${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}`;
}

export function formatClock(value?: string) {
  const date = parseTime(value);
  if (!date) return "—";
  return `${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
}

export function relativeTime(value?: string) {
  const date = parseTime(value);
  if (!date) return "—";
  const diff = Date.now() - date.getTime();
  if (diff < 0) return formatDateTime(value);
  const minutes = Math.floor(diff / 60000);
  if (minutes < 1) return "刚刚";
  if (minutes < 60) return `${minutes} 分钟前`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} 小时前`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days} 天前`;
  return formatDateTime(value);
}

export function formatUptime(seconds?: number) {
  if (!seconds || seconds <= 0) return "—";
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (days > 0) return `${days}天 ${hours}小时`;
  if (hours > 0) return `${hours}小时 ${minutes}分`;
  return `${minutes}分钟`;
}

function formatCount(value: number) {
  return value.toLocaleString("en-US");
}

function growthInfo(rate?: number | null) {
  if (rate == null || !Number.isFinite(rate)) {
    return { text: "--", dir: "flat" as const, tone: "info" as const };
  }
  const abs = Math.abs(rate);
  if (abs < 0.005) {
    return { text: "0%", dir: "flat" as const, tone: "info" as const };
  }
  const text = `${abs.toFixed(2).replace(/\.?0+$/, "")}%`;
  return {
    text,
    dir: rate > 0 ? ("up" as const) : ("down" as const),
    tone: rate > 0 ? ("success" as const) : ("danger" as const),
  };
}

const DEFAULT_MONITOR_OVERVIEW: MonitorOverview = {
  total: 0,
  online: 0,
  suspect: 0,
  offline: 0,
  activeAlerts: 0,
  telegrafStale: 0,
  telegrafDown: 0,
};

const DEFAULT_SECURITY_OVERVIEW: SecurityOverview = {
  total: 0,
  grade: "",
  baseline: 0,
  login: 0,
  firewall: 0,
  fim: 0,
  threat: 0,
  modules: {},
  scoredAt: "",
};

const DEFAULT_EVENT_STATS: EventCenterStats = {
  signals24h: 0,
  incidents24h: 0,
  actions24h: 0,
  incidentsOpen: 0,
  incidentsUnresolved: 0,
  incidentsTotal: 0,
  byStatus: {},
  paused: false,
  learning: false,
  enabled: false,
};

const DEFAULT_VISIT_OVERVIEW: VisitOverviewDetail = {
  todayUvCount: 0,
  uvGrowthRate: 0,
  totalUvCount: 0,
  todayPvCount: 0,
  pvGrowthRate: 0,
  totalPvCount: 0,
};

function fulfilled<T>(result: PromiseSettledResult<T>): T | null {
  return result.status === "fulfilled" ? result.value : null;
}

/**
 * 首页看板数据聚合：并行拉取监控、安全、事件、变更、计划任务、访问统计与在线会话，
 * 通过 SSE 订阅实时变更并按分钟静默刷新。
 */
export function useDashboard() {
  const { isConnected, on } = useSse();

  const initialLoading = ref(true);
  const refreshing = ref(false);
  const lastUpdatedAt = ref<Date | null>(null);
  const loadedOnce = ref(false);

  const monitorOverview = ref<MonitorOverview>({ ...DEFAULT_MONITOR_OVERVIEW });
  const agents = ref<MonitorAgent[]>([]);
  const alerts = ref<MonitorAlert[]>([]);
  const securityOverview = ref<SecurityOverview>({ ...DEFAULT_SECURITY_OVERVIEW, modules: {} });
  const securityAgents = ref({ avgScore: 0, scanned: 0, total: 0 });
  const eventStats = ref<EventCenterStats>({ ...DEFAULT_EVENT_STATS, byStatus: {} });
  const eventFacets = ref<EventFacets>({
    families: [],
    severities: [],
    knownFamilies: [],
    responseTools: [],
    modes: [],
  });
  const openIncidents = ref<EventIncident[]>([]);
  const changeResult = ref<ChangeStatsResult | null>(null);
  const visitOverview = ref<VisitOverviewDetail>({ ...DEFAULT_VISIT_OVERVIEW });
  const visitTrend = ref<VisitTrendDetail>({ dates: [], pvList: [], uvList: [] });
  const onlineOverview = ref<OnlineOverview>({ total: 0, userTotal: 0 });
  const jobs = ref<Job[]>([]);
  const operLogs = ref<LogItem[]>([]);
  const operLogsLoadedAt = ref(0);
  const trendRange = ref<7 | 30>(7);

  const lastUpdatedText = computed(() =>
    lastUpdatedAt.value ? formatTimeShort(lastUpdatedAt.value.toISOString()) : "—"
  );

  // ---------- 主机 ----------
  const onlineRate = computed(() => {
    const total = monitorOverview.value.total;
    return total > 0 ? Math.round((monitorOverview.value.online / total) * 1000) / 10 : 0;
  });

  const hostPercent = computed(() => {
    const total = monitorOverview.value.total;
    if (!total) return { online: 0, suspect: 0, offline: 0 };
    return {
      online: (monitorOverview.value.online / total) * 100,
      suspect: (monitorOverview.value.suspect / total) * 100,
      offline: (monitorOverview.value.offline / total) * 100,
    };
  });

  const telegrafIssue = computed(
    () => monitorOverview.value.telegrafStale + monitorOverview.value.telegrafDown
  );

  const queueIssue = computed(
    () => agents.value.filter((a) => (a.queueUsagePercent || 0) > 0).length
  );

  const hostRows = computed(() =>
    [...agents.value]
      .map((a) => {
        const memTotal = a.memoryTotalBytes || 0;
        const memUsed = a.memoryUsedBytes || 0;
        const memPercent = memTotal > 0 ? Math.min(100, (memUsed / memTotal) * 100) : 0;
        const offline = a.onlineState !== "online" && a.onlineState !== "suspect";
        const suspect = a.onlineState === "suspect";
        const queuePercent = a.queueUsagePercent || 0;
        return {
          id: a.id,
          hostname: a.hostname || a.id,
          ip: a.currentIp || "—",
          osLabel: a.os === "windows" ? "Windows" : a.os === "linux" ? "Linux" : a.os || "未知",
          osVersion: a.osVersion || a.os || "—",
          envLabel: ENV_LABELS[a.environment] || a.environment || "默认",
          cores: a.logicalCpuCores || a.physicalCpuCores || 0,
          statusTone: offline ? "muted" : suspect ? "warning" : "success",
          offline,
          memPercent,
          memPercentText: memPercent.toFixed(memPercent >= 10 ? 0 : 1),
          memTone: memPercent >= 90 ? "danger" : memPercent >= 80 ? "warning" : "primary",
          memUsedText: formatBinarySize(memUsed),
          memTotalText: formatBinarySize(memTotal),
          loadText: Number(a.load1 || 0).toFixed(2),
          processCount: a.processCount ?? 0,
          listeningPortCount: a.listeningPortCount ?? 0,
          queuePercent,
          queueText:
            queuePercent > 0 ? `${queuePercent.toFixed(0)}%` : formatBinarySize(a.queueBytes || 0),
          uptimeText: formatUptime(a.systemUptimeSeconds),
          uptimeLabel:
            formatUptime(a.systemUptimeSeconds) === "—"
              ? "运行时长未知"
              : `已运行 ${formatUptime(a.systemUptimeSeconds)}`,
          heartbeatText: relativeTime(a.lastHeartbeatAt),
        };
      })
      .sort((a, b) => {
        const weight = (x: typeof a) => (x.offline ? 1 : 0);
        return weight(a) - weight(b) || a.hostname.localeCompare(b.hostname);
      })
      // 首页只展示前 4 台主机（在线优先、按主机名排序），完整列表走「全部主机」。
      .slice(0, 4)
  );

  const agentNameMap = computed(() => {
    const map: Record<string, string> = {};
    agents.value.forEach((a) => {
      map[a.id] = a.hostname || a.id;
    });
    return map;
  });

  function agentName(agentId: string) {
    return agentNameMap.value[agentId] || agentId || "未知主机";
  }

  // ---------- 告警 ----------
  const alertStats = computed(() => {
    const list = alerts.value;
    const critical = list.filter((a) => a.level === "critical" || a.state === "critical").length;
    const warning = list.filter((a) => a.level === "warning" || a.state === "warning").length;
    const unacked = list.filter((a) => !a.acknowledged).length;
    return { critical, warning, unacked, acked: list.length - unacked };
  });

  const alertsTotal = computed(() =>
    Math.max(monitorOverview.value.activeAlerts, alerts.value.length)
  );

  const sortedAlerts = computed(() =>
    [...alerts.value].sort((a, b) => {
      const rank = (x: MonitorAlert) => (x.level === "critical" || x.state === "critical" ? 0 : 1);
      const diff = rank(a) - rank(b);
      if (diff !== 0) return diff;
      return (
        (parseTime(b.firstFiredAt)?.getTime() ?? 0) - (parseTime(a.firstFiredAt)?.getTime() ?? 0)
      );
    })
  );

  /** 首页活跃告警面板只展示前 7 条（按级别 + 触发时间排序），完整列表走「告警中心」。 */
  const topAlerts = computed(() => sortedAlerts.value.slice(0, 7));

  function alertLevelLabel(alert: MonitorAlert) {
    return alert.level === "critical" || alert.state === "critical" ? "严重" : "警告";
  }

  function alertLevelTone(alert: MonitorAlert) {
    return alert.level === "critical" || alert.state === "critical" ? "danger" : "warning";
  }

  function alertTitle(alert: MonitorAlert) {
    if (alert.message) return alert.message;
    const dedupKey = alert.dedupKey || "";
    if (dedupKey.startsWith("host_offline")) return "主机离线告警";
    const rawName = alert.ruleName || alert.metricKey || "";
    const name =
      METRIC_LABELS[alert.metricKey || ""] ||
      (rawName && rawName !== alert.metricKey ? rawName : "") ||
      "资源告警";
    const target = alert.targetId && alert.targetId.length <= 16 ? `（${alert.targetId}）` : "";
    return `${name}超过阈值${target}`;
  }

  // ---------- 安全 ----------
  const securityModules = computed(() => {
    const s = securityOverview.value;
    const modules = [
      { key: "baseline", label: "基线体检", score: s.baseline, max: 40 },
      { key: "login", label: "登录安全", score: s.login, max: 20 },
      { key: "firewall", label: "防火墙", score: s.firewall, max: 15 },
      { key: "fim", label: "文件完整性", score: s.fim, max: 15 },
      { key: "threat", label: "威胁检测", score: s.threat, max: 10 },
    ];
    return modules.map((m) => {
      const percent = Math.max(0, Math.min(100, (m.score / m.max) * 100));
      return {
        ...m,
        percent,
        tone: percent >= 85 ? "success" : percent >= 50 ? "warning" : "danger",
        summary: s.modules?.[m.key] || "",
      };
    });
  });

  const scoreTone = computed(() => {
    const total = securityOverview.value.total;
    if (total >= 85) return "success";
    if (total >= 70) return "primary";
    if (total >= 60) return "warning";
    return "danger";
  });

  const scoreColorVar = computed(() => {
    switch (scoreTone.value) {
      case "success":
        return "var(--el-color-success)";
      case "primary":
        return "var(--el-color-primary)";
      case "warning":
        return "var(--el-color-warning)";
      default:
        return "var(--el-color-danger)";
    }
  });

  const RING_CIRCUMFERENCE = 2 * Math.PI * 52;

  const ringOffset = computed(() => {
    const total = Math.max(0, Math.min(100, securityOverview.value.total || 0));
    return RING_CIRCUMFERENCE * (1 - total / 100);
  });

  // ---------- 事件中心 ----------
  const eventFamilyBars = computed(() => {
    const families = eventFacets.value.families || [];
    if (!families.length) return [];
    const max = Math.max(...families.map((f) => f.total), 1);
    return [...families]
      .sort((a, b) => b.total - a.total)
      .slice(0, 5)
      .map((f) => ({
        key: f.key,
        label: EVENT_FAMILY_LABELS[f.key] || f.key,
        total: f.total,
        open: f.open,
        percent: Math.max(4, (f.total / max) * 100),
      }));
  });

  const eventRunState = computed(() => {
    const s = eventStats.value;
    if (!s.enabled) return "未启用";
    if (s.paused) return "已暂停";
    if (s.learning) return "学习中";
    return "运行中";
  });

  const eventRunTone = computed(() => {
    const s = eventStats.value;
    if (!s.enabled) return "muted";
    if (s.paused) return "warning";
    return "success";
  });

  function incidentLabel(severity: string) {
    return INCIDENT_SEVERITY_LABELS[severity] || severity || "提示";
  }

  function incidentTone(severity: string) {
    if (severity === "critical") return "danger";
    if (severity === "high") return "warning";
    if (severity === "medium") return "primary";
    return "info";
  }

  // ---------- 变更 ----------
  const changeStats = computed(() => changeResult.value?.stats ?? null);
  const changeChain = computed(() => changeResult.value?.chain ?? null);
  const changeTotal = computed(() => changeStats.value?.total ?? 0);
  const changeSuspicious = computed(() => changeStats.value?.byVerdict?.suspicious ?? 0);
  const changeSuspicious24h = computed(() => changeStats.value?.suspicious24h ?? 0);
  const changeLastAt = computed(() => changeStats.value?.lastObservedAt || "");

  function verdictValue(key: string) {
    return changeStats.value?.byVerdict?.[key] ?? 0;
  }

  const verdictSegments = computed(() => {
    const total = changeTotal.value || 1;
    const byVerdict = changeStats.value?.byVerdict || {};
    return [
      { key: "normal", label: "正常", value: byVerdict.normal ?? 0 },
      { key: "unclear", label: "待观察", value: byVerdict.unclear ?? 0 },
      { key: "suspicious", label: "可疑", value: byVerdict.suspicious ?? 0 },
    ].map((v) => ({ ...v, percent: (v.value / total) * 100 }));
  });

  const changeKinds = computed(() => {
    const byKind = changeStats.value?.byKind || {};
    const rows = Object.entries(byKind).map(([key, value]) => ({
      key,
      label: CHANGE_KIND_LABELS[key] || key,
      value,
    }));
    if (!rows.length) return [];
    const max = Math.max(...rows.map((r) => r.value), 1);
    return rows
      .sort((a, b) => b.value - a.value)
      .map((r) => ({ ...r, percent: Math.max(4, (r.value / max) * 100) }));
  });

  // ---------- 访问 ----------
  const pvGrowth = computed(() => growthInfo(visitOverview.value.pvGrowthRate));
  const uvGrowth = computed(() => growthInfo(visitOverview.value.uvGrowthRate));
  const totalPvText = computed(() => formatCount(visitOverview.value.totalPvCount || 0));
  const totalUvText = computed(() => formatCount(visitOverview.value.totalUvCount || 0));

  // ---------- 计划任务 / 系统动态 ----------
  const jobRows = computed(() =>
    jobs.value.map((j) => {
      const lastStatus = (j.lastStatus || "").toLowerCase();
      return {
        id: j.id,
        name: j.name || `任务 #${j.id}`,
        cron: j.cronExpression || "—",
        enabled: j.status === "0",
        targetLabel: JOB_TARGET_LABELS[j.invokeTarget] || j.invokeTarget || "自定义任务",
        lastStatusLabel:
          lastStatus === "success" ? "成功" : lastStatus === "failed" ? "失败" : "未运行",
        lastStatusTone:
          lastStatus === "success" ? "success" : lastStatus === "failed" ? "danger" : "muted",
        lastRunText: j.lastRunAt ? relativeTime(j.lastRunAt) : "尚未执行",
      };
    })
  );

  const enabledJobCount = computed(() => jobRows.value.filter((j) => j.enabled).length);

  const operLogRows = computed(() =>
    [...operLogs.value]
      .sort(
        (a, b) =>
          (parseTime(b.createTime)?.getTime() ?? 0) - (parseTime(a.createTime)?.getTime() ?? 0)
      )
      .slice(0, 6)
      .map((log) => ({
        id: log.id,
        moduleLabel: LOG_MODULE_LABELS[log.module || ""] || log.module || "系统",
        title: log.title || log.requestUri || "系统操作",
        operator: log.operatorName || "系统",
        timeText: log.createTime ? relativeTime(log.createTime) : "—",
        ok: log.status === 1 || log.status == null,
      }))
  );

  // ---------- 数据加载 ----------
  async function loadVisitTrend() {
    const end = new Date();
    const start = new Date(end);
    start.setDate(end.getDate() - (trendRange.value - 1));
    try {
      const data = await LogAPI.getVisitTrend({
        startDate: toDateStr(start),
        endDate: toDateStr(end),
      });
      if (data) visitTrend.value = data;
    } catch (error) {
      console.warn("[dashboard] 访问趋势加载失败", error);
    }
  }

  /** 操作日志按需加载：切换到「系统动态」时触发，60 秒内复用缓存，减少首页并发请求数。 */
  async function loadOperLogs(force = false) {
    if (!force && operLogs.value.length && Date.now() - operLogsLoadedAt.value < 60000) {
      return;
    }
    try {
      const page = await LogAPI.getPage({ pageNum: 1, pageSize: 8 });
      operLogs.value = page?.list || [];
      operLogsLoadedAt.value = Date.now();
    } catch (error) {
      console.warn("[dashboard] 操作日志加载失败", error);
    }
  }

  let inFlight = false;
  let pendingReload = false;

  async function loadAll(silent = false) {
    if (inFlight) {
      pendingReload = true;
      return;
    }
    inFlight = true;

    if (silent) {
      refreshing.value = true;
    } else if (loadedOnce.value) {
      refreshing.value = true;
    } else {
      initialLoading.value = true;
    }

    const end = new Date();
    const start = new Date(end);
    start.setDate(end.getDate() - (trendRange.value - 1));

    try {
      const results = await Promise.allSettled([
        MonitorAPI.getOverview(),
        MonitorAPI.getAgents({ pageNum: 1, pageSize: 100 }),
        MonitorAPI.getAlerts({ pageNum: 1, pageSize: 100, scope: "active" }),
        SecurityAPI.getSecurityOverview(),
        SecurityAPI.getAgentScans(),
        EventCenterAPI.getStats(),
        EventCenterAPI.getFacets(),
        EventCenterAPI.getIncidents({ pageNum: 1, pageSize: 4, status: "open" }),
        ChangeAPI.getChangeStats(),
        OnlineUserAPI.getOverview(),
        MonitorAPI.getJobs({ pageNum: 1, pageSize: 10 }),
        LogAPI.getVisitOverview(),
        LogAPI.getVisitTrend({ startDate: toDateStr(start), endDate: toDateStr(end) }),
      ]);

      const overview = fulfilled(results[0]);
      if (overview) monitorOverview.value = overview;

      const agentsPage = fulfilled(results[1]);
      if (agentsPage) agents.value = agentsPage.list || [];

      const alertsPage = fulfilled(results[2]);
      if (alertsPage) alerts.value = alertsPage.list || [];

      const security = fulfilled(results[3]);
      if (security) {
        securityOverview.value = {
          ...DEFAULT_SECURITY_OVERVIEW,
          ...security,
          modules: security.modules || {},
        };
      }

      const scans = fulfilled(results[4]);
      if (scans) {
        securityAgents.value = {
          avgScore: scans.avgScore ?? 0,
          scanned: scans.scanned ?? 0,
          total: scans.total ?? 0,
        };
      }

      const stats = fulfilled(results[5]);
      if (stats) {
        eventStats.value = { ...DEFAULT_EVENT_STATS, ...stats, byStatus: stats.byStatus || {} };
      }

      const facets = fulfilled(results[6]);
      if (facets) eventFacets.value = facets;

      const incidentsPage = fulfilled(results[7]);
      if (incidentsPage) openIncidents.value = incidentsPage.list || [];

      const changes = fulfilled(results[8]);
      if (changes) changeResult.value = changes;

      const online = fulfilled(results[9]);
      if (online) onlineOverview.value = { ...online };

      const jobsPage = fulfilled(results[10]);
      if (jobsPage) jobs.value = jobsPage.list || [];

      const visit = fulfilled(results[11]);
      if (visit) visitOverview.value = visit;

      const trend = fulfilled(results[12]);
      if (trend) visitTrend.value = trend;

      lastUpdatedAt.value = new Date();
    } finally {
      inFlight = false;
      initialLoading.value = false;
      refreshing.value = false;
      loadedOnce.value = true;
      if (pendingReload) {
        pendingReload = false;
        scheduleRefresh();
      }
    }
  }

  function refreshAll() {
    loadOperLogs(true);
    return loadAll(true);
  }

  /**
   * 轻量实时刷新：仅拉取变化最快的监控总览、活跃告警与事件统计 3 个接口。
   * 后端每 5 秒广播一次 monitor-agent-status，全量刷新 13 个接口会很快耗尽 IP 限流配额，
   * 因此 SSE 触发只走这里，安全 / 变更 / 计划任务 / 访问趋势由分钟级轮询兜底。
   */
  let liveInFlight = false;

  async function loadLive() {
    if (liveInFlight || inFlight) return;
    liveInFlight = true;
    try {
      const [ov, al, st] = await Promise.allSettled([
        MonitorAPI.getOverview(),
        MonitorAPI.getAlerts({ pageNum: 1, pageSize: 100, scope: "active" }),
        EventCenterAPI.getStats(),
      ]);
      const overview = fulfilled(ov);
      if (overview) monitorOverview.value = overview;
      const alertsPage = fulfilled(al);
      if (alertsPage) alerts.value = alertsPage.list || [];
      const stats = fulfilled(st);
      if (stats) {
        eventStats.value = { ...DEFAULT_EVENT_STATS, ...stats, byStatus: stats.byStatus || {} };
      }
      lastUpdatedAt.value = new Date();
    } finally {
      liveInFlight = false;
    }
  }

  // ---------- 实时与轮询 ----------
  const unsubscribers: Array<() => void> = [];
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let pollTimer: ReturnType<typeof setInterval> | null = null;
  let lastLiveAt = 0;
  const SSE_MIN_INTERVAL = 15000;

  /** SSE 事件节流刷新：1.5 秒防抖 + 距上次实时刷新至少 15 秒，避免高频广播打满接口限流配额。 */
  function scheduleRefresh() {
    if (debounceTimer) clearTimeout(debounceTimer);
    const elapsed = Date.now() - lastLiveAt;
    const wait = Math.max(1500, SSE_MIN_INTERVAL - elapsed);
    debounceTimer = setTimeout(() => {
      debounceTimer = null;
      lastLiveAt = Date.now();
      if (document.visibilityState === "visible") loadLive();
    }, wait);
  }

  function handleOnlineUsers(payload: unknown) {
    if (typeof payload === "number" && Number.isFinite(payload)) {
      onlineOverview.value = { ...onlineOverview.value, userTotal: payload };
      return;
    }
    if (payload && typeof payload === "object") {
      const data = payload as Partial<OnlineOverview>;
      onlineOverview.value = {
        total: typeof data.total === "number" ? data.total : onlineOverview.value.total,
        userTotal:
          typeof data.userTotal === "number" ? data.userTotal : onlineOverview.value.userTotal,
      };
    }
  }

  watch(trendRange, () => {
    loadVisitTrend();
  });

  onMounted(() => {
    loadAll();
    unsubscribers.push(on(SseTopics.MONITOR_AGENT_STATUS, scheduleRefresh));
    unsubscribers.push(on(SseTopics.MONITOR_ALERT, scheduleRefresh));
    unsubscribers.push(on(SseTopics.MONITOR_METRIC_FRESHNESS, scheduleRefresh));
    unsubscribers.push(on(SseTopics.ONLINE_USERS, handleOnlineUsers));
    pollTimer = setInterval(() => {
      if (document.visibilityState === "visible") loadAll(true);
    }, 60000);
  });

  onActivated(() => {
    if (loadedOnce.value) loadAll(true);
  });

  onUnmounted(() => {
    unsubscribers.forEach((off) => off());
    unsubscribers.length = 0;
    if (debounceTimer) clearTimeout(debounceTimer);
    if (pollTimer) clearInterval(pollTimer);
  });

  return {
    // 状态
    isConnected,
    initialLoading,
    refreshing,
    lastUpdatedAt,
    lastUpdatedText,
    trendRange,
    // 原始数据
    monitorOverview,
    agents,
    alerts,
    securityOverview,
    securityAgents,
    eventStats,
    eventFacets,
    openIncidents,
    changeStats,
    changeChain,
    visitOverview,
    visitTrend,
    onlineOverview,
    jobs,
    operLogs,
    // 派生数据
    onlineRate,
    hostPercent,
    telegrafIssue,
    queueIssue,
    hostRows,
    agentName,
    alertStats,
    alertsTotal,
    topAlerts,
    alertLevelLabel,
    alertLevelTone,
    alertTitle,
    securityModules,
    scoreTone,
    scoreColorVar,
    ringOffset,
    RING_CIRCUMFERENCE,
    eventFamilyBars,
    eventRunState,
    eventRunTone,
    incidentLabel,
    incidentTone,
    changeTotal,
    changeSuspicious,
    changeSuspicious24h,
    changeLastAt,
    verdictSegments,
    verdictValue,
    changeKinds,
    pvGrowth,
    uvGrowth,
    totalPvText,
    totalUvText,
    jobRows,
    enabledJobCount,
    operLogRows,
    // 方法
    refreshAll,
    loadVisitTrend,
    loadOperLogs,
  };
}
