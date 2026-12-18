/**
 * 前端错误收集与上报（P2-5）
 *
 * 设计：
 * - 默认仅本地：console.error 输出 + 内存环形缓冲（便于排查时导出）。
 * - 远端上报零依赖：不引入第三方 SDK。接入方式二选一：
 *   1. `setupErrorReport({ endpoint })` 指定接收地址（POST JSON，fetch keepalive，失败静默）；
 *   2. 运行时注入 `window.__monitorReport = (payload) => {...}`（优先级最高，
 *      便于在不动前端代码的情况下由外嵌脚本/监控平台接管上报）。
 * - 覆盖两类入口：Vue `app.config.errorHandler` 与 `window.unhandledrejection`。
 */

import type { App, ComponentPublicInstance } from "vue";

export type ErrorReportType = "vue-error" | "unhandledrejection";

export interface ErrorReportPayload {
  /** 错误来源 */
  type: ErrorReportType;
  /** 错误消息（unhandledrejection 的 reason 非 Error 时为其字符串化结果） */
  message: string;
  /** 错误堆栈（如有） */
  stack?: string;
  /** Vue 错误来源信息（如 "setup"、"render function"） */
  info?: string;
  /** 附加上下文（如组件名） */
  extra?: Record<string, unknown>;
  /** 发生时间（毫秒时间戳） */
  time: number;
  /** 发生时的页面地址 */
  page: string;
}

type ErrorReporter = (payload: ErrorReportPayload) => void;

declare global {
  interface Window {
    /**
     * 预留：运行时可注入的自定义上报函数（由外部脚本/监控平台接管，优先于 endpoint）。
     */
    __monitorReport?: ErrorReporter;
  }
}

/** 本地缓冲上限，超出后丢弃最旧的（仅用于排查导出，非可靠存储） */
const MAX_BUFFER_SIZE = 50;

const localBuffer: ErrorReportPayload[] = [];

/** 远端上报地址（空 = 不上报） */
let remoteEndpoint = "";

/** 代码内注入的上报器（setupErrorReport 的 reporter 选项） */
let injectedReporter: ErrorReporter | null = null;

/** 是否已安装全局监听（防重复 setup） */
let installed = false;

export interface ErrorReportOptions {
  /** 远端上报地址；提供后错误会以 POST JSON（keepalive，尽力而为）发送 */
  endpoint?: string;
  /** 代码内自定义上报器（优先级低于 window.__monitorReport） */
  reporter?: ErrorReporter;
}

/**
 * 配置上报通道。不传参（或传空对象）即重置为仅本地收集。
 */
export function setupErrorReport(options: ErrorReportOptions = {}): void {
  remoteEndpoint = options.endpoint ?? "";
  injectedReporter = options.reporter ?? null;
}

/**
 * 记录并分发一条错误。
 * 本地：console.error + 环形缓冲；远端：按优先级分发（__monitorReport > reporter > endpoint）。
 */
export function reportError(
  payload: Omit<ErrorReportPayload, "time" | "page"> &
    Partial<Pick<ErrorReportPayload, "time" | "page">>
): void {
  const full: ErrorReportPayload = {
    ...payload,
    time: payload.time ?? Date.now(),
    page: payload.page ?? (typeof location !== "undefined" ? location.href : ""),
  };

  // 本地：console + 环形缓冲
  console.error(`[errorReport][${full.type}]`, full.message, full.stack ?? "", full.info ?? "");
  localBuffer.push(full);
  if (localBuffer.length > MAX_BUFFER_SIZE) {
    localBuffer.shift();
  }

  // 远端：__monitorReport > 注入 reporter > endpoint
  try {
    if (typeof window !== "undefined" && typeof window.__monitorReport === "function") {
      window.__monitorReport(full);
      return;
    }
    if (injectedReporter) {
      injectedReporter(full);
      return;
    }
    if (remoteEndpoint) {
      // 尽力而为：上报失败绝不影响业务，也不递归触发错误收集
      void fetch(remoteEndpoint, {
        method: "POST",
        headers: { "Content-Type": "application/json;charset=utf-8" },
        body: JSON.stringify(full),
        keepalive: true,
      }).catch(() => {});
    }
  } catch {
    // 上报通道自身的异常直接吞掉
  }
}

/** 读取本地错误缓冲（只读视图） */
export function getLocalErrorBuffer(): readonly ErrorReportPayload[] {
  return localBuffer;
}

/** 清空本地错误缓冲 */
export function clearLocalErrorBuffer(): void {
  localBuffer.length = 0;
}

/**
 * 安装全局错误收集：Vue errorHandler + window unhandledrejection。
 * 在 main.ts 的 createApp 之后、mount 之前调用。
 */
export function setupGlobalErrorReporting(app: App): void {
  if (installed) return;
  installed = true;

  // Vue 渲染/生命周期/监听器内的同步与异步错误
  app.config.errorHandler = (
    err: unknown,
    instance: ComponentPublicInstance | null,
    info: string
  ) => {
    const component = instance?.$options?.name;
    reportError({
      type: "vue-error",
      message: err instanceof Error ? err.message : String(err),
      stack: err instanceof Error ? err.stack : undefined,
      info,
      extra: component ? { component } : undefined,
    });
  };

  // 未被 catch 的 Promise 拒绝
  window.addEventListener("unhandledrejection", (event: PromiseRejectionEvent) => {
    const reason = event.reason;
    reportError({
      type: "unhandledrejection",
      message: reason instanceof Error ? reason.message : String(reason ?? "unknown rejection"),
      stack: reason instanceof Error ? reason.stack : undefined,
    });
  });
}
