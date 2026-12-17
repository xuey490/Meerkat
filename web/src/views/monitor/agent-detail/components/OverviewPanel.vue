<!--
  服务器详情 - 监控概览（参考设计稿重做）

  布局：
  - 左列：性能趋势（指标页签 + 时间区间 + 大数值/均值/峰值 + 面积折线图）、主机信息（2 列信息格）
  - 右列：实时监控（CPU / 内存 / 磁盘三行，含 1 小时迷你趋势）、运行指标（进程/端口/磁盘读写/网络）

  数据来源：
  - GET /monitor/agents/:id/snapshot（实时快照，30 秒刷新）
  - GET /monitor/agents/:id/metrics（InfluxDB 时序，服务端聚合，60 秒刷新）
  - GET /monitor/agents/:id（父页面加载的资产信息）
-->
<template>
  <div v-loading="loading" class="overview">
    <el-alert
      v-if="errorText"
      class="overview__alert"
      type="warning"
      :closable="false"
      show-icon
      :title="errorText"
    />

    <div class="overview__grid">
      <!-- 左列 -->
      <div class="overview__col">
        <!-- 性能趋势 -->
        <section class="card trend-card">
          <header class="card__head">
            <h3 class="card__title">性能趋势</h3>
            <div class="trend-card__tools">
              <div class="seg">
                <button
                  v-for="item in RANGE_OPTIONS"
                  :key="item.value"
                  type="button"
                  class="seg__btn"
                  :class="{ 'is-active': range === item.value }"
                  @click="setRange(item.value)"
                >
                  {{ item.label }}
                </button>
              </div>
              <button
                type="button"
                class="icon-btn"
                title="刷新趋势"
                :disabled="trendLoading"
                @click="refreshAll"
              >
                <el-icon :size="15" :class="{ 'is-spinning': trendLoading }"><Refresh /></el-icon>
              </button>
            </div>
          </header>

          <div class="metric-tabs">
            <button
              v-for="item in METRIC_TABS"
              :key="item.key"
              type="button"
              class="metric-tab"
              :class="{ 'is-active': activeMetric === item.key }"
              @click="setMetric(item.key)"
            >
              {{ item.label }}
            </button>
          </div>

          <div class="trend-summary">
            <strong class="trend-summary__value">{{ summary.currentText }}</strong>
            <div class="trend-summary__stats">
              <span>平均 <b>{{ summary.avgText }}</b></span>
              <span>峰值 <b>{{ summary.peakText }}</b></span>
            </div>
            <div v-if="trendModel.defs.length > 1" class="trend-legend">
              <span v-for="def in trendModel.defs" :key="def.name" class="trend-legend__item">
                <i class="legend-dot" :style="{ background: def.color }" />{{ def.name }}
              </span>
            </div>
          </div>

          <div v-loading="trendLoading" class="trend-chart">
            <ECharts v-if="trendModel.hasData" :options="trendOption" height="236px" />
            <div v-else class="trend-chart__empty">
              <el-empty :description="trendModel.emptyText" :image-size="54" />
            </div>
          </div>
        </section>

        <!-- 主机信息 -->
        <section class="card info-card">
          <header class="card__head">
            <h3 class="card__title">主机信息</h3>
          </header>
          <div class="info-grid">
            <div v-for="item in infoItems" :key="item.label" class="info-item">
              <span class="info-item__label">{{ item.label }}</span>
              <span class="info-item__value" :title="item.value">{{ item.value }}</span>
            </div>
          </div>
        </section>
      </div>

      <!-- 右列 -->
      <div class="overview__col">
        <!-- 实时监控 -->
        <section class="card live-card">
          <header class="card__head">
            <h3 class="card__title">实时监控</h3>
            <span class="live-flag"><i class="live-flag__dot" />实时更新</span>
          </header>
          <div class="live-list">
            <div v-for="item in liveCards" :key="item.key" class="live-item">
              <div class="live-item__info">
                <span class="live-item__label">{{ item.label }}</span>
                <div class="live-item__value">
                  <strong>{{ item.valueText }}</strong>
                  <span v-if="item.unit && item.valueText !== '-'" class="live-item__unit">
                    {{ item.unit }}
                  </span>
                </div>
                <span class="live-item__sub" :title="item.sub">{{ item.sub }}</span>
              </div>
              <div class="live-item__spark">
                <ECharts
                  v-if="item.spark.hasData"
                  :options="item.spark.option"
                  width="100%"
                  height="44px"
                />
                <span v-else class="live-item__spark-empty">暂无趋势</span>
              </div>
            </div>
          </div>
        </section>

        <!-- 运行指标 -->
        <section class="card runtime-card">
          <header class="card__head">
            <h3 class="card__title">运行指标</h3>
          </header>
          <div class="runtime-list">
            <div
              v-for="row in runtimeRows"
              :key="row.key"
              class="runtime-row"
              :class="{ 'is-clickable': row.clickable }"
              :title="row.hint || undefined"
              @click="row.clickable && (processDialogVisible = true)"
            >
              <span class="runtime-row__label">{{ row.label }}</span>
              <span class="runtime-row__value">{{ row.value }}</span>
            </div>
          </div>
        </section>
      </div>
    </div>

    <div class="overview__footer">
      <span v-if="snapshot">指标采样时间：{{ formatDateTime(snapshot.collectedAt) }}</span>
      <span v-if="agent.id">主机标识：{{ agent.id }}</span>
    </div>

    <!-- 进程 Top 100：点击「进程总数」下钻 -->
    <el-dialog v-model="processDialogVisible" title="进程内存占用 Top 100" width="760px">
      <div class="process-hint">
        数据来自 Agent 最近一次上报的本机进程快照（最多滞后 30 秒），按内存占用从高到低排列。
      </div>
      <el-table :data="recentProcesses" size="small" stripe max-height="520">
        <el-table-column prop="pid" label="PID" width="100" />
        <el-table-column prop="name" label="进程" show-overflow-tooltip />
        <el-table-column label="内存占用" width="160" align="right">
          <template #default="{ row }">{{ formatBinarySize(row.memoryBytes) }}</template>
        </el-table-column>
      </el-table>
      <el-empty v-if="!recentProcesses.length" description="暂无进程明细" />
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import { Refresh } from "@element-plus/icons-vue";
import MonitorAPI, {
  type MetricPoint,
  type MonitorAgent,
  type MonitorProcess,
  type MonitorSnapshot,
} from "@/api/monitor";
import ECharts from "@/components/ECharts/index.vue";
import { formatBinarySize, formatByteRate } from "@/utils/format";
import { getCssVar } from "@/utils/theme";
import { useSettingsStore } from "@/stores/settings";

defineOptions({ name: "AgentOverviewPanel" });

const props = defineProps<{
  /** 服务器资产（由父页面的 getAgent 加载） */
  agent: MonitorAgent;
  /** 进程快照（getAgent 返回的 processes 字段） */
  processes?: MonitorProcess[];
}>();

const emit = defineEmits<{
  (event: "refreshed"): void;
}>();

type RangeValue = "-1h" | "-24h" | "-7d";
type MetricKey = "cpu" | "mem" | "load" | "diskio" | "net";

interface RangeOption {
  label: string;
  value: RangeValue;
  window: string;
}

const RANGE_OPTIONS: RangeOption[] = [
  { label: "近 1 小时", value: "-1h", window: "1m" },
  { label: "近 24 小时", value: "-24h", window: "10m" },
  { label: "近 7 天", value: "-7d", window: "1h" },
];

const METRIC_TABS: Array<{ key: MetricKey; label: string }> = [
  { key: "cpu", label: "CPU 使用率" },
  { key: "mem", label: "内存使用率" },
  { key: "load", label: "系统负载" },
  { key: "diskio", label: "磁盘 I/O" },
  { key: "net", label: "网络速率" },
];

/** 快照自动刷新间隔。 */
const SNAPSHOT_INTERVAL_MS = 30_000;
/** 趋势 / 迷你图自动刷新间隔。 */
const TREND_INTERVAL_MS = 60_000;
/** 单序列点数上限。 */
const METRIC_LIMIT = 20000;

interface SeriesDef {
  name: string;
  data: Record<number, number>;
  color: string;
  area?: boolean;
}

const settingsStore = useSettingsStore();
const themeVersion = ref(0);

const loading = ref(true);
const errorText = ref("");
const snapshot = ref<MonitorSnapshot | null>(null);
const range = ref<RangeValue>("-1h");
const activeMetric = ref<MetricKey>("cpu");
const trendPoints = ref<MetricPoint[]>([]);
const trendLoading = ref(false);
const sparkPoints = ref<{ cpu: MetricPoint[]; mem: MetricPoint[]; disk: MetricPoint[] }>({
  cpu: [],
  mem: [],
  disk: [],
});
const processDialogVisible = ref(false);

let busyTrend = false;
let snapshotTimer: ReturnType<typeof setInterval> | null = null;
let trendTimer: ReturnType<typeof setInterval> | null = null;

const isWindows = computed(() => /windows/i.test(props.agent.os || ""));

// ---------- 基础工具 ----------
function numberOrNaN(value: unknown): number {
  if (typeof value === "number") return Number.isFinite(value) ? value : NaN;
  if (typeof value === "string" && value.length) {
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : NaN;
  }
  return NaN;
}

function normalizeField(field: string): string {
  return field.replace(/[\s/]+/g, "_");
}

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
  const parts = value.match(/\d+(\.\d+)?/g);
  if (parts && parts.length >= 3) {
    return `rgba(${parts[0]}, ${parts[1]}, ${parts[2]}, ${alpha})`;
  }
  return value;
}

function formatDateTime(value?: string): string {
  if (!value) return "-";
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) {
    return value.replace("T", " ").slice(0, 19);
  }
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())} ${pad(parsed.getHours())}:${pad(parsed.getMinutes())}:${pad(parsed.getSeconds())}`;
}

function formatUptime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "-";
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (days > 0) return `${days} 天 ${hours} 小时`;
  if (hours > 0) return `${hours} 小时 ${minutes} 分`;
  return `${minutes} 分`;
}

/** formatCapacityPair 输出「7.4 / 11.8 GiB」形式的容量对（同单位时合并单位）。 */
function formatCapacityPair(used: number, total: number): string {
  if (!Number.isFinite(total) || total <= 0) return "-";
  const usedText = formatBinarySize(used);
  const totalText = formatBinarySize(total);
  const usedUnit = usedText.split(" ")[1] || "";
  const totalUnit = totalText.split(" ")[1] || "";
  if (usedUnit && usedUnit === totalUnit) {
    return `${usedText.split(" ")[0]} / ${totalText}`;
  }
  return `${usedText} / ${totalText}`;
}

// ---------- 时序序列工具 ----------
function meanSeries(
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

function sumSeries(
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

function addSeries(a: Record<number, number>, b: Record<number, number>): Record<number, number> {
  const result: Record<number, number> = { ...a };
  Object.keys(b).forEach((key) => {
    const ts = Number(key);
    result[ts] = (result[ts] ?? 0) + b[ts];
  });
  return result;
}

function mergeTimes(...maps: Record<number, number>[]): number[] {
  const set = new Set<number>();
  maps.forEach((map) => Object.keys(map).forEach((ts) => set.add(Number(ts))));
  return [...set].sort((left, right) => left - right);
}

function toPoints(
  times: number[],
  source: Record<number, number>
): (number | null)[] {
  return times.map((ts) => (typeof source[ts] === "number" ? source[ts] : null));
}

/** cpuUsageSeries 由 usage_idle 换算 CPU 使用率（优先 cpu-total，缺失时按时间点取均值）。 */
function cpuUsageSeries(points: MetricPoint[]): Record<number, number> {
  const idlePoints = points.filter((point) => normalizeField(point.field) === "usage_idle");
  const totalPoints = idlePoints.filter((point) => point.tags?.cpu === "cpu-total");
  const idle = meanSeries(totalPoints.length ? totalPoints : idlePoints, "usage_idle");
  const usage: Record<number, number> = {};
  Object.keys(idle).forEach((key) => {
    const ts = Number(key);
    usage[ts] = Math.min(100, Math.max(0, 100 - idle[ts]));
  });
  return usage;
}

/** diskMaxPercentSeries 取每个时间点所有挂载点中最高的磁盘使用率（对应「磁盘使用率」）。 */
function diskMaxPercentSeries(points: MetricPoint[]): Record<number, number> {
  const result: Record<number, number> = {};
  points.forEach((point) => {
    if (normalizeField(point.field) !== "used_percent") return;
    const value = numberOrNaN(point.value);
    if (!Number.isFinite(value)) return;
    const ts = new Date(point.time).getTime();
    if (!Number.isFinite(ts)) return;
    result[ts] = Math.max(result[ts] ?? -Infinity, value);
  });
  return result;
}

/** latestTotal 返回某设备最新时间点上若干字段之和，用于挑选主设备。 */
function latestTotal(points: MetricPoint[], fields: string[]): number {
  const wanted = new Set(fields.map(normalizeField));
  let maxTs = -Infinity;
  let total = 0;
  points.forEach((point) => {
    if (!wanted.has(normalizeField(point.field))) return;
    const ts = new Date(point.time).getTime();
    const value = numberOrNaN(point.value);
    if (!Number.isFinite(ts) || !Number.isFinite(value)) return;
    if (ts > maxTs) {
      maxTs = ts;
      total = value;
    } else if (ts === maxTs) {
      total += value;
    }
  });
  return maxTs === -Infinity ? -1 : total;
}

/**
 * diskIoSeries 取磁盘 I/O 的读取 / 写入速率。
 *
 * 同一物理盘会同时出现整盘与分区（如 sda 与 sda5），全部相加会重复计数，
 * 因此优先取快照里吞吐最高的设备（与「运行指标」同口径），缺失时按最新吞吐挑一个设备。
 */
function diskIoSeries(
  points: MetricPoint[],
  preferredDevice?: string
): { read: Record<number, number>; write: Record<number, number> } {
  const names = new Set<string>();
  points.forEach((point) => {
    const name = point.tags?.name;
    if (name) names.add(String(name));
  });
  let target = preferredDevice && names.has(preferredDevice) ? preferredDevice : "";
  if (!target && names.size) {
    let bestValue = -1;
    names.forEach((name) => {
      const scoped = points.filter((point) => point.tags?.name === name);
      const latest = latestTotal(scoped, ["read_bytes", "write_bytes"]);
      if (latest > bestValue) {
        bestValue = latest;
        target = name;
      }
    });
  }
  const scoped = target ? points.filter((point) => point.tags?.name === target) : points;
  return {
    read: sumSeries(scoped, "read_bytes"),
    write: sumSeries(scoped, "write_bytes"),
  };
}

// ---------- 趋势模型 ----------
const trendModel = computed(() => {
  void themeVersion.value;
  const metric = activeMetric.value;
  const points = trendPoints.value;
  const primary = getCssVar("--el-color-primary", "#409eff");
  const success = getCssVar("--el-color-success", "#67c23a");

  let defs: SeriesDef[];
  let total: Record<number, number> = {};
  let valueFormatter: (value: number) => string;
  let emptyText = "暂无趋势数据";

  if (metric === "cpu") {
    const usage = cpuUsageSeries(points);
    defs = [{ name: "CPU 使用率", data: usage, color: primary, area: true }];
    total = usage;
    valueFormatter = (value) => `${value.toFixed(1)}%`;
  } else if (metric === "mem") {
    const used = meanSeries(points, "used_percent");
    defs = [{ name: "内存使用率", data: used, color: primary, area: true }];
    total = used;
    valueFormatter = (value) => `${value.toFixed(1)}%`;
  } else if (metric === "load") {
    const load = meanSeries(points, "load1");
    defs = [{ name: "1 分钟负载", data: load, color: primary, area: true }];
    total = load;
    valueFormatter = (value) => value.toFixed(2);
    if (isWindows.value) emptyText = "Windows 主机未采集系统负载";
  } else if (metric === "diskio") {
    const io = diskIoSeries(points, snapshot.value?.diskIo?.[0]?.name);
    defs = [
      { name: "读取", data: io.read, color: primary, area: true },
      { name: "写入", data: io.write, color: success },
    ];
    total = addSeries(io.read, io.write);
    valueFormatter = formatByteRate;
    if (!Object.keys(total).length) emptyText = "暂未采集到磁盘 I/O 指标";
  } else {
    const up = sumSeries(points, "bytes_sent");
    const down = sumSeries(points, "bytes_recv");
    defs = [
      { name: "上行", data: up, color: primary, area: true },
      { name: "下行", data: down, color: success },
    ];
    total = addSeries(up, down);
    valueFormatter = formatByteRate;
    if (!Object.keys(total).length) emptyText = "暂未采集到网络速率指标";
  }

  const times = mergeTimes(...defs.map((def) => def.data));
  const totals = times
    .map((ts) => total[ts])
    .filter((value): value is number => typeof value === "number" && Number.isFinite(value));
  let avg = NaN;
  let peak = NaN;
  let latest = NaN;
  if (totals.length) {
    avg = totals.reduce((sum, value) => sum + value, 0) / totals.length;
    peak = totals.reduce((max, value) => (value > max ? value : max), totals[0]);
    for (let i = times.length - 1; i >= 0; i -= 1) {
      const value = total[times[i]];
      if (typeof value === "number" && Number.isFinite(value)) {
        latest = value;
        break;
      }
    }
  }

  return {
    defs,
    times,
    avg,
    peak,
    latest,
    hasData: times.length > 0,
    valueFormatter,
    emptyText,
  };
});

/** summary 当前值优先取实时快照，缺失时回退到趋势最后一个点。 */
const summary = computed(() => {
  const model = trendModel.value;
  const snap = snapshot.value;
  const metric = activeMetric.value;
  let current = NaN;

  if (metric === "cpu") {
    current = snap?.cpu?.total ?? NaN;
  } else if (metric === "mem") {
    current = snap?.memory?.usedPercent ?? NaN;
  } else if (metric === "load") {
    current = snap?.load?.load1 ?? NaN;
  } else if (metric === "diskio") {
    const io = snap?.diskIo?.[0];
    if (io) current = (io.readBytesPerSec || 0) + (io.writeBytesPerSec || 0);
  } else {
    const networks = snap?.networks ?? [];
    if (networks.length) {
      current = networks.reduce(
        (sum, item) => sum + (item.upBytesPerSec || 0) + (item.downBytesPerSec || 0),
        0
      );
    }
  }
  if (!Number.isFinite(current) && Number.isFinite(model.latest)) {
    current = model.latest;
  }

  const fmt = model.valueFormatter;
  return {
    currentText: Number.isFinite(current) ? fmt(current) : "-",
    avgText: Number.isFinite(model.avg) ? fmt(model.avg) : "-",
    peakText: Number.isFinite(model.peak) ? fmt(model.peak) : "-",
  };
});

function formatAxisLabel(ts: number, currentRange: RangeValue): string {
  const date = new Date(ts);
  const pad = (value: number) => String(value).padStart(2, "0");
  if (currentRange === "-7d") {
    return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:00`;
  }
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function formatAxisValue(metric: MetricKey, value: number): string {
  if (metric === "cpu" || metric === "mem") {
    return `${Number(value.toFixed(1))}%`;
  }
  if (metric === "load") {
    return value >= 10 ? value.toFixed(0) : Number(value.toFixed(2)).toString();
  }
  return formatByteRate(value);
}

const trendOption = computed<EChartsCoreOption>(() => {
  void themeVersion.value;
  const model = trendModel.value;
  const metric = activeMetric.value;
  const primary = getCssVar("--el-color-primary", "#409eff");
  const textPrimary = getCssVar("--el-text-color-primary", "#303133");
  const textSecondary = getCssVar("--el-text-color-secondary", "#909399");
  const borderLighter = getCssVar("--el-border-color-lighter", "#ebeef5");
  const bgOverlay = getCssVar("--el-bg-color-overlay", "#ffffff");

  const labels = model.times.map((ts) => formatAxisLabel(ts, range.value));
  const gridLeft = metric === "diskio" || metric === "net" ? 72 : metric === "load" ? 42 : 48;

  const series = model.defs.map((def, index) => {
    const data = toPoints(model.times, def.data);
    let lastIndex = -1;
    let lastValue = NaN;
    for (let i = data.length - 1; i >= 0; i -= 1) {
      const value = data[i];
      if (typeof value === "number" && Number.isFinite(value)) {
        lastIndex = i;
        lastValue = value;
        break;
      }
    }
    return {
      name: def.name,
      type: "line",
      data,
      smooth: 0.35,
      symbol: "circle",
      symbolSize: 7,
      showSymbol: false,
      connectNulls: true,
      emphasis: { focus: "series" },
      lineStyle: { color: def.color, width: 2.2 },
      itemStyle: { color: def.color, borderColor: bgOverlay, borderWidth: 2 },
      areaStyle: def.area
        ? {
            color: {
              type: "linear",
              x: 0,
              y: 0,
              x2: 0,
              y2: 1,
              colorStops: [
                { offset: 0, color: colorWithAlpha(def.color, 0.2) },
                { offset: 0.6, color: colorWithAlpha(def.color, 0.06) },
                { offset: 1, color: colorWithAlpha(def.color, 0.01) },
              ],
            },
          }
        : undefined,
      markPoint:
        index === 0 && lastIndex >= 0
          ? {
              symbol: "circle",
              symbolSize: 8,
              silent: true,
              itemStyle: { color: def.color, borderColor: bgOverlay, borderWidth: 2 },
              label: { show: false },
              data: [{ coord: [lastIndex, lastValue] }],
            }
          : undefined,
    };
  });

  return {
    animationDuration: 500,
    animationEasing: "cubicOut",
    tooltip: {
      trigger: "axis",
      backgroundColor: bgOverlay,
      borderColor: colorWithAlpha(borderLighter, 0.9),
      borderWidth: 1,
      padding: [10, 12],
      textStyle: { color: textPrimary, fontSize: 12 },
      extraCssText: "box-shadow: 0 10px 26px rgb(15 23 42 / 12%); border-radius: 10px;",
      axisPointer: {
        type: "line",
        lineStyle: { color: colorWithAlpha(primary, 0.35), type: "dashed" },
      },
      valueFormatter: (value: unknown) =>
        typeof value === "number" ? model.valueFormatter(value) : String(value ?? "-"),
    },
    grid: { left: gridLeft, right: 18, top: 18, bottom: 28 },
    xAxis: {
      type: "category",
      boundaryGap: false,
      data: labels,
      axisTick: { show: false },
      axisLine: { lineStyle: { color: colorWithAlpha(borderLighter, 0.9) } },
      axisLabel: { fontSize: 11, color: textSecondary, margin: 12, hideOverlap: true },
      splitLine: { show: false },
    },
    yAxis: {
      type: "value",
      min: 0,
      splitNumber: 4,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { type: "dashed", color: colorWithAlpha(borderLighter, 0.75) } },
      axisLabel: {
        fontSize: 11,
        color: textSecondary,
        formatter: (value: number) => formatAxisValue(metric, value),
      },
    },
    series,
  };
});

// ---------- 迷你趋势（实时监控） ----------
function sparkOption(values: number[], color: string): EChartsCoreOption {
  const min = Math.min(...values);
  const max = Math.max(...values);
  const pad = (max - min) * 0.25 || Math.max(1, Math.abs(max) * 0.1);
  return {
    animation: false,
    grid: { left: 0, right: 0, top: 4, bottom: 2 },
    xAxis: { type: "category", show: false, boundaryGap: false, data: values.map((_, i) => i) },
    yAxis: { type: "value", show: false, min: min - pad, max: max + pad },
    series: [
      {
        type: "line",
        data: values,
        smooth: 0.4,
        symbol: "none",
        silent: true,
        lineStyle: { color, width: 1.8 },
        areaStyle: {
          color: {
            type: "linear",
            x: 0,
            y: 0,
            x2: 0,
            y2: 1,
            colorStops: [
              { offset: 0, color: colorWithAlpha(color, 0.22) },
              { offset: 1, color: colorWithAlpha(color, 0.01) },
            ],
          },
        },
      },
    ],
  };
}

const sparkModel = computed(() => {
  void themeVersion.value;
  const primary = getCssVar("--el-color-primary", "#409eff");
  const build = (series: Record<number, number>) => {
    const values = Object.keys(series)
      .map(Number)
      .sort((left, right) => left - right)
      .map((ts) => series[ts])
      .filter((value) => Number.isFinite(value));
    return {
      hasData: values.length > 0,
      option: values.length ? sparkOption(values, primary) : {},
    };
  };
  return {
    cpu: build(cpuUsageSeries(sparkPoints.value.cpu)),
    mem: build(meanSeries(sparkPoints.value.mem, "used_percent")),
    disk: build(diskMaxPercentSeries(sparkPoints.value.disk)),
  };
});

// ---------- 实时监控 / 运行指标 / 主机信息 ----------
function fmtInt(value?: number): string {
  return typeof value === "number" && Number.isFinite(value) ? String(Math.round(value)) : "-";
}

const liveCards = computed(() => {
  const snap = snapshot.value;
  const cores =
    snap?.load?.cpuCores || props.agent.logicalCpuCores || props.agent.physicalCpuCores || 0;
  const memTotal = snap?.memory?.totalBytes || props.agent.memoryTotalBytes || 0;
  const memUsed = snap?.memory?.usedBytes || props.agent.memoryUsedBytes || 0;
  const memPercent =
    snap?.memory?.usedPercent ?? (memTotal > 0 ? (memUsed / memTotal) * 100 : NaN);
  const disk = snap?.disks?.[0];

  return [
    {
      key: "cpu",
      label: "CPU 使用率",
      valueText: fmtInt(snap?.cpu?.total),
      unit: "%",
      sub: cores ? `${cores} 核` : "-",
      spark: sparkModel.value.cpu,
    },
    {
      key: "mem",
      label: "内存使用率",
      valueText: fmtInt(memPercent),
      unit: "%",
      sub: formatCapacityPair(memUsed, memTotal),
      spark: sparkModel.value.mem,
    },
    {
      key: "disk",
      label: "磁盘使用率",
      valueText: fmtInt(disk?.usedPercent),
      unit: "%",
      sub: disk ? formatCapacityPair(disk.usedBytes, disk.totalBytes) : "-",
      spark: sparkModel.value.disk,
    },
  ];
});

const runtimeRows = computed(() => {
  const snap = snapshot.value;
  const io = snap?.diskIo?.[0];
  const networks = snap?.networks ?? [];
  let upTotal = 0;
  let downTotal = 0;
  networks.forEach((item) => {
    upTotal += item.upBytesPerSec || 0;
    downTotal += item.downBytesPerSec || 0;
  });

  return [
    {
      key: "processes",
      label: "进程总数",
      value: props.agent.processCount > 0 ? String(props.agent.processCount) : "-",
      hint: props.agent.processCount > 0 ? "点击查看进程内存占用 Top 100" : "",
      clickable: props.agent.processCount > 0,
    },
    {
      key: "ports",
      label: "监听端口",
      value:
        props.agent.listeningPortCount > 0 ? String(props.agent.listeningPortCount) : "-",
      hint: "心跳上报的监听端口总数",
      clickable: false,
    },
    {
      key: "disk-read",
      label: "磁盘读取",
      value: io ? formatByteRate(io.readBytesPerSec || 0) : "-",
      hint: io ? `${io.name || "磁盘"} 实时读取速率` : "未采集 diskio 指标",
      clickable: false,
    },
    {
      key: "disk-write",
      label: "磁盘写入",
      value: io ? formatByteRate(io.writeBytesPerSec || 0) : "-",
      hint: io ? `${io.name || "磁盘"} 实时写入速率` : "未采集 diskio 指标",
      clickable: false,
    },
    {
      key: "network",
      label: "网络速率",
      value: networks.length ? formatByteRate(upTotal + downTotal) : "-",
      hint: networks.length
        ? `↑ ${formatByteRate(upTotal)} · ↓ ${formatByteRate(downTotal)}（全部网卡合计）`
        : "未采集 net 指标",
      clickable: false,
    },
  ];
});

const kernelVersion = computed(() => {
  const raw = props.agent.osVersion || "";
  return raw.replace(/^(linux|windows)\s+/i, "") || "-";
});

const osLabel = computed(() => {
  const os = (props.agent.os || "").trim();
  const pretty = os ? os.charAt(0).toUpperCase() + os.slice(1) : "";
  const arch = (props.agent.architecture || "").trim();
  if (!pretty && !arch) return "-";
  return [pretty, arch].filter(Boolean).join(" ");
});

const infoItems = computed(() => {
  const snap = snapshot.value;
  const physical = props.agent.physicalCpuCores || 0;
  const logical = props.agent.logicalCpuCores || 0;
  const cpuSpec = physical || logical ? `${physical || "-"} 核 / ${logical || "-"} 线程` : "-";
  const mountPoints = snap?.disks?.length ? snap.disks.map((item) => item.path).join("、") : "-";
  return [
    { label: "CPU 型号", value: props.agent.cpuModel || "-" },
    { label: "内核版本", value: kernelVersion.value },
    { label: "操作系统", value: osLabel.value },
    { label: "运行时间", value: formatUptime(props.agent.systemUptimeSeconds) },
    { label: "IP 地址", value: props.agent.currentIp || "-" },
    { label: "CPU 规格", value: cpuSpec },
    { label: "挂载点", value: mountPoints },
    { label: "DNS", value: "-" },
  ];
});

const recentProcesses = computed(() =>
  [...(props.processes ?? [])]
    .sort((left, right) => right.memoryBytes - left.memoryBytes)
    .slice(0, 100)
);

// ---------- 数据加载 ----------
async function fetchMetricPoints(
  metric: MetricKey,
  start: RangeValue,
  window: string
): Promise<MetricPoint[]> {
  const id = props.agent.id;
  if (!id) return [];
  const common = { start, window, limit: METRIC_LIMIT };
  switch (metric) {
    case "cpu":
      return MonitorAPI.getMetrics(id, {
        ...common,
        measurement: "cpu",
        field: "usage_idle",
        aggregate: "mean",
      });
    case "mem":
      return MonitorAPI.getMetrics(id, {
        ...common,
        measurement: "mem",
        field: "used_percent",
        aggregate: "mean",
      });
    case "load":
      return MonitorAPI.getMetrics(id, {
        ...common,
        measurement: "system",
        field: "load1",
        aggregate: "mean",
      });
    case "diskio":
      return MonitorAPI.getMetrics(id, {
        ...common,
        measurement: "diskio",
        field: "read_bytes,write_bytes",
        aggregate: "rate",
      });
    case "net":
      return MonitorAPI.getMetrics(id, {
        ...common,
        measurement: "net",
        field: "bytes_sent,bytes_recv",
        aggregate: "rate",
      });
    default:
      return [];
  }
}

async function loadSnapshot(silent = false): Promise<void> {
  if (!props.agent.id) return;
  try {
    snapshot.value = await MonitorAPI.getAgentSnapshot(props.agent.id);
    errorText.value = "";
  } catch (error) {
    errorText.value = error instanceof Error ? error.message : "主机指标读取失败";
  } finally {
    if (!silent) loading.value = false;
  }
}

async function loadTrend(silent = false): Promise<void> {
  if (busyTrend || !props.agent.id) return;
  busyTrend = true;
  if (!silent) trendLoading.value = true;
  const preset = RANGE_OPTIONS.find((item) => item.value === range.value) ?? RANGE_OPTIONS[0];
  try {
    trendPoints.value = await fetchMetricPoints(activeMetric.value, preset.value, preset.window);
  } catch {
    trendPoints.value = [];
  } finally {
    busyTrend = false;
    trendLoading.value = false;
  }
}

async function loadSparklines(): Promise<void> {
  if (!props.agent.id) return;
  const id = props.agent.id;
  const query = (measurement: string, field: string, limit: number) =>
    MonitorAPI.getMetrics(id, {
      measurement,
      field,
      start: "-1h",
      aggregate: "mean",
      window: "1m",
      limit,
    }).catch(() => [] as MetricPoint[]);

  const [cpu, mem, disk] = await Promise.all([
    query("cpu", "usage_idle", 400),
    query("mem", "used_percent", 200),
    query("disk", "used_percent", 600),
  ]);
  sparkPoints.value = { cpu, mem, disk };
}

function setRange(value: RangeValue): void {
  if (range.value === value) return;
  range.value = value;
  void loadTrend();
}

function setMetric(key: MetricKey): void {
  if (activeMetric.value === key) return;
  activeMetric.value = key;
  void loadTrend();
}

async function refreshAll(): Promise<void> {
  await Promise.all([loadSnapshot(true), loadTrend(), loadSparklines()]);
  emit("refreshed");
}

watch(
  () => props.agent.id,
  () => {
    snapshot.value = null;
    trendPoints.value = [];
    sparkPoints.value = { cpu: [], mem: [], disk: [] };
    void loadSnapshot();
    void loadTrend();
    void loadSparklines();
  }
);

watch(
  () => [settingsStore.resolvedTheme, settingsStore.themeColors],
  () => {
    requestAnimationFrame(() => {
      themeVersion.value += 1;
    });
  },
  { deep: true }
);

onMounted(() => {
  void loadSnapshot();
  void loadTrend();
  void loadSparklines();
  snapshotTimer = setInterval(() => void loadSnapshot(true), SNAPSHOT_INTERVAL_MS);
  trendTimer = setInterval(() => {
    if (document.visibilityState === "visible") {
      void loadTrend(true);
      void loadSparklines();
    }
  }, TREND_INTERVAL_MS);
});

onBeforeUnmount(() => {
  if (snapshotTimer) clearInterval(snapshotTimer);
  if (trendTimer) clearInterval(trendTimer);
});
</script>

<style scoped>
.overview {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}

.overview__alert {
  border-radius: 12px;
}

.overview__grid {
  display: grid;
  grid-template-columns: minmax(0, 1.9fr) minmax(300px, 1fr);
  gap: 14px;
  align-items: start;
}

.overview__col {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
}

.card {
  min-width: 0;
  background: var(--el-bg-color-overlay);
  border: 1px solid var(--card-border);
  border-radius: 14px;
  box-shadow: var(--card-shadow);
}

.card__head {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  justify-content: space-between;
  padding: 16px 18px 12px;
}

.card__title {
  margin: 0;
  font-size: 15px;
  font-weight: 650;
  line-height: 1.3;
  color: var(--el-text-color-primary);
}

/* ===== 性能趋势 ===== */
.trend-card__tools {
  display: flex;
  gap: 8px;
  align-items: center;
}

.seg {
  display: inline-flex;
  padding: 3px;
  background: var(--el-fill-color-light);
  border-radius: 9px;
}

.seg__btn {
  padding: 4px 10px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  cursor: pointer;
  background: transparent;
  border: none;
  border-radius: 7px;
  transition:
    color 0.16s,
    background-color 0.16s,
    box-shadow 0.16s;
}

.seg__btn:hover {
  color: var(--el-text-color-primary);
}

.seg__btn.is-active {
  font-weight: 600;
  color: var(--el-color-primary);
  background: var(--el-bg-color-overlay);
  box-shadow: 0 1px 3px rgb(15 23 42 / 12%);
}

.icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  color: var(--el-text-color-secondary);
  cursor: pointer;
  background: var(--el-bg-color-overlay);
  border: 1px solid var(--card-border);
  border-radius: 9px;
  transition:
    color 0.16s,
    border-color 0.16s,
    background-color 0.16s;
}

.icon-btn:hover:not(:disabled) {
  color: var(--el-color-primary);
  background: color-mix(in srgb, var(--el-color-primary) 8%, var(--el-bg-color-overlay));
  border-color: color-mix(in srgb, var(--el-color-primary) 32%, var(--card-border));
}

.icon-btn:disabled {
  cursor: default;
  opacity: 0.7;
}

.is-spinning {
  animation: spin 0.8s linear infinite;
}

.metric-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 0 18px 4px;
}

.metric-tab {
  padding: 5px 12px;
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
  cursor: pointer;
  background: transparent;
  border: none;
  border-radius: 8px;
  transition:
    color 0.16s,
    background-color 0.16s;
}

.metric-tab:hover {
  color: var(--el-color-primary);
  background: color-mix(in srgb, var(--el-color-primary) 6%, transparent);
}

.metric-tab.is-active {
  font-weight: 600;
  color: var(--el-color-primary);
  background: color-mix(in srgb, var(--el-color-primary) 10%, transparent);
}

.trend-summary {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 16px;
  align-items: baseline;
  padding: 10px 18px 2px;
}

.trend-summary__value {
  font-size: 32px;
  font-weight: 700;
  line-height: 1.1;
  color: var(--el-text-color-primary);
  letter-spacing: -0.5px;
  font-variant-numeric: tabular-nums;
}

.trend-summary__stats {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 14px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  font-variant-numeric: tabular-nums;
}

.trend-summary__stats b {
  font-weight: 600;
  color: var(--el-text-color-regular);
}

.trend-legend {
  display: inline-flex;
  gap: 12px;
  align-items: center;
  margin-left: auto;
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
}

.trend-legend__item {
  display: inline-flex;
  gap: 5px;
  align-items: center;
}

.legend-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}

.trend-chart {
  min-height: 236px;
  padding: 0 8px 10px 6px;
}

.trend-chart__empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 236px;
}

/* ===== 主机信息 ===== */
.info-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 13px 28px;
  padding: 2px 18px 18px;
}

.info-item {
  display: flex;
  gap: 10px;
  align-items: baseline;
  min-width: 0;
  font-size: 13px;
}

.info-item__label {
  flex-shrink: 0;
  width: 68px;
  color: var(--el-text-color-secondary);
}

.info-item__value {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  font-weight: 600;
  color: var(--el-text-color-primary);
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

/* ===== 实时监控 ===== */
.live-flag {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.live-flag__dot {
  width: 7px;
  height: 7px;
  background: var(--el-color-success);
  border-radius: 50%;
  animation: livePulse 1.8s ease-out infinite;
}

.live-list {
  display: flex;
  flex-direction: column;
  gap: 0;
  padding: 0 18px 12px;
}

.live-item {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 13px 0;
}

.live-item:first-child {
  padding-top: 4px;
}

.live-item:last-child {
  padding-bottom: 6px;
}

/* 指标之间的点划分隔线 */
.live-item + .live-item {
  border-top: 1px dashed color-mix(in srgb, var(--el-border-color) 70%, transparent);
}

.live-item__info {
  display: flex;
  /* 左侧文字区固定占位，把剩余宽度全部让给右侧趋势图（X 轴拉长对齐右边缘） */
  flex: 0 0 140px;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.live-item__label {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.live-item__value {
  display: flex;
  gap: 2px;
  align-items: baseline;
  line-height: 1.15;
}

.live-item__value strong {
  font-size: 24px;
  font-weight: 700;
  color: var(--el-text-color-primary);
  letter-spacing: -0.3px;
  font-variant-numeric: tabular-nums;
}

.live-item__unit {
  font-size: 12px;
  font-weight: 500;
  color: var(--el-text-color-secondary);
}

.live-item__sub {
  overflow: hidden;
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.live-item__spark {
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: flex-end;
  /* 撑满信息区右侧剩余空间，迷你趋势随容器宽度自适应（ECharts 内置 ResizeObserver） */
  width: auto;
  min-width: 0;
  height: 44px;
}

.live-item__spark-empty {
  font-size: 11px;
  color: var(--el-text-color-placeholder);
}

/* ===== 运行指标 ===== */
.runtime-list {
  display: flex;
  flex-direction: column;
  gap: 0;
  padding: 0 18px 12px;
}

.runtime-row {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 9px 4px;
  border-radius: 8px;
  transition: background-color 0.16s;
}

/* 运行指标之间的点划分隔线 */
.runtime-row + .runtime-row {
  border-top: 1px dashed color-mix(in srgb, var(--el-border-color) 70%, transparent);
  border-radius: 0 0 8px 8px;
}

.runtime-row:first-child {
  border-radius: 8px 8px 0 0;
}

.runtime-row:only-child {
  border-radius: 8px;
}

.runtime-row.is-clickable {
  cursor: pointer;
}

.runtime-row.is-clickable:hover {
  background: color-mix(in srgb, var(--el-color-primary) 6%, transparent);
}

.runtime-row__label {
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.runtime-row__value {
  overflow: hidden;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary);
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.overview__footer {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 18px;
  justify-content: space-between;
  padding: 0 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  font-variant-numeric: tabular-nums;
}

.process-hint {
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

@keyframes livePulse {
  0% {
    box-shadow: 0 0 0 0 color-mix(in srgb, var(--el-color-success) 55%, transparent);
  }
  70% {
    box-shadow: 0 0 0 6px transparent;
  }
  100% {
    box-shadow: 0 0 0 0 transparent;
  }
}

@media (max-width: 1180px) {
  .overview__grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 720px) {
  .info-grid {
    grid-template-columns: 1fr;
  }

  .trend-summary__value {
    font-size: 28px;
  }

  .live-item__info {
    flex-basis: 112px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .live-flag__dot,
  .is-spinning {
    animation: none;
  }
}
</style>
