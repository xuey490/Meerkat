import type { BatchOS } from "@/api/batch/types";

/** 系统展示名 */
export function osLabel(os: string): string {
  return os === "windows" ? "Windows" : "Linux";
}

/** 系统标签颜色 */
export function osTagType(os: string): "primary" | "warning" {
  return os === "windows" ? "warning" : "primary";
}

/** 通道展示名 */
export function channelLabel(channel: string): string {
  return channel === "ssh" ? "SSH" : "Agent 本机";
}

/** 通道标签颜色 */
export function channelTagType(channel: string): "success" | "info" {
  return channel === "ssh" ? "success" : "info";
}

/** 任务状态展示名 */
export function taskStatusLabel(status: string): string {
  switch (status) {
    case "running":
      return "执行中";
    case "success":
      return "全部成功";
    case "partial":
      return "部分成功";
    case "failed":
      return "全部失败";
    default:
      return status || "-";
  }
}

/** 任务状态标签颜色 */
export function taskStatusTagType(status: string): "success" | "warning" | "danger" | "info" {
  switch (status) {
    case "running":
      return "info";
    case "success":
      return "success";
    case "partial":
      return "warning";
    case "failed":
      return "danger";
    default:
      return "info";
  }
}

/** 单项结果状态展示名 */
export function itemStatusLabel(status: string): string {
  switch (status) {
    case "success":
      return "成功";
    case "failed":
      return "失败";
    case "timeout":
      return "超时";
    default:
      return status || "-";
  }
}

/** 单项结果状态标签颜色 */
export function itemStatusTagType(status: string): "success" | "danger" | "warning" {
  switch (status) {
    case "success":
      return "success";
    case "timeout":
      return "warning";
    default:
      return "danger";
  }
}

/** 脚本类型展示名 */
export function scriptTypeLabel(os: string, scriptType: string): string {
  if (scriptType === "python") return "Python";
  return os === "windows" ? "PowerShell" : "Shell";
}

/** 脚本类型标签颜色 */
export function scriptTypeTagType(scriptType: string): "primary" | "success" {
  return scriptType === "python" ? "success" : "primary";
}

/** 目标系统对应的默认上传目录 */
export function defaultTargetDir(os: BatchOS): string {
  return os === "windows" ? "C:\\meerkat\\upload" : "/opt/meerkat/upload";
}

/** 格式化时间为本地字符串 */
export function formatTime(value?: string | null): string {
  if (!value) return "-";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

/** 格式化耗时（毫秒） */
export function formatDuration(ms: number): string {
  if (!ms || ms < 0) return "0ms";
  if (ms < 1000) return `${ms}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(2)}s`;
  const minutes = Math.floor(ms / 60_000);
  const seconds = ((ms % 60_000) / 1000).toFixed(0);
  return `${minutes}m${seconds}s`;
}

/** 格式化字节数 */
export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let value = bytes;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index += 1;
  }
  return `${value.toFixed(index === 0 ? 0 : 2)} ${units[index]}`;
}

/** 脚本示例 */
export function scriptSample(os: BatchOS, scriptType: string): string {
  if (scriptType === "python") {
    return `import platform\nimport os\n\nprint("hello from", platform.node())\nprint("python", platform.python_version())`;
  }
  if (os === "windows") {
    return `Write-Output "Hello from $env:COMPUTERNAME"\nGet-Date -Format "yyyy-MM-dd HH:mm:ss"\n$PSVersionTable.PSVersion.ToString()`;
  }
  return `#!/bin/bash\necho "Hello from $(hostname)"\nuname -a\nuptime`;
}
