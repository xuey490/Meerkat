import { describe, expect, it } from "vitest";

import {
  formatBinarySize,
  formatByteRate,
  formatCurrency,
  formatDateTime,
  formatFileSize,
  formatGrowthRate,
  formatNumber,
  formatPercent,
} from "@/utils/format";

describe("formatGrowthRate", () => {
  it("保留两位小数并去掉末尾 0", () => {
    expect(formatGrowthRate(0.1234)).toBe("12.34%");
    expect(formatGrowthRate(0.1)).toBe("10%");
  });

  it("0 返回占位符 -", () => {
    expect(formatGrowthRate(0)).toBe("-");
  });

  it("负数取绝对值", () => {
    expect(formatGrowthRate(-0.05)).toBe("5%");
  });
});

describe("formatFileSize", () => {
  it("0 返回 0 Bytes", () => {
    expect(formatFileSize(0)).toBe("0 Bytes");
  });

  it("按 1024 换算单位", () => {
    expect(formatFileSize(1048576)).toBe("1 MB");
    expect(formatFileSize(1234567)).toBe("1.18 MB");
  });
});

describe("formatBinarySize", () => {
  it("非正数返回 0 B", () => {
    expect(formatBinarySize(0)).toBe("0 B");
    expect(formatBinarySize(-5)).toBe("0 B");
  });

  it("按 KiB/MiB/GiB 进制换算", () => {
    expect(formatBinarySize(36.7 * 1024 ** 3)).toBe("36.7 GiB");
    expect(formatBinarySize(1024)).toBe("1.0 KiB");
  });
});

describe("formatByteRate / formatPercent", () => {
  it("速率 = 容量 + /s", () => {
    expect(formatByteRate(1024)).toBe("1.0 KiB/s");
  });

  it("百分比保留一位小数，非有限值返回 -", () => {
    expect(formatPercent(65)).toBe("65.0%");
    expect(formatPercent(NaN)).toBe("-");
  });
});

describe("formatNumber / formatCurrency", () => {
  it("千分位分隔", () => {
    expect(formatNumber(1234567)).toBe("1,234,567");
  });

  it("金额带货币符号与两位小数", () => {
    expect(formatCurrency(1234567.8)).toBe("¥1,234,567.80");
  });
});

describe("formatDateTime（P2-3 统一实现）", () => {
  describe("默认：字符串原样转写（不做时区换算，带秒）", () => {
    it("空值返回 -", () => {
      expect(formatDateTime(undefined)).toBe("-");
      expect(formatDateTime("")).toBe("-");
    });

    it("ISO 带毫秒：T 转空格、去毫秒、截断到秒", () => {
      expect(formatDateTime("2026-12-17T10:30:45.123")).toBe("2026-12-17 10:30:45");
    });

    it("带时区后缀的 ISO 原样转写墙钟时间", () => {
      expect(formatDateTime("2026-12-17T10:30:45Z")).toBe("2026-12-17 10:30:45");
      expect(formatDateTime("2026-12-17T10:30:45+08:00")).toBe("2026-12-17 10:30:45");
    });

    it("空格分隔的输入同样处理", () => {
      expect(formatDateTime("2026-12-17 10:30:45")).toBe("2026-12-17 10:30:45");
    });

    it("非法字符串原样返回（不抛错）", () => {
      expect(formatDateTime("not-a-date")).toBe("not-a-date");
    });

    it("withSeconds: false 截断到分钟", () => {
      expect(formatDateTime("2026-12-17T10:30:45.123", { withSeconds: false })).toBe(
        "2026-12-17 10:30"
      );
    });
  });

  describe("local: true（解析为本地时区，审计/总览面板口径）", () => {
    it("无时区 ISO 按本地时间解析后原样回显", () => {
      // 无时区标记的 ISO 按本地时区解析，格式化回同一墙钟时间（与时区设置无关）
      expect(formatDateTime("2026-12-17T10:30:45", { local: true })).toBe("2026-12-17 10:30:45");
    });

    it("带 Z 后缀按本地时区换算", () => {
      const expected = (() => {
        const d = new Date("2026-12-17T10:30:45Z");
        const pad = (n: number) => String(n).padStart(2, "0");
        return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
      })();
      expect(formatDateTime("2026-12-17T10:30:45Z", { local: true })).toBe(expected);
    });

    it("空格分隔输入自动补全 T 后解析（与审计页历史实现一致）", () => {
      expect(formatDateTime("2026-12-17 10:30:45", { local: true })).toBe("2026-12-17 10:30:45");
    });

    it("解析失败回退为原字符串转写截断", () => {
      expect(formatDateTime("bad-value", { local: true })).toBe("bad-value");
      expect(formatDateTime("bad-value-tt", { local: true, withSeconds: false })).toBe(
        "bad-value-tt"
      );
    });

    it("local + withSeconds: false 输出到分钟（仪表盘口径）", () => {
      expect(formatDateTime("2026-12-17T10:30:45", { local: true, withSeconds: false })).toBe(
        "2026-12-17 10:30"
      );
    });
  });
});
