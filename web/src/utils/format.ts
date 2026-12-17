/**
 * 数据格式化相关工具函数
 */

/**
 * formatDateTime 选项
 */
export interface FormatDateTimeOptions {
  /**
   * 输出是否携带秒（默认 true，与 9 处历史实现中的 8 处一致）。
   * false 时输出 "YYYY-MM-DD HH:mm"（截断/取整到分钟）。
   */
  withSeconds?: boolean;
  /**
   * 是否解析为 Date 并按浏览器本地时区输出（默认 false）。
   *
   * - false（默认）：字符串原样转写（T→空格、去掉毫秒、截断），不做时区换算，
   *   显示的是后端返回的墙钟时间——与 6 处历史实现（告警/审计列表类页面）一致。
   * - true：解析为 Date 后按本地时区格式化——与审计详情、Agent 总览、仪表盘的
   *   历史实现一致（这几处会对带时区的时间做本地化换算）。
   */
  local?: boolean;
}

/**
 * 统一的时间格式化（收编前端 9 处各自重复实现的 formatDateTime）
 *
 * 输出 "YYYY-MM-DD HH:mm[:ss]"。
 * - 空值统一返回 "-"（历史 9 处中 8 处的风格；仪表盘原为 "—"，已对齐）。
 * - local 模式下解析失败时回退为原字符串转写并截断（与审计/总览面板历史回退一致）。
 *
 * @param value 后端返回的时间字符串（ISO 或 "YYYY-MM-DD HH:mm:ss"）
 * @param options 见 FormatDateTimeOptions
 *
 * @example
 * ```ts
 * formatDateTime("2026-12-17T10:30:45.123");          // "2026-12-17 10:30:45"
 * formatDateTime("2026-12-17T10:30:45Z");             // "2026-12-17 10:30:45"（原样转写）
 * formatDateTime("2026-12-17T10:30:45Z", { local: true }); // 按浏览器时区换算
 * formatDateTime("2026-12-17T10:30:45", { withSeconds: false }); // "2026-12-17 10:30"
 * formatDateTime();                                   // "-"
 * ```
 */
export function formatDateTime(value?: string, options?: FormatDateTimeOptions): string {
  if (!value) return "-";
  const withSeconds = options?.withSeconds !== false;

  if (options?.local) {
    // "2026-01-02 03:04:05" 形式补全为 ISO（部分环境 new Date 无法解析空格分隔）
    const normalized = value.includes("T") ? value : value.replace(" ", "T");
    const parsed = new Date(normalized);
    if (Number.isNaN(parsed.getTime())) {
      return value.replace("T", " ").slice(0, withSeconds ? 19 : 16);
    }
    const pad = (n: number) => String(n).padStart(2, "0");
    const date = `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())}`;
    const time = `${pad(parsed.getHours())}:${pad(parsed.getMinutes())}`;
    return withSeconds ? `${date} ${time}:${pad(parsed.getSeconds())}` : `${date} ${time}`;
  }

  const normalized = value.replace("T", " ").replace(/\.\d+/, "");
  return normalized.slice(0, withSeconds ? 19 : 16);
}

/**
 * 格式化增长率
 * 保留两位小数，去掉末尾的 0，取绝对值
 *
 * @param growthRate 增长率（小数形式，如 0.15 表示 15%）
 * @returns 格式化后的增长率字符串
 *
 * @example
 * ```ts
 * formatGrowthRate(0.1234);  // "12.34%"
 * formatGrowthRate(0.1000);  // "10%"
 * formatGrowthRate(0);       // "-"
 * formatGrowthRate(-0.05);   // "5%"（取绝对值）
 * ```
 */
export function formatGrowthRate(growthRate: number): string {
  if (growthRate === 0) {
    return "-";
  }

  const formattedRate = Math.abs(growthRate * 100)
    .toFixed(2)
    .replace(/\.?0+$/, "");

  return formattedRate + "%";
}

/**
 * 格式化文件大小
 * @param bytes 字节数
 * @param decimals 保留小数位数，默认 2
 * @returns 格式化后的文件大小字符串
 *
 * @example
 * ```ts
 * formatFileSize(1024);      // "1 KB"
 * formatFileSize(1048576);   // "1 MB"
 * formatFileSize(1234567);   // "1.18 MB"
 * ```
 */
export function formatFileSize(bytes: number, decimals: number = 2): string {
  if (bytes === 0) return "0 Bytes";

  const k = 1024;
  const sizes = ["Bytes", "KB", "MB", "GB", "TB", "PB"];
  const i = Math.floor(Math.log(bytes) / Math.log(k));

  return parseFloat((bytes / Math.pow(k, i)).toFixed(decimals)) + " " + sizes[i];
}

/**
 * 格式化二进制容量
 *
 * 与 formatFileSize 的区别：按 1024 进制并使用 KiB/MiB/GiB 单位，
 * 与主机监控页（服务器列表 / 服务器详情）的既有展示口径保持一致。
 *
 * @param bytes 字节数
 * @param decimals 保留小数位数，默认 1
 * @returns 格式化后的容量字符串
 *
 * @example
 * ```ts
 * formatBinarySize(0);                  // "0 B"
 * formatBinarySize(36.7 * 1024 ** 3);   // "36.7 GiB"
 * ```
 */
export function formatBinarySize(bytes: number, decimals: number = 1): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let index = 0;
  let current = bytes;
  while (current >= 1024 && index < units.length - 1) {
    current /= 1024;
    index += 1;
  }
  return `${current.toFixed(index === 0 ? 0 : decimals)} ${units[index]}`;
}

/**
 * 格式化速率（字节/秒）
 *
 * @param bytesPerSecond 每秒字节数
 * @returns 形如 "43.0 B/s"、"1.2 MiB/s" 的字符串
 */
export function formatByteRate(bytesPerSecond: number): string {
  return `${formatBinarySize(bytesPerSecond)}/s`;
}

/**
 * 格式化百分比
 *
 * @param value 百分比数值（0-100）
 * @param decimals 保留小数位数，默认 1
 * @returns 形如 "65.0%" 的字符串；非有限值返回 "-"
 */
export function formatPercent(value: number, decimals: number = 1): string {
  if (!Number.isFinite(value)) return "-";
  return `${value.toFixed(decimals)}%`;
}

/**
 * 格式化数字，添加千分位分隔符
 * @param num 数字
 * @returns 格式化后的字符串
 *
 * @example
 * ```ts
 * formatNumber(1234567);     // "1,234,567"
 * formatNumber(1234567.89);  // "1,234,567.89"
 * ```
 */
export function formatNumber(num: number): string {
  return num.toString().replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

/**
 * 格式化金额（人民币）
 * @param amount 金额
 * @param decimals 保留小数位数，默认 2
 * @returns 格式化后的金额字符串
 *
 * @example
 * ```ts
 * formatCurrency(1234567);      // "¥1,234,567.00"
 * formatCurrency(1234567.8);    // "¥1,234,567.80"
 * formatCurrency(1234567, 0);   // "¥1,234,567"
 * ```
 */
export function formatCurrency(amount: number, decimals: number = 2): string {
  const formatted = amount.toFixed(decimals).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  return "¥" + formatted;
}
