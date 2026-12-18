<!--
  服务器详情 - Docker 状态面板

  展示 Docker 守护进程级汇总（容器/镜像/网络/卷数量）、
  容器资源趋势图（CPU / 内存 / 网络带宽）以及容器实时状态列表。
  数据来自 GET /monitor/agents/:id/docker（快照）与
  GET /monitor/agents/:id/metrics（时序曲线）。
-->
<template>
  <div class="docker-panel">
    <!-- 概览卡片 -->
    <el-row :gutter="12" class="docker-summary">
      <el-col v-for="card in summaryCards" :key="card.key" :xs="12" :sm="6">
        <el-card shadow="never" class="summary-card">
          <div class="summary-card__value">{{ card.value }}</div>
          <div class="summary-card__label">{{ card.label }}</div>
          <div v-if="card.sub" class="summary-card__sub">{{ card.sub }}</div>
        </el-card>
      </el-col>
    </el-row>

    <!-- 图表 -->
    <el-card shadow="never" class="docker-section">
      <template #header>
        <div class="section-header">
          <span class="section-header__title">容器资源趋势</span>
          <el-radio-group v-model="chartRange" size="small" @change="loadCharts">
            <el-radio-button label="-30m">30 分钟</el-radio-button>
            <el-radio-button label="-1h">1 小时</el-radio-button>
            <el-radio-button label="-6h">6 小时</el-radio-button>
          </el-radio-group>
        </div>
      </template>
      <el-skeleton v-if="chartsLoading" :rows="4" animated />
      <el-row v-else :gutter="12">
        <el-col :xs="24" :lg="12" class="chart-cell">
          <div class="chart-block">
            <div class="chart-block__title">容器 CPU 使用率（Top 5）</div>
            <ECharts v-if="cpuChartHasData" :options="cpuChartOption" height="220px" />
            <el-empty v-else description="暂无数据" :image-size="52" />
          </div>
        </el-col>
        <el-col :xs="24" :lg="12" class="chart-cell">
          <div class="chart-block">
            <div class="chart-block__title">容器内存使用量（Top 5）</div>
            <ECharts v-if="memChartHasData" :options="memChartOption" height="220px" />
            <el-empty v-else description="暂无数据" :image-size="52" />
          </div>
        </el-col>
        <el-col :xs="24" :lg="12" class="chart-cell">
          <div class="chart-block">
            <div class="chart-block__title">容器网络带宽</div>
            <ECharts v-if="netChartHasData" :options="netChartOption" height="220px" />
            <el-empty v-else description="暂无数据" :image-size="52" />
          </div>
        </el-col>
      </el-row>
    </el-card>

    <!-- 容器列表 -->
    <el-card shadow="never" class="docker-section">
      <template #header>
        <div class="section-header">
          <span class="section-header__title">容器列表</span>
          <el-tag v-if="snapshot" size="small" type="info" effect="plain">
            共 {{ snapshot.summary.totalContainers }} 个容器
          </el-tag>
        </div>
      </template>
      <el-skeleton v-if="snapshotLoading" :rows="4" animated />
      <template v-else-if="containers.length">
        <el-table :data="containers" size="small" stripe>
          <el-table-column prop="name" label="容器名" min-width="140" show-overflow-tooltip />
          <el-table-column prop="image" label="镜像" min-width="180" show-overflow-tooltip />
          <el-table-column prop="state" label="状态" width="100">
            <template #default="{ row }">
              <el-tag size="small" :type="containerStateType(row.state)">
                {{ row.state || "未知" }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="CPU" width="90">
            <template #default="{ row }">
              {{ formatPercent(row.cpuUsage) }}
            </template>
          </el-table-column>
          <el-table-column label="内存" width="140">
            <template #default="{ row }">
              {{ formatBinary(row.memUsage) }} / {{ formatBinary(row.memLimit) }}
            </template>
          </el-table-column>
          <el-table-column label="内存使用率" width="100">
            <template #default="{ row }">
              <el-progress
                :percentage="clampPercent(row.memPercent)"
                :status="row.memPercent >= 90 ? 'exception' : undefined"
                :stroke-width="6"
                :show-text="true"
              />
            </template>
          </el-table-column>
          <el-table-column label="网络 IO" width="160">
            <template #default="{ row }">
              <div class="net-io">
                <span class="net-io__rx">↓ {{ formatByteRateUtil(row.netRx) }}</span>
                <span class="net-io__tx">↑ {{ formatByteRateUtil(row.netTx) }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="块设备 IO" width="160">
            <template #default="{ row }">
              <div class="net-io">
                <span class="net-io__rx">R {{ formatByteRateUtil(row.blkioRead) }}</span>
                <span class="net-io__tx">W {{ formatByteRateUtil(row.blkioWrite) }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column prop="restarts" label="重启" width="70">
            <template #default="{ row }">
              <span :class="row.restarts > 0 ? 'text-danger' : ''">{{ row.restarts }}</span>
            </template>
          </el-table-column>
        </el-table>
      </template>
      <el-empty
        v-else
        description="未检测到 Docker 数据，请检查该主机是否已部署 Docker 并启用 Telegraf docker 插件。"
      />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import MonitorAPI, {
  type DockerContainerStat,
  type DockerSnapshot,
  type MetricPoint,
} from "@/api/monitor";
import ECharts from "@/components/ECharts/index.vue";
import { formatBinarySize, formatByteRate as formatByteRateUtil } from "@/utils/format";
import { getCssVar } from "@/utils/theme";

defineOptions({ name: "DockerStatusPanel" });

const props = defineProps<{
  /** 服务器资产 ID */
  agentId: string;
}>();

const snapshotLoading = ref(false);
const chartsLoading = ref(false);
const snapshot = ref<DockerSnapshot | null>(null);
const chartRange = ref("-1h");

const chartMetrics = ref<Record<string, MetricPoint[]>>({});

/** 概览卡片数据。 */
const summaryCards = computed(() => {
  const s = snapshot.value?.summary;
  if (!s) return [];
  return [
    {
      key: "containers",
      value: `${s.runningContainers} / ${s.totalContainers}`,
      label: "运行中 / 总容器",
      sub: `暂停 ${s.pausedContainers} · 停止 ${s.stoppedContainers}`,
    },
    { key: "images", value: String(s.totalImages), label: "镜像数量", sub: "" },
    { key: "networks", value: String(s.totalNetworks), label: "网络数量", sub: "" },
    { key: "volumes", value: String(s.totalVolumes), label: "卷数量", sub: "" },
  ];
});

const containers = computed<DockerContainerStat[]>(() => snapshot.value?.containers ?? []);

/** 容器状态标签样式。 */
function containerStateType(state: string): "success" | "warning" | "danger" | "info" {
  switch (state) {
    case "running":
      return "success";
    case "paused":
      return "warning";
    case "restarting":
      return "warning";
    case "dead":
    case "exited":
      return "danger";
    default:
      return "info";
  }
}

function formatPercent(value: number): string {
  if (!Number.isFinite(value)) return "-";
  return `${value.toFixed(1)}%`;
}

function clampPercent(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(100, Math.round(value)));
}

function formatBinary(value: number): string {
  if (!Number.isFinite(value) || value < 0) return "-";
  return formatBinarySize(value);
}

/* ---------- 图表通用工具（与 ChartsPanel 对齐） ---------- */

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

function numberOrNaN(value: unknown): number {
  if (typeof value === "number") return Number.isFinite(value) ? value : NaN;
  if (typeof value === "string" && value.length) {
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : NaN;
  }
  return NaN;
}

function tagValue(point: MetricPoint, tagKey: string): string {
  const raw = point.tags?.[tagKey];
  if (raw == null) return "";
  return String(raw);
}

function tagFieldSeries(
  points: MetricPoint[],
  field: string,
  tagKey: string
): Record<string, Record<number, number>> {
  const result: Record<string, Record<number, number>> = {};
  points.forEach((point) => {
    if (point.field !== field) return;
    const value = numberOrNaN(point.value);
    if (!Number.isFinite(value)) return;
    const ts = new Date(point.time).getTime();
    if (!Number.isFinite(ts)) return;
    const tag = tagValue(point, tagKey) || "-";
    if (!result[tag]) result[tag] = {};
    result[tag][ts] = (result[tag][ts] ?? 0) + value;
  });
  return result;
}

function mergeTimes(...maps: Record<number, number>[]): number[] {
  const set = new Set<number>();
  maps.forEach((map) => Object.keys(map).forEach((ts) => set.add(Number(ts))));
  return [...set].sort((a, b) => a - b);
}

function toPoints(times: number[], source: Record<number, number>): (number | null)[] {
  return times.map((ts) => (typeof source[ts] === "number" ? source[ts] : null));
}

function formatTimeLabel(ts: number): string {
  const date = new Date(ts);
  const pad = (value: number) => value.toString().padStart(2, "0");
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function topTags(grouped: Record<string, Record<number, number>>, limit = 5): string[] {
  return Object.entries(grouped)
    .map(([tag, series]) => {
      const times = Object.keys(series).map(Number);
      const latest = times.length ? series[Math.max(...times)] : 0;
      return { tag, latest };
    })
    .sort((a, b) => b.latest - a.latest)
    .slice(0, limit)
    .map((item) => item.tag);
}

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
        typeof value === "number" && config.valueFormatter
          ? config.valueFormatter(value)
          : String(value),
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

/* ---------- 图表构建 ---------- */

const DOCKER_MEASUREMENTS = [
  "docker_container_cpu",
  "docker_container_mem",
  "docker_container_net",
];

const cpuChartHasData = computed(() => {
  const points = chartMetrics.value["docker_container_cpu"] ?? [];
  return points.some((p) => Number.isFinite(numberOrNaN(p.value)));
});

const memChartHasData = computed(() => {
  const points = chartMetrics.value["docker_container_mem"] ?? [];
  return points.some((p) => Number.isFinite(numberOrNaN(p.value)));
});

const netChartHasData = computed(() => {
  const points = chartMetrics.value["docker_container_net"] ?? [];
  return points.some((p) => Number.isFinite(numberOrNaN(p.value)));
});

const cpuChartOption = computed<EChartsCoreOption>(() => {
  const points = chartMetrics.value["docker_container_cpu"] ?? [];
  const grouped = tagFieldSeries(points, "usage_percent", "container_name");
  const tags = topTags(grouped);
  const times = mergeTimes(...tags.map((t) => grouped[t]));
  return lineOption({
    labels: times.map(formatTimeLabel),
    valueFormatter: (v: number) => `${v.toFixed(1)}%`,
    series: tags.map((tag, index) => ({
      name: tag,
      data: toPoints(times, grouped[tag]),
      color: paletteColor(index),
      area: index === 0,
    })),
  });
});

const memChartOption = computed<EChartsCoreOption>(() => {
  const points = chartMetrics.value["docker_container_mem"] ?? [];
  // 优先尝试 usage_percent；若不存在，用 usage / limit 自行计算
  const hasPercent = points.some((p) => p.field === "usage_percent");
  const field = hasPercent ? "usage_percent" : "usage";
  const grouped = tagFieldSeries(points, field, "container_name");
  const tags = topTags(grouped);
  const times = mergeTimes(...tags.map((t) => grouped[t]));

  let series: Array<{ name: string; data: (number | null)[]; color: string; area?: boolean }>;
  if (hasPercent) {
    series = tags.map((tag, index) => ({
      name: tag,
      data: toPoints(times, grouped[tag]),
      color: paletteColor(index),
      area: index === 0,
    }));
  } else {
    // 按 usage 字节展示
    series = tags.map((tag, index) => ({
      name: tag,
      data: toPoints(times, grouped[tag]),
      color: paletteColor(index),
      area: index === 0,
    }));
  }

  return lineOption({
    labels: times.map(formatTimeLabel),
    valueFormatter: hasPercent ? (v: number) => `${v.toFixed(1)}%` : formatBinarySize,
    series,
  });
});

const netChartOption = computed<EChartsCoreOption>(() => {
  const points = chartMetrics.value["docker_container_net"] ?? [];
  // 后端 aggregate=rate 已经把 rx_bytes / tx_bytes 转为每秒速率
  const rxGrouped = tagFieldSeries(points, "rx_bytes", "container_name");
  const txGrouped = tagFieldSeries(points, "tx_bytes", "container_name");
  const tags = topTags(rxGrouped);
  const times = mergeTimes(...tags.map((t) => rxGrouped[t]), ...tags.map((t) => txGrouped[t]));

  const series: Array<{ name: string; data: (number | null)[]; color: string; area?: boolean }> =
    [];
  tags.forEach((tag, index) => {
    const color = paletteColor(index);
    series.push({
      name: `${tag} 收`,
      data: toPoints(times, rxGrouped[tag] ?? {}),
      color,
      area: true,
    });
    series.push({
      name: `${tag} 发`,
      data: toPoints(times, txGrouped[tag] ?? {}),
      color: colorWithAlpha(color, 0.6),
    });
  });

  return lineOption({
    labels: times.map(formatTimeLabel),
    valueFormatter: formatByteRateUtil,
    series,
  });
});

/* ---------- 数据加载 ---------- */

async function loadSnapshot(): Promise<void> {
  snapshotLoading.value = true;
  try {
    snapshot.value = await MonitorAPI.getDockerStatus(props.agentId);
  } catch {
    snapshot.value = null;
  } finally {
    snapshotLoading.value = false;
  }
}

async function loadCharts(): Promise<void> {
  chartsLoading.value = true;
  try {
    const results = await Promise.all(
      DOCKER_MEASUREMENTS.map((measurement) => {
        const params: Record<string, string | number> = {
          measurement,
          start: chartRange.value,
          window: "1m",
          limit: 5000,
        };
        if (measurement === "docker_container_net") {
          params.aggregate = "rate";
          params.field = "rx_bytes,tx_bytes";
        } else if (measurement === "docker_container_cpu") {
          params.aggregate = "mean";
          params.field = "usage_percent";
        } else if (measurement === "docker_container_mem") {
          params.aggregate = "mean";
          params.field = "usage,limit,usage_percent";
        }
        return MonitorAPI.getMetrics(props.agentId, params).catch(() => [] as MetricPoint[]);
      })
    );
    const next: Record<string, MetricPoint[]> = {};
    DOCKER_MEASUREMENTS.forEach((m, i) => {
      next[m] = results[i] ?? [];
    });
    chartMetrics.value = next;
  } finally {
    chartsLoading.value = false;
  }
}

onMounted(() => {
  void loadSnapshot();
  void loadCharts();
});
</script>

<style scoped>
.docker-panel {
  padding-bottom: 16px;
}

.docker-summary {
  margin-bottom: 12px;
}

.summary-card {
  padding: 8px 4px;
  text-align: center;
}

.summary-card__value {
  font-size: 24px;
  font-weight: 700;
  line-height: 1.2;
  color: var(--el-color-primary);
}

.summary-card__label {
  margin-top: 6px;
  font-size: 13px;
  color: var(--el-text-color-regular);
}

.summary-card__sub {
  margin-top: 2px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.docker-section {
  margin-bottom: 12px;
}

.section-header {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
}

.section-header__title {
  font-size: 14px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.chart-cell {
  margin-bottom: 12px;
}

.chart-block {
  padding: 8px 4px 0;
}

.chart-block__title {
  margin-bottom: 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.net-io {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 12px;
}

.net-io__rx {
  color: var(--el-color-success);
}

.net-io__tx {
  color: var(--el-color-warning);
}

.text-danger {
  color: var(--el-color-danger);
}
</style>
