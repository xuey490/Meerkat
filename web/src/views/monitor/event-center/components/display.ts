/**
 * 事件中心的展示辅助：状态/等级/场景的中文标签与标签颜色映射。
 * 与后端 internal/eventcenter 的取值保持一致。
 */
import type {
  EventIncident,
  EventSeverity,
  IncidentStatus,
  TriggerMode,
} from "@/api/eventcenter/types";

/** severityTagType 等级 → el-tag 类型。 */
export function severityTagType(severity: string): "danger" | "warning" | "info" | "success" {
  switch (severity) {
    case "critical":
      return "danger";
    case "high":
      return "danger";
    case "medium":
      return "warning";
    case "low":
      return "info";
    default:
      return "info";
  }
}

/** statusText 事件状态中文。 */
export function statusText(status: string): string {
  const map: Record<string, string> = {
    open: "待处置",
    triggered: "已触发",
    running: "执行中",
    resolved: "已处置",
    ignored: "已忽略",
    taken_over: "已接管",
    failed: "失败",
    resolved_unverified: "已处置（未验证）",
    awaiting_approval: "待确认",
    skipped: "已跳过",
  };
  return map[status] || status;
}

/** statusTagType 事件状态 → el-tag 类型。 */
export function statusTagType(
  status: string
): "danger" | "warning" | "info" | "success" | "primary" {
  switch (status) {
    case "open":
    case "awaiting_approval":
      return "warning";
    case "triggered":
    case "running":
      return "primary";
    case "resolved":
    case "resolved_unverified":
      return "success";
    case "failed":
      return "danger";
    default:
      return "info";
  }
}

/** modeText 运行模式中文。 */
export function modeText(mode: string): string {
  const map: Record<string, string> = {
    shadow: "影子",
    assist: "协助",
    auto: "自主",
  };
  return map[mode] || mode || "-";
}

/** modeTagType 运行模式 → el-tag 类型。 */
export function modeTagType(mode: string): "warning" | "primary" | "danger" | "info" {
  switch (mode) {
    case "shadow":
      return "info";
    case "assist":
      return "primary";
    case "auto":
      return "danger";
    default:
      return "info";
  }
}

/** familyText 场景中文标签。 */
export function familyText(family: string): string {
  const map: Record<string, string> = {
    webshell: "WebShell",
    "auth.anomaly": "登录异常",
    "proc.anomaly": "可疑进程",
    "net.anomaly": "异常外联",
    log_growth: "日志暴涨",
    metric: "指标告警",
    change: "变更",
    security: "主机安全",
  };
  return map[family] || family;
}

/** verdictText 裁决中文。 */
export function verdictText(verdict: string): string {
  const map: Record<string, string> = {
    allow: "放行",
    confirm: "已确认",
    deny: "拒绝",
    shadow: "影子",
  };
  return map[verdict] || verdict;
}

/** verdictTagType 裁决 → el-tag 类型。 */
export function verdictTagType(verdict: string): "success" | "warning" | "danger" | "info" {
  switch (verdict) {
    case "allow":
      return "success";
    case "confirm":
      return "warning";
    case "deny":
      return "danger";
    default:
      return "info";
  }
}

/** incidentActive 事件是否仍处于活动状态（可继续处置）。 */
export function incidentActive(inc: EventIncident): boolean {
  return ["open", "triggered", "running", "awaiting_approval"].includes(inc.status);
}

/** sevRank 等级排序权重（降序展示用）。 */
export function sevRank(s: EventSeverity | string): number {
  const order = ["critical", "high", "medium", "low", "info"];
  return order.indexOf(s);
}

/** formatTime 时间列显示（YYYY-MM-DD HH:mm:ss）。 */
export function formatTime(value?: string | null): string {
  if (!value) return "-";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** formatSize 文件大小展示。 */
export function formatSize(bytes: number): string {
  if (!bytes) return "-";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

/** parseMembers 解析事件聚合成员 JSON。 */
export function parseMembers(raw: string): string[] {
  if (!raw) return [];
  try {
    const arr = JSON.parse(raw);
    return Array.isArray(arr) ? arr : [];
  } catch {
    return [];
  }
}

/** parseJSONList 解析 JSON 数组文本（策略工具列表等），失败返回空数组。 */
export function parseJSONList(raw: string): string[] {
  if (!raw || !raw.trim()) return [];
  try {
    const arr = JSON.parse(raw);
    return Array.isArray(arr) ? arr.map(String) : [];
  } catch {
    return [];
  }
}

/** stageText 攻击链环节中文。 */
export function stageText(stage: string): string {
  const map: Record<string, string> = {
    initial_access: "初始访问",
    execution: "执行落地",
    persistence: "持久化",
    c2: "外联控制",
    impact: "影响",
  };
  return map[stage] || stage;
}

export type { EventIncident, IncidentStatus, TriggerMode };
