import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import {
  clearLocalErrorBuffer,
  getLocalErrorBuffer,
  reportError,
  setupErrorReport,
  setupGlobalErrorReporting,
} from "@/utils/errorReport";

const consoleErrorSpy = vi.spyOn(console, "error").mockImplementation(() => {});

beforeEach(() => {
  clearLocalErrorBuffer();
  delete (window as { __monitorReport?: unknown }).__monitorReport;
  setupErrorReport();
});

afterEach(() => {
  vi.unstubAllGlobals();
  consoleErrorSpy.mockClear();
});

describe("reportError 本地收集", () => {
  it("写入 console 与本地缓冲（含 time/page 补全）", () => {
    reportError({ type: "vue-error", message: "boom" });
    expect(consoleErrorSpy).toHaveBeenCalled();
    const buffer = getLocalErrorBuffer();
    expect(buffer).toHaveLength(1);
    expect(buffer[0]).toMatchObject({ type: "vue-error", message: "boom" });
    expect(typeof buffer[0].time).toBe("number");
    expect(buffer[0].page).toContain("http");
  });

  it("缓冲超过 50 条丢弃最旧（环形）", () => {
    for (let i = 0; i < 55; i++) {
      reportError({ type: "unhandledrejection", message: `e-${i}` });
    }
    const buffer = getLocalErrorBuffer();
    expect(buffer).toHaveLength(50);
    expect(buffer[0].message).toBe("e-5");
    expect(buffer[49].message).toBe("e-54");
  });

  it("默认无上报通道：不发起 fetch", () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null));
    vi.stubGlobal("fetch", fetchMock);
    reportError({ type: "vue-error", message: "local-only" });
    expect(fetchMock).not.toHaveBeenCalled();
  });
});

describe("上报分发优先级", () => {
  it("window.__monitorReport 优先接管", () => {
    const hook = vi.fn();
    window.__monitorReport = hook;
    const fetchMock = vi.fn().mockResolvedValue(new Response(null));
    vi.stubGlobal("fetch", fetchMock);
    reportError({ type: "vue-error", message: "via-hook", info: "setup" });
    expect(hook).toHaveBeenCalledWith(
      expect.objectContaining({ type: "vue-error", message: "via-hook", info: "setup" })
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("setupErrorReport 注入的 reporter 次优先", () => {
    const reporter = vi.fn();
    setupErrorReport({ reporter });
    const fetchMock = vi.fn().mockResolvedValue(new Response(null));
    vi.stubGlobal("fetch", fetchMock);
    reportError({ type: "unhandledrejection", message: "via-reporter" });
    expect(reporter).toHaveBeenCalledWith(expect.objectContaining({ message: "via-reporter" }));
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("仅配置 endpoint 时经 fetch POST 上报", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null));
    vi.stubGlobal("fetch", fetchMock);
    setupErrorReport({ endpoint: "https://ops.example.com/report" });
    reportError({ type: "vue-error", message: "remote" });
    await Promise.resolve();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("https://ops.example.com/report");
    expect(init).toMatchObject({ method: "POST", keepalive: true });
    expect(JSON.parse((init as RequestInit).body as string)).toMatchObject({ message: "remote" });
  });
});

describe("setupGlobalErrorReporting", () => {
  const errorHandlerPlaceholder = vi.fn();
  const app = { config: { errorHandler: errorHandlerPlaceholder } };

  beforeAll(() => {
    setupGlobalErrorReporting(app);
  });

  it("注册 errorHandler（替换占位实现）且重复 setup 幂等", () => {
    const installedHandler = app.config.errorHandler;
    expect(installedHandler).not.toBe(errorHandlerPlaceholder);
    setupGlobalErrorReporting(app);
    expect(app.config.errorHandler).toBe(installedHandler);
  });

  it("app.config.errorHandler 捕获组件错误并记录来源", () => {
    const err = new TypeError("render failed");
    (app.config.errorHandler as (err: unknown, inst: unknown, info: string) => void)(
      err,
      { $options: { name: "OverviewPanel" } },
      "render function"
    );

    expect(consoleErrorSpy).toHaveBeenCalled();
    const hit = getLocalErrorBuffer().find((p) => p.message === "render failed");
    expect(hit).toMatchObject({ type: "vue-error", info: "render function" });
    expect(hit?.extra).toEqual({ component: "OverviewPanel" });
  });

  it("unhandledrejection 事件接入同一收集管道", () => {
    // happy-dom 未实现 PromiseRejectionEvent，用携带 reason 的 Event 等价触发
    class FakeRejectionEvent extends Event {
      promise: unknown;
      reason: unknown;
      constructor(init: { promise: unknown; reason: unknown }) {
        super("unhandledrejection");
        this.promise = init.promise;
        this.reason = init.reason;
      }
    }
    window.dispatchEvent(
      new FakeRejectionEvent({ promise: Promise.resolve(), reason: new Error("async boom") })
    );

    const hit = getLocalErrorBuffer().find((p) => p.type === "unhandledrejection");
    expect(hit?.message).toBe("async boom");
    expect(hit?.stack).toContain("async boom");
  });
});
