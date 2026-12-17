<!--
  服务器详情 - 监控图表

  只展示 Linux 与 Windows **两端都由出厂 Telegraf 配置采集**的指标（详见 MEASUREMENTS 注释）：
  CPU 使用率、内存使用率 / 使用量、磁盘使用率 / 使用量、磁盘吞吐量、磁盘 IOPS、
  网络带宽、网络连接数。系统负载（Windows 恒为 0）、进程数（插件仅支持非 Windows）
  与 Windows 专属的 win_* 口径一律不作为图表面板。

  数据来自 GET /monitor/agents/:id/metrics，全部由服务端聚合后再返回：
  - 计数类指标（net / diskio）用 aggregate=rate，服务端 derivative 出每秒速率；
  - 其余指标用 aggregate=mean，按「窗口」降采样。
  这样 24 小时区间也只有千级数据点，浏览器不再承担降采样与求速率的职责。
-->
<template>
  <div class="charts">
    <el-card shadow="never" class="charts__toolbar">
      <div class="toolbar">
        <div class="toolbar__filters">
          <span class="toolbar__label">区间</span>
          <el-select v-model="range" size="small" class="toolbar__select">
            <el-option
              v-for="item in RANGE_OPTIONS"
              :key="item.value"
              :label="item.label"
              :value="item.value"
            />
          </el-select>
          <span class="toolbar__label">窗口</span>
          <el-select v-model="metricWindow" size="small" class="toolbar__select">
            <el-option
              v-for="item in WINDOW_OPTIONS"
              :key="item.value"
              :label="item.label"
              :value="item.value"
            />
          </el-select>
        </div>
        <div class="toolbar__actions">
          <el-tag size="small" type="info" effect="plain">
            {{ rangeLabel }} / {{ windowLabel }} 聚合
          </el-tag>
          <el-button size="small" :loading="loading" @click="loadMetrics()">刷新</el-button>
        </div>
      </div>
    </el-card>

    <el-row :gutter="12">
      <el-col
        v-for="chart in visibleCharts"
        :key="chart.key"
        :xs="24"
        :sm="12"
        :lg="6"
        class="charts__cell"
      >
        <el-card shadow="never" class="chart-card">
          <template #header>
            <div class="chart-card__header">
              <span class="chart-card__title">{{ chart.title }}</span>
              <el-tag size="small" type="info" effect="plain">{{ chart.badge }}</el-tag>
            </div>
          </template>
          <ECharts v-if="chart.hasData" :options="chart.option" height="220px" />
          <div v-else class="chart-card__empty">
            <el-empty description="暂无数据" :image-size="52" />
          </div>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import MonitorAPI, { type MetricPoint, type MonitorAgent } from "@/api/monitor";
import ECharts from "@/components/ECharts/index.vue";
import { formatBinarySize, formatByteRate } from "@/utils/format";
import { getCssVar } from "@/utils/theme";

defineOptions({ name: "AgentChartsPanel" });

const props = defineProps<{
  /** 服务器资产 */
  agent: MonitorAgent;
}>();

/** 区间预设：切换区间时同步推荐窗口，避免「24 小时 × 30 秒」拉出几万个点。 */
const RANGE_OPTIONS = [
  { label: "最近 30 分钟", value: "-30m", window: "1m" },
  { label: "最近 1 小时", value: "-1h", window: "1m" },
  { label: "最近 6 小时", value: "-6h", window: "5m" },
  { label: "最近 24 小时", value: "-24h", window: "10m" },
];

/** 聚合窗口候选（Flux duration）。 */
const WINDOW_OPTIONS = [
  { label: "30 秒", value: "30s" },
  { label: "1 分钟", value: "1m" },
  { label: "5 分钟", value: "5m" },
  { label: "10 分钟", value: "10m" },
  { label: "30 分钟", value: "30m" },
  { label: "1 小时", value: "1h" },
];

/**
 * 需要查询的 measurement：**只保留 Linux 与 Windows 两端都由出厂配置采集的**。
 *
 * 依据（Telegraf 1.40 配置与实测）：
 *   - cpu   ：两端均启用 inputs.cpu（Windows 侧同样由性能计数器出 usage_* + cpu-total）；
 *   - mem   ：两端均启用 inputs.mem（Windows 也有 used/used_percent/total）；
 *   - disk  ：两端均启用 inputs.disk（Windows 盘符作为 path/device 标签）；
 *   - diskio：两端均启用 inputs.diskio；
 *   - net   ：两端均启用 inputs.net（累计计数器）；
 *   - netstat：两端均启用 inputs.netstat（已实测 Windows 出 tcp_ 与 udp_ 前缀字段）。
 *
 * 被排除的指标：system.load*（Windows 恒为 0）、processes（插件注释明示 ONLY
 * non-Windows，Windows 实测无输出）。win_cpu/win_memory 与 cpu/mem 语义重复，不再单独查询。
 */
const MEASUREMENTS = ["cpu", "mem", "disk", "diskio", "net", "netstat"];

/** 字段白名单：只取图表真正用到的字段，缩小传输与解析开销。 */
const FIELD_FILTERS: Record<string, string> = {
  cpu: "usage_user,usage_system,usage_idle",
  mem: "used,used_percent,total",
  disk: "used,used_percent,total",
  diskio: "read_bytes,write_bytes,reads,writes",
  net: "bytes_sent,bytes_recv",
};

/** 计数类指标：必须走服务端 rate 聚合，直接画累计值没有意义。 */
const RATE_MEASUREMENTS = new Set(["net", "diskio"]);

/** 单序列点数上限：24 小时 / 30 秒窗口约 2880 点，留出余量。 */
const METRIC_LIMIT = 20000;

/** 多分区/多网卡图表最多展示的序列数。 */
const MAX_SERIES = 5;

/** 图表模型：标题、角标、ECharts 配置与是否有数据。 */
interface ChartModel {
  key: string;
  title: string;
  badge: string;
  option: EChartsCoreOption;
  hasData: boolean;
}

const loading = ref(false);
const range = ref("-30m");
const metricWindow = ref("1m");
const metrics = ref<Record<string, MetricPoint[]>>({});
let busy = false;
let syncingWindow = false;

/** rangeLabel 返回当前区间的展示文案。 */
const rangeLabel = computed(
  () => RANGE_OPTIONS.find((item) => item.value === range.value)?.label ?? range.value
);

/** windowLabel 返回当前窗口的展示文案。 */
const windowLabel = computed(
  () =>
    WINDOW_OPTIONS.find((item) => item.value === metricWindow.value)?.label ?? metricWindow.value
);

/** colorWithAlpha 给颜色叠加透明度，用于面积渐变。 */
function colorWithAlpha(color: string, alpha: number): string {
  const value = color.trim();
  if (value.startsWith("#")) {
    const hex =
      value.length === 4
        ? `#${value[1]}${value[1]}${value[2]}${value[2]}${value[3]}${value[3]}`
        : value;
    const rgb = Number.parseInt(hex.slice(1), 16);
    return `rgba(${(rgb >> 16) & 255}, ${(rgb >> 8) & 255}, ${rgb & 255}, ${alpha})`;
  }
  const match = value.match(/rgba?\(([^)]+)\)/i);
  if (match) {
    const [r, g, b] = match[1].split(",").map((item) => Number(item.trim()));
    return `rgba(${r}, ${g}, ${b}, ${alpha})`;
  }
  return value;
}

/** paletteColor 返回第 index 条曲线的配色。 */
function paletteColor(index: number): string {
  const palette = [
    getCssVar("--el-color-primary", "#409eff"),
    getCssVar("--el-color-success", "#67c23a"),
    getCssVar("--el-color-warning", "#e6a23c"),
    getCssVar("--el-color-danger", "#f56c6c"),
    getCssVar("--el-color-info", "#909399"),
  ];
  return palette[index % palette.length];
}

/** numberOrNaN 把接口返回的字符串/数字统一转为数字。 */
function numberOrNaN(value: unknown): number {
  if (typeof value === "number") return Number.isFinite(value) ? value : NaN;
  if (typeof value === "string" && value.length) {
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : NaN;
  }
  return NaN;
}

/** normalizeField 抹平字段名的空格与斜杠差异（Windows 性能计数器字段带空格）。 */
function normalizeField(field: string): string {
  return field.replace(/[\s/]+/g, "_");
}

/**
 * fieldSeries 取某字段的时间序列。
 *
 * 同一时间点若存在多条序列（分核 / 多分区）则求和，符合「总量」语义。
 *
 * 参数 Parameters:
 *   - points (MetricPoint[]): 该 measurement 的数据点。
 *   - field (string): 字段名。
 *   - match ((point: MetricPoint) => boolean)?: 额外的标签筛选，如只取 cpu-total。
 *
 * 返回 Returns:
 *   - series (Record<number, number>): 时间戳（毫秒）→ 数值。
 */
function fieldSeries(
  points: MetricPoint[],
  field: string,
  match?: (point: MetricPoint) => boolean
): Record<number, number> {
  const result: Record<number, number> = {};
  const wanted = normalizeField(field);
  points.forEach((point) => {
    if (normalizeField(point.field) !== wanted) return;
    if (match && !match(point)) return;
    const value = numberOrNaN(point.value);
    if (!Number.isFinite(value)) return;
    const ts = new Date(point.time).getTime();
    if (!Number.isFinite(ts)) return;
    result[ts] = (result[ts] ?? 0) + value;
  });
  return result;
}

/**
 * fieldSeriesMean 取某字段的时间序列，同一时间点有多条序列时取平均。
 *
 * CPU 使用率必须用平均：percpu=true 时每个核心一条序列，求和会得到「核数倍」的使用率。
 *
 * 参数 Parameters:
 *   - points (MetricPoint[]): 该 measurement 的数据点。
 *   - field (string): 字段名。
 *   - match ((point: MetricPoint) => boolean)?: 额外的标签筛选，如只取 cpu-total。
 *
 * 返回 Returns:
 *   - series (Record<number, number>): 时间戳（毫秒）→ 数值。
 */
function fieldSeriesMean(
  points: MetricPoint[],
  field: string,
  match?: (point: MetricPoint) => boolean
): Record<number, number> {
  const sums: Record<number, number> = {};
  const counts: Record<number, number> = {};
  const wanted = normalizeField(field);
  points.forEach((point) => {
    if (normalizeField(point.field) !== wanted) return;
    if (match && !match(point)) return;
    const value = numberOrNaN(point.value);
    if (!Number.isFinite(value)) return;
    const ts = new Date(point.time).getTime();
    if (!Number.isFinite(ts)) return;
    sums[ts] = (sums[ts] ?? 0) + value;
    counts[ts] = (counts[ts] ?? 0) + 1;
  });
  const result: Record<number, number> = {};
  Object.keys(sums).forEach((key) => {
    const ts = Number(key);
    result[ts] = sums[ts] / counts[ts];
  });
  return result;
}

/**
 * tagFieldSeries 按标签分组取某字段的时间序列。
 *
 * 参数 Parameters:
 *   - points (MetricPoint[]): 数据点。
 *   - field (string): 字段名。
 *   - tagKey (string): 分组标签，如 path / name / interface。
 *
 * 返回 Returns:
 *   - series (Record<string, Record<number, number>>): 标签取值 → 时间序列。
 */
function tagFieldSeries(
  points: MetricPoint[],
  field: string,
  tagKey: string
): Record<string, Record<number, number>> {
  const result: Record<string, Record<number, number>> = {};
  const wanted = normalizeField(field);
  points.forEach((point) => {
    if (normalizeField(point.field) !== wanted) return;
    const value = numberOrNaN(point.value);
    if (!Number.isFinite(value)) return;
    const ts = new Date(point.time).getTime();
    if (!Number.isFinite(ts)) return;
    const tag = String(point.tags?.[tagKey] ?? "-");
    if (!result[tag]) result[tag] = {};
    result[tag][ts] = (result[tag][ts] ?? 0) + value;
  });
  return result;
}

/**
 * prefixedSeries 把「指定前缀的全部字段」按时间点求和成一条序列。
 *
 * 用于 netstat：TCP 连接数按状态散落在 tcp_established / tcp_listen / ... 字段里。
 */
function prefixedSeries(points: MetricPoint[], prefix: string): Record<number, number> {
  const result: Record<number, number> = {};
  points.forEach((point) => {
    if (!point.field.startsWith(prefix)) return;
    const value = numberOrNaN(point.value);
    if (!Number.isFinite(value)) return;
    const ts = new Date(point.time).getTime();
    if (!Number.isFinite(ts)) return;
    result[ts] = (result[ts] ?? 0) + value;
  });
  return result;
}

/** mergeTimes 汇总多条序列的时间点（升序去重）。 */
function mergeTimes(...maps: Record<number, number>[]): number[] {
  const set = new Set<number>();
  maps.forEach((map) => Object.keys(map).forEach((ts) => set.add(Number(ts))));
  return [...set].sort((left, right) => left - right);
}

/** toPoints 把时间序列摊平成与时间轴对齐的数组，缺失点补 null。 */
function toPoints(times: number[], source: Record<number, number>): (number | null)[] {
  return times.map((ts) => (typeof source[ts] === "number" ? source[ts] : null));
}

/** formatTimeLabel 时间点转 HH:mm 轴标签。 */
function formatTimeLabel(ts: number): string {
  const date = new Date(ts);
  const pad = (value: number) => value.toString().padStart(2, "0");
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** topTags 按最新值倒序取前 N 个标签（多分区/多网卡时避免图例挤满）。 */
function topTags(grouped: Record<string, Record<number, number>>, limit = MAX_SERIES): string[] {
  return Object.entries(grouped)
    .map(([tag, series]) => {
      const times = Object.keys(series).map(Number);
      const latest = times.length ? series[Math.max(...times)] : 0;
      return { tag, latest };
    })
    .sort((left, right) => right.latest - left.latest)
    .slice(0, limit)
    .map((item) => item.tag);
}

/** lineOption 组装折线图配置（ECharts 按需引入，只需要 grid/tooltip/legend）。 */
function lineOption(config: {
  labels: string[];
  series: Array<{ name: string; data: (number | null)[]; color: string; area?: boolean }>;
  valueFormatter?: (value: number) => string;
}): EChartsCoreOption {
  const textSecondary = getCssVar("--el-text-color-secondary", "#909399");
  const borderLighter = getCssVar("--el-border-color-lighter", "#ebeef5");
  return {
    tooltip: {
      trigger: "axis",
      borderWidth: 0,
      padding: [8, 12],
      valueFormatter: (value: unknown) =>
        typeof value === "number" && config.valueFormatter ? config.valueFormatter(value) : value,
      extraCssText: "box-shadow: var(--el-box-shadow-light); border-radius: 6px;",
    },
    legend: {
      data: config.series.map((item) => item.name),
      bottom: 0,
      textStyle: { fontSize: 11, color: textSecondary },
      itemWidth: 10,
      itemHeight: 8,
      itemGap: 14,
    },
    grid: { left: "2%", right: "4%", bottom: "18%", top: "8%", containLabel: true },
    xAxis: {
      type: "category",
      boundaryGap: false,
      data: config.labels,
      axisTick: { show: false },
      axisLine: { lineStyle: { color: colorWithAlpha(borderLighter, 0.82) } },
      axisLabel: { fontSize: 10, color: textSecondary, hideOverlap: true },
      splitLine: { show: false },
    },
    yAxis: {
      type: "value",
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: {
        lineStyle: { type: "dashed", color: colorWithAlpha(borderLighter, 0.72), width: 1 },
      },
      axisLabel: {
        fontSize: 10,
        color: textSecondary,
        formatter: (value: number) =>
          config.valueFormatter ? config.valueFormatter(value) : String(value),
      },
    },
    series: config.series.map((item) => ({
      name: item.name,
      type: "line",
      data: item.data,
      smooth: true,
      symbol: "circle",
      symbolSize: 5,
      showSymbol: false,
      connectNulls: true,
      lineStyle: { color: item.color, width: 2 },
      itemStyle: { color: item.color },
      areaStyle: item.area
        ? {
            color: {
              type: "linear",
              x: 0,
              y: 0,
              x2: 0,
              y2: 1,
              colorStops: [
                { offset: 0, color: colorWithAlpha(item.color, 0.18) },
                { offset: 0.6, color: colorWithAlpha(item.color, 0.06) },
                { offset: 1, color: colorWithAlpha(item.color, 0.01) },
              ],
            },
          }
        : undefined,
    })),
  };
}

/** formatPercentValue 百分比轴/提示格式化。 */
function formatPercentValue(value: number): string {
  return `${value.toFixed(value >= 10 ? 0 : 1)}%`;
}

/** formatCountValue 计数轴/提示格式化。 */
function formatCountValue(value: number): string {
  return value >= 100 ? value.toFixed(0) : value.toFixed(2);
}

/**
 * cpuSeries 取 CPU 使用率的用户态与内核态两条序列。
 *
 * 只用 cpu 测量项：Linux 与 Windows 的出厂配置都启用了 inputs.cpu，
 * 两端字段名一致（usage_user / usage_system），默认带 cpu-total 汇总序列。
 *
 * 返回 Returns:
 *   - series ({ user, system }): 时间戳（毫秒）→ 百分比。
 */
function cpuSeries(): { user: Record<number, number>; system: Record<number, number> } {
  const points = metrics.value.cpu ?? [];
  const total = points.filter((point) => point.tags?.cpu === "cpu-total");
  const scoped = total.length ? total : points;
  return {
    user: fieldSeriesMean(scoped, "usage_user"),
    system: fieldSeriesMean(scoped, "usage_system"),
  };
}

/** buildCpuChart 组装「CPU 使用率」：用户态与内核态两条线。 */
function buildCpuChart(): ChartModel {
  const { user, system } = cpuSeries();
  const times = mergeTimes(user, system);
  return {
    key: "cpu",
    title: "CPU 使用率",
    badge: "平均值",
    hasData: times.length > 0,
    option: lineOption({
      labels: times.map(formatTimeLabel),
      valueFormatter: formatPercentValue,
      series: [
        { name: "用户态", data: toPoints(times, user), color: paletteColor(0), area: true },
        { name: "内核态", data: toPoints(times, system), color: paletteColor(2), area: true },
      ],
    }),
  };
}

/** buildMemoryUsageChart 组装「内存使用率」。 */
function buildMemoryUsageChart(): ChartModel {
  const used = fieldSeries(metrics.value.mem ?? [], "used_percent");
  const times = mergeTimes(used);
  return {
    key: "memory-usage",
    title: "内存使用率",
    badge: "平均值",
    hasData: times.length > 0,
    option: lineOption({
      labels: times.map(formatTimeLabel),
      valueFormatter: formatPercentValue,
      series: [{ name: "使用率", data: toPoints(times, used), color: paletteColor(1), area: true }],
    }),
  };
}

/** buildMemoryAmountChart 组装「内存使用量」。 */
function buildMemoryAmountChart(): ChartModel {
  const mem = metrics.value.mem ?? [];
  const used = fieldSeries(mem, "used");
  const total = fieldSeries(mem, "total");
  const times = mergeTimes(used, total);
  return {
    key: "memory-amount",
    title: "内存使用量",
    badge: "平均值",
    hasData: times.length > 0,
    option: lineOption({
      labels: times.map(formatTimeLabel),
      valueFormatter: formatBinarySize,
      series: [
        { name: "已用", data: toPoints(times, used), color: paletteColor(0), area: true },
        { name: "总计", data: toPoints(times, total), color: paletteColor(3) },
      ],
    }),
  };
}

/** buildDiskChart 组装磁盘使用率 / 使用量（按挂载点分线）。 */
function buildDiskChart(key: "disk-usage" | "disk-amount"): ChartModel {
  const points = metrics.value.disk ?? [];
  const field = key === "disk-usage" ? "used_percent" : "used";
  const grouped = tagFieldSeries(points, field, "path");
  const tags = topTags(grouped);
  const times = mergeTimes(...tags.map((tag) => grouped[tag]));
  return {
    key,
    title: key === "disk-usage" ? "磁盘使用率" : "磁盘使用量",
    badge: "平均值",
    hasData: times.length > 0,
    option: lineOption({
      labels: times.map(formatTimeLabel),
      valueFormatter: key === "disk-usage" ? formatPercentValue : formatBinarySize,
      series: tags.map((tag, index) => ({
        name: tag,
        data: toPoints(times, grouped[tag]),
        color: paletteColor(index),
        area: index === 0,
      })),
    }),
  };
}

/** buildDiskThroughputChart 组装「磁盘吞吐量」：服务端已把计数器换算为字节/秒。 */
function buildDiskThroughputChart(): ChartModel {
  const points = metrics.value.diskio ?? [];
  const read = fieldSeries(points, "read_bytes");
  const write = fieldSeries(points, "write_bytes");
  const times = mergeTimes(read, write);
  return {
    key: "disk-throughput",
    title: "磁盘吞吐量",
    badge: "速率均值",
    hasData: times.length > 0,
    option: lineOption({
      labels: times.map(formatTimeLabel),
      valueFormatter: formatByteRate,
      series: [
        { name: "读取/秒", data: toPoints(times, read), color: paletteColor(1), area: true },
        { name: "写入/秒", data: toPoints(times, write), color: paletteColor(0), area: true },
      ],
    }),
  };
}

/** buildDiskIopsChart 组装「磁盘 IOPS」：服务端已把计数器换算为次数/秒。 */
function buildDiskIopsChart(): ChartModel {
  const points = metrics.value.diskio ?? [];
  const reads = fieldSeries(points, "reads");
  const writes = fieldSeries(points, "writes");
  const times = mergeTimes(reads, writes);
  return {
    key: "disk-iops",
    title: "磁盘 IOPS",
    badge: "速率均值",
    hasData: times.length > 0,
    option: lineOption({
      labels: times.map(formatTimeLabel),
      valueFormatter: formatCountValue,
      series: [
        { name: "读取/秒", data: toPoints(times, reads), color: paletteColor(3), area: true },
        { name: "写入/秒", data: toPoints(times, writes), color: paletteColor(0), area: true },
      ],
    }),
  };
}

/** buildNetworkChart 组装「网络带宽」：汇总所有网卡的收发速率。 */
function buildNetworkChart(): ChartModel {
  const points = metrics.value.net ?? [];
  const up = fieldSeries(points, "bytes_sent");
  const down = fieldSeries(points, "bytes_recv");
  const times = mergeTimes(up, down);
  return {
    key: "network",
    title: "网络带宽",
    badge: "速率均值",
    hasData: times.length > 0,
    option: lineOption({
      labels: times.map(formatTimeLabel),
      valueFormatter: formatByteRate,
      series: [
        { name: "上行", data: toPoints(times, up), color: paletteColor(1), area: true },
        { name: "下行", data: toPoints(times, down), color: paletteColor(2), area: true },
      ],
    }),
  };
}

/** buildConnectionChart 组装「网络连接数」：TCP 各状态求和 + UDP 套接字。 */
function buildConnectionChart(): ChartModel {
  const points = metrics.value.netstat ?? [];
  const tcp = prefixedSeries(points, "tcp_");
  const udp = prefixedSeries(points, "udp_");
  const times = mergeTimes(tcp, udp);
  return {
    key: "connections",
    title: "网络连接数",
    badge: "平均值",
    hasData: times.length > 0,
    option: lineOption({
      labels: times.map(formatTimeLabel),
      valueFormatter: formatCountValue,
      series: [
        { name: "TCP", data: toPoints(times, tcp), color: paletteColor(0), area: true },
        { name: "UDP", data: toPoints(times, udp), color: paletteColor(2), area: true },
      ],
    }),
  };
}

/**
 * allCharts 组装全部图表模型。
 *
 * 只保留 Linux / Windows 两端都支持的指标，共 9 张：
 * CPU 使用率、内存使用率、内存使用量、磁盘使用率、磁盘使用量、
 * 磁盘吞吐量、磁盘 IOPS、网络带宽、网络连接数。
 */
const allCharts = computed<ChartModel[]>(() => [
  buildCpuChart(),
  buildMemoryUsageChart(),
  buildMemoryAmountChart(),
  buildDiskChart("disk-usage"),
  buildDiskChart("disk-amount"),
  buildDiskThroughputChart(),
  buildDiskIopsChart(),
  buildNetworkChart(),
  buildConnectionChart(),
]);

/** 无条件展示的图表：即便无数据也要让用户看到「确实没采到」而不是整块消失。 */
const ALWAYS_VISIBLE = new Set(["cpu", "memory-usage"]);

/** visibleCharts 过滤掉既无数据又非必显的图表。 */
const visibleCharts = computed(() =>
  allCharts.value.filter((chart) => chart.hasData || ALWAYS_VISIBLE.has(chart.key))
);

/**
 * loadMetrics 按当前区间与窗口拉取各 measurement 的聚合指标。
 *
 * 行为约束：串行防抖；单个 measurement 失败降级为空数组，不影响其它图表。
 */
async function loadMetrics(): Promise<void> {
  if (busy) return;
  busy = true;
  loading.value = true;
  try {
    const results = await Promise.all(
      MEASUREMENTS.map((measurement) => {
        const query: Record<string, string | number> = {
          measurement,
          start: range.value,
          aggregate: RATE_MEASUREMENTS.has(measurement) ? "rate" : "mean",
          window: metricWindow.value,
          limit: METRIC_LIMIT,
        };
        const field = FIELD_FILTERS[measurement];
        if (field) query.field = field;
        return MonitorAPI.getMetrics(props.agent.id, query).catch(() => [] as MetricPoint[]);
      })
    );
    const next: Record<string, MetricPoint[]> = {};
    MEASUREMENTS.forEach((measurement, index) => {
      next[measurement] = results[index] ?? [];
    });
    metrics.value = next;
  } finally {
    busy = false;
    loading.value = false;
  }
}

watch(range, (value) => {
  const preset = RANGE_OPTIONS.find((item) => item.value === value);
  if (preset && preset.window !== metricWindow.value) {
    // 先同步窗口再查询：窗口变化自身也会触发一次查询，这里用标记位避免重复请求。
    syncingWindow = true;
    metricWindow.value = preset.window;
  }
  void loadMetrics();
});

watch(metricWindow, () => {
  if (syncingWindow) {
    syncingWindow = false;
    return;
  }
  void loadMetrics();
});

onMounted(() => {
  void loadMetrics();
});
</script>

<style scoped>
.charts__toolbar {
  margin-bottom: 12px;
}
.toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
}
.toolbar__filters,
.toolbar__actions {
  display: flex;
  gap: 8px;
  align-items: center;
}
.toolbar__label {
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.toolbar__select {
  width: 130px;
}
.charts__cell {
  margin-bottom: 12px;
}
.chart-card {
  height: 100%;
}
.chart-card__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.chart-card__title {
  font-size: 14px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.chart-card__empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 220px;
}
</style>
