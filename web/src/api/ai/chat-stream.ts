/**
 * 终端 AI 助手的 SSE 消费工具：启动问答运行并逐条读取事件流。
 *
 * 与 src/utils/sse.ts 的区别：那是全局订阅式长连接；这里是「一次运行一条流」，
 * 需要先 POST 拿 runId，再以 Bearer 头打开 fetch 流逐行解析 data: 帧。
 */
import { AuthStorage } from "@/utils/auth";
import type { AiAnalysisReport, AiChatEvent } from "./types";

const BASE_URL = "/api/v1/ai";

/** 启动一次问答运行，返回运行 ID。 */
export async function startChatRun(payload: {
  kind: string;
  sessionId: number;
  mode: string;
  question: string;
}): Promise<string> {
  const token = AuthStorage.getAccessToken();
  const response = await fetch(`${import.meta.env.VITE_APP_BASE_API}${BASE_URL}/chat/runs`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${token}` },
    body: JSON.stringify(payload),
  });
  const body = await response.json();
  if (!response.ok || body.code !== "00000") {
    throw new Error(body.msg || "启动问答失败");
  }
  return body.data.runId as string;
}

/** 启动一次告警 AI 分析（告警中心的「AI 分析」入口），返回运行 ID。事件流复用 streamChatRun。 */
export async function startAlertAnalysis(alertId: number): Promise<string> {
  const token = AuthStorage.getAccessToken();
  const response = await fetch(`${import.meta.env.VITE_APP_BASE_API}${BASE_URL}/alert-analysis`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${token}` },
    body: JSON.stringify({ alertId }),
  });
  const body = await response.json();
  if (!response.ok || body.code !== "00000") {
    throw new Error(body.msg || "启动分析失败");
  }
  return body.data.runId as string;
}

/** 对一条告警的既有分析继续追问（带会话历史），返回运行 ID。 */
export async function startAlertFollowUp(alertId: number, question: string): Promise<string> {
  const token = AuthStorage.getAccessToken();
  const response = await fetch(
    `${import.meta.env.VITE_APP_BASE_API}${BASE_URL}/alert-analysis/followup`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json", Authorization: `Bearer ${token}` },
      body: JSON.stringify({ alertId, question }),
    }
  );
  const body = await response.json();
  if (!response.ok || body.code !== "00000") {
    throw new Error(body.msg || "启动追问失败");
  }
  return body.data.runId as string;
}

/** 查询某告警的历史分析报告（倒序；limit 默认取最近 1 条）。 */
export async function listAnalysisReports(alertId: number, limit = 1): Promise<AiAnalysisReport[]> {
  const token = AuthStorage.getAccessToken();
  const response = await fetch(
    `${import.meta.env.VITE_APP_BASE_API}${BASE_URL}/analysis-reports?alertId=${alertId}&limit=${limit}`,
    { headers: { Authorization: `Bearer ${token}` } }
  );
  const body = await response.json();
  if (!response.ok || body.code !== "00000") {
    throw new Error(body.msg || "查询分析报告失败");
  }
  return (body.data?.list ?? []) as AiAnalysisReport[];
}

/** 导出一个 AI 会话的历史为自包含单文件 HTML（触发浏览器下载）。 */
export async function exportChatSession(sessionKey: string): Promise<void> {
  const token = AuthStorage.getAccessToken();
  const response = await fetch(
    `${import.meta.env.VITE_APP_BASE_API}${BASE_URL}/chat/export?session=${encodeURIComponent(sessionKey)}`,
    { headers: { Authorization: `Bearer ${token}` } }
  );
  if (!response.ok) {
    let msg = "导出失败";
    try {
      const body = await response.json();
      if (body?.msg) msg = body.msg;
    } catch {
      // 非 JSON 错误体（如 404 文本）保持默认提示。
    }
    throw new Error(msg);
  }
  const blob = await response.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = `ai-session-${sessionKey.replace(/[^A-Za-z0-9_-]/g, "-")}.html`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

/** 回填审批决定。 */
export async function approveChatRun(runId: string, approved: boolean): Promise<void> {
  const token = AuthStorage.getAccessToken();
  await fetch(
    `${import.meta.env.VITE_APP_BASE_API}${BASE_URL}/chat/runs/${encodeURIComponent(runId)}/approval`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json", Authorization: `Bearer ${token}` },
      body: JSON.stringify({ approved }),
    }
  );
}

/** 取消运行。 */
export async function cancelChatRun(runId: string): Promise<void> {
  const token = AuthStorage.getAccessToken();
  await fetch(
    `${import.meta.env.VITE_APP_BASE_API}${BASE_URL}/chat/runs/${encodeURIComponent(runId)}/cancel`,
    { method: "POST", headers: { Authorization: `Bearer ${token}` } }
  );
}

/**
 * 读取一次运行的事件流；onEvent 按序回调，流结束（done/error/close）后 resolve。
 */
export async function streamChatRun(
  runId: string,
  onEvent: (event: AiChatEvent) => void,
  signal?: AbortSignal
): Promise<void> {
  const token = AuthStorage.getAccessToken();
  const response = await fetch(
    `${import.meta.env.VITE_APP_BASE_API}${BASE_URL}/chat/runs/${encodeURIComponent(runId)}/stream`,
    { headers: { Authorization: `Bearer ${token}`, Accept: "text/event-stream" }, signal }
  );
  if (!response.ok || !response.body) {
    throw new Error("事件流连接失败");
  }
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let index;
    while ((index = buffer.indexOf("\n\n")) >= 0) {
      const frame = buffer.slice(0, index);
      buffer = buffer.slice(index + 2);
      for (const line of frame.split("\n")) {
        if (!line.startsWith("data:")) continue;
        const payload = line.slice(5).trim();
        if (!payload || payload === "{}") continue;
        try {
          onEvent(JSON.parse(payload) as AiChatEvent);
        } catch {
          // 非 JSON 帧忽略（如 ping 注释帧不会带 data: 前缀）。
        }
      }
    }
  }
}
