<template>
  <aside class="host-stats" :class="{ 'is-collapsed': collapsed }">
    <button
      class="hs-toggle"
      :title="collapsed ? '展开主机状态' : '收起主机状态'"
      @click="collapsed = !collapsed"
    >
      {{ collapsed ? "›" : "‹" }}
    </button>

    <div v-show="!collapsed" class="hs-body">
      <!-- 基础信息：来自 agents 表（agent 定期上报），不占 SSH 连接 -->
      <section class="hs-sec">
        <div class="hs-line">
          <span class="hs-k">主机</span>
          <span class="hs-v">{{ identity.ip || "-" }}</span>
        </div>
        <div class="hs-line">
          <span class="hs-k">操作系统</span>
          <span class="hs-v" :title="identity.osVersion">{{ osText }}</span>
        </div>
        <div class="hs-line">
          <span class="hs-k">系统架构</span>
          <span class="hs-v">{{ archText }}</span>
        </div>
        <div class="hs-line">
          <span class="hs-k">运行时间</span>
          <span class="hs-v">{{ formatDuration(uptimeSeconds) }}</span>
        </div>
      </section>

      <!-- CPU：利用率 + 负载。负载用 1/5/15 分钟三档，与截图口径一致 -->
      <section class="hs-sec">
        <div class="hs-head">
          <span class="hs-label">CPU</span>
          <span class="hs-metric">{{ cpuText }}</span>
        </div>
        <div class="hs-bar" :class="barLevel(cpuPercent)">
          <i :style="{ width: barWidth(cpuPercent) }" />
        </div>
        <div class="hs-loads">
          <span>1m {{ loadText(snapshot?.load.load1) }}</span>
          <span>5m {{ loadText(snapshot?.load.load5) }}</span>
          <span>15m {{ loadText(snapshot?.load.load15) }}</span>
        </div>
        <div class="hs-line hs-line--sub">
          <span class="hs-k">核心数</span>
          <span class="hs-v">{{ cpuCores || "-" }}</span>
        </div>
      </section>

      <!-- 内存：物理内存与交换分区 -->
      <section class="hs-sec">
        <div class="hs-line">
          <span class="hs-k">物理内存</span>
          <span class="hs-v">
            {{ usedOverTotal(snapshot?.memory.usedBytes, snapshot?.memory.totalBytes) }}
          </span>
        </div>
        <div class="hs-bar" :class="barLevel(snapshot?.memory.usedPercent)">
          <i :style="{ width: barWidth(snapshot?.memory.usedPercent) }" />
        </div>
        <div class="hs-line">
          <span class="hs-k">交换内存</span>
          <span class="hs-v">
            {{ usedOverTotal(snapshot?.swap.usedBytes, snapshot?.swap.totalBytes) }}
          </span>
        </div>
        <div class="hs-bar" :class="barLevel(snapshot?.swap.usedPercent)">
          <i :style="{ width: barWidth(snapshot?.swap.usedPercent) }" />
        </div>
      </section>

      <!-- 网卡：顶部为全部网卡合计，展开看每张网卡 -->
      <section class="hs-sec">
        <div class="hs-rates">
          <div class="hs-rate">
            <span class="hs-k">发送速率</span>
            <span class="hs-rate-v">{{ formatRate(netTotal.up) }}</span>
          </div>
          <div class="hs-rate">
            <span class="hs-k">接收速率</span>
            <span class="hs-rate-v">{{ formatRate(netTotal.down) }}</span>
          </div>
        </div>
        <button class="hs-more" @click="showNetworks = !showNetworks">
          <span class="hs-caret">{{ showNetworks ? "▾" : "▸" }}</span>
          全部网卡 ({{ networks.length }})
        </button>
        <ul v-show="showNetworks" class="hs-list">
          <li v-for="nic in networks" :key="nic.name">
            <span class="hs-name" :title="nic.name">{{ nic.name }}</span>
            <span class="hs-num">↑{{ formatRate(nic.upBytesPerSec) }}</span>
            <span class="hs-num">↓{{ formatRate(nic.downBytesPerSec) }}</span>
          </li>
        </ul>
      </section>

      <!-- 磁盘：合计只统计「真实文件系统」，展开列出全部挂载点 -->
      <section class="hs-sec">
        <div class="hs-line">
          <span class="hs-k">磁盘</span>
          <span class="hs-v">{{ usedOverTotal(diskUsed, diskTotal) }}</span>
        </div>
        <div class="hs-bar" :class="barLevel(diskPercent)">
          <i :style="{ width: barWidth(diskPercent) }" />
        </div>
        <button class="hs-more" @click="showDisks = !showDisks">
          <span class="hs-caret">{{ showDisks ? "▾" : "▸" }}</span>
          全部磁盘 ({{ disks.length }})
        </button>
        <ul v-show="showDisks" class="hs-list">
          <li v-for="disk in disks" :key="disk.path">
            <span class="hs-name" :title="`${disk.path}（${disk.fstype}）`">{{ disk.path }}</span>
            <span class="hs-num">{{ usedOverTotal(disk.usedBytes, disk.totalBytes) }}</span>
          </li>
        </ul>
      </section>

      <!-- 时区与时钟：面板里唯一必须走 SSH 实时采集的部分，因此给它单独一个手动刷新入口 -->
      <section class="hs-sec">
        <div class="hs-head">
          <span class="hs-label">时区 / 时钟</span>
          <button
            class="hs-refresh"
            :disabled="clockLoading"
            title="重新采集（会新建一条 SSH 连接）"
            @click="loadClock"
          >
            <el-icon :class="{ 'is-loading': clockLoading }"><Refresh /></el-icon>
          </button>
        </div>
        <template v-if="clock && !clock.supported">
          <div class="hs-note">{{ clock.reason || "该主机暂不支持采集时区与时钟" }}</div>
        </template>
        <template v-else>
          <div class="hs-line">
            <span class="hs-k">时区</span>
            <span class="hs-v">{{ clock ? clock.timezone || "未知" : "-" }}</span>
          </div>
          <div class="hs-line">
            <span class="hs-k">时钟</span>
            <span class="hs-v">{{ remoteClockText }}</span>
          </div>
          <div class="hs-line">
            <span class="hs-k">时钟偏移</span>
            <span class="hs-v">{{ clock ? formatOffset(clock.offsetSeconds) : "-" }}</span>
          </div>
          <div v-if="clock" class="hs-note">
            偏移为估算值（本次采样往返 {{ clock.roundTripMs }}ms，误差约 ±{{
              Math.ceil(clock.roundTripMs / 2)
            }}ms）
          </div>
        </template>
      </section>
    </div>

    <div v-show="!collapsed" class="hs-foot">
      <button class="hs-open" :disabled="loading" @click="openFullMonitor">
        <el-icon><Monitor /></el-icon>
        打开完整监控
      </button>
      <div v-if="stale" class="hs-note hs-note--warn">
        {{ pollStopped ? "数据获取失败，已暂停自动刷新" : "最近一次刷新失败，正在重试…" }}
      </div>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { Monitor, Refresh } from "@element-plus/icons-vue";

import MonitorAPI from "@/api/monitor";
import type {
  MonitorDiskSnapshot,
  MonitorHostClock,
  MonitorNetworkSnapshot,
  MonitorSnapshot,
} from "@/api/monitor";

defineOptions({ name: "MonitorHostStatsPanel" });

const props = defineProps<{
  /** agentId 主机标识。 */
  agentId: string;
}>();

/**
 * snapshotIntervalMs 快照轮询周期。
 *
 * 取 10 秒是因为 Telegraf 的采集周期就是 10 秒（net/netstat 更是 30 秒）——
 * 比它更快只会重复查回同一份数据，白白增加 InfluxDB 压力。
 */
const snapshotIntervalMs = 10_000;

/**
 * clockIntervalMs 时钟轮询周期。
 *
 * 从 1 分钟拉长到 5 分钟：钟面本身已经靠 nowTick 在本地走字（以 clockFetchedAt 起算），
 * 每分钟一次的 SSH 只为了校正几十毫秒的偏移，而 NTP 校时很罕见——5 分钟足够。
 * 这是整个面板里最贵的一次往返（其余数据都来自 InfluxDB，不建 SSH 连接）。
 * 需要立刻校正时用「时区 / 时钟」旁的刷新按钮，或把标签页切走再切回来。
 */
const clockIntervalMs = 300_000;

/** maxConsecutiveFailures 连续失败多少次后停止轮询（避免全局错误提示刷屏）。 */
const maxConsecutiveFailures = 3;

/**
 * pseudoFileSystems 汇总磁盘时要排除的伪文件系统。
 *
 * df 会把这些也算成"挂载点"（一个典型的 Ubuntu 有二十多个），把它们计进磁盘总量没有意义，
 * 还会让容量凭空翻倍。展开的「全部磁盘」里仍然完整展示。
 */
const pseudoFileSystems = new Set([
  "tmpfs",
  "devtmpfs",
  "devfs",
  "ramfs",
  "squashfs",
  "overlay",
  "overlayfs",
  "proc",
  "sysfs",
  "cgroup",
  "cgroup2",
  "debugfs",
  "tracefs",
  "securityfs",
  "mqueue",
  "hugetlbfs",
  "fusectl",
  "configfs",
  "binfmt_misc",
  "nsfs",
  "pstore",
  "bpf",
  "efivarfs",
  "autofs",
  "none",
]);

const collapsed = ref(false);
const showNetworks = ref(false);
const showDisks = ref(false);
const stale = ref(false);
const pollStopped = ref(false);

const snapshot = ref<MonitorSnapshot>();
const clock = ref<MonitorHostClock>();
/** clockLoading 时钟采集进行中：只让刷新按钮转圈，避免整面板 loading。 */
const clockLoading = ref(false);
/** clockFetchedAt 取到时钟时的本地时间，用于让远端钟面继续走字。 */
const clockFetchedAt = ref(0);
/** nowTick 每秒更新一次，驱动钟面渲染。 */
const nowTick = ref(Date.now());

/** identity 来自 agents 表（agent 上报），无需 SSH。 */
const identity = reactive({ ip: "", osVersion: "", architecture: "", uptimeSeconds: 0 });

let snapshotTimer: number | undefined;
let clockTimer: number | undefined;
let tickerTimer: number | undefined;
let consecutiveFailures = 0;

/* ------------------------------------------------------------------ 派生数据 */

/** cpuPercent CPU 总利用率；该主机未采集 CPU 指标时为 undefined。 */
const cpuPercent = computed(() =>
  snapshot.value?.cpu.source ? snapshot.value.cpu.total : undefined
);

/** cpuText CPU 展示文本。 */
const cpuText = computed(() =>
  cpuPercent.value === undefined ? "-" : `${cpuPercent.value.toFixed(1)}%`
);

/** cpuCores 逻辑核数（优先取快照，回落到 agents 表）。 */
const cpuCores = computed(() => snapshot.value?.load.cpuCores || 0);

/** uptimeSeconds 运行时长（优先取快照，回落到 agents 表）。 */
const uptimeSeconds = computed(() => snapshot.value?.load.uptimeSeconds || identity.uptimeSeconds);

/**
 * osText 发行版名称，如 Ubuntu 20.04.3 LTS。
 *
 * 只认 SSH 探测回来的 PRETTY_NAME：agents 表的 osVersion 存的是内核串
 * （"Linux 5.15.0-139-generic"），拿它当「操作系统」展示是错的。
 * 因此探不到时宁可显示短横线——内核串放在 title 里，悬停仍可看到。
 */
const osText = computed(() => clock.value?.osName || "-");

/** archText 系统架构：优先取远端 uname -m（x86_64），回落到 agents 表的 GOARCH（amd64）。 */
const archText = computed(() => clock.value?.machine || identity.architecture || "-");

/** networks 网卡列表（后端已按上下行合计倒序）。 */
const networks = computed<MonitorNetworkSnapshot[]>(() => snapshot.value?.networks ?? []);

/** disks 挂载点列表（后端已按使用率倒序）。 */
const disks = computed<MonitorDiskSnapshot[]>(() => snapshot.value?.disks ?? []);

/** netTotal 全部网卡的上下行合计。 */
const netTotal = computed(() =>
  networks.value.reduce(
    (total, nic) => ({
      up: total.up + (nic.upBytesPerSec || 0),
      down: total.down + (nic.downBytesPerSec || 0),
    }),
    { up: 0, down: 0 }
  )
);

/** realDisks 用于合计的真实文件系统：按设备去重，避免同一设备多挂载点重复计数。 */
const realDisks = computed(() => {
  const seen = new Set<string>();
  return disks.value.filter((disk) => {
    if (pseudoFileSystems.has((disk.fstype || "").toLowerCase())) return false;
    // 同一块设备（如 / 与 /boot 之外的同设备 bind mount）只统计一次。
    const key = disk.device || disk.path;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
});

const diskTotal = computed(() =>
  realDisks.value.reduce((sum, disk) => sum + (disk.totalBytes || 0), 0)
);
const diskUsed = computed(() =>
  realDisks.value.reduce((sum, disk) => sum + (disk.usedBytes || 0), 0)
);
const diskPercent = computed(() =>
  diskTotal.value > 0 ? (diskUsed.value / diskTotal.value) * 100 : undefined
);

/** remoteClockText 目标机上的钟面时间（HH:mm:ss），随本地计时器走字。 */
const remoteClockText = computed(() => {
  const value = clock.value;
  if (!value?.supported || !value.remoteEpoch) return "--:--:--";
  // 远端时间 = 取到的时刻 + 已经过去的本地时间；再叠加远端自己的 UTC 偏移，
  // 得到目标机上的钟面——换成本机时区会把这个信息抹掉。
  const elapsed = (nowTick.value - clockFetchedAt.value) / 1000;
  const seconds = Math.floor(value.remoteEpoch + elapsed + utcOffsetSeconds(value.utcOffset));
  const daySeconds = ((seconds % 86400) + 86400) % 86400;
  const hh = String(Math.floor(daySeconds / 3600)).padStart(2, "0");
  const mm = String(Math.floor((daySeconds % 3600) / 60)).padStart(2, "0");
  const ss = String(daySeconds % 60).padStart(2, "0");
  return `${hh}:${mm}:${ss}`;
});

/** loading 是否正在刷新（仅用于禁用按钮，不做遮罩：轮询时遮挡内容反而影响查看）。 */
const loading = computed(() => false);

/* ------------------------------------------------------------------ 格式化 */

/** utcOffsetSeconds 把 +0800 这类偏移换算为秒数。 */
function utcOffsetSeconds(raw: string): number {
  if (!/^[+-][0-9]{4}$/.test(raw || "")) return 0;
  const sign = raw[0] === "-" ? -1 : 1;
  return sign * (Number(raw.slice(1, 3)) * 3600 + Number(raw.slice(3, 5)) * 60);
}

/** formatBytes 把字节数格式化为可读文本；0 显示为 0 B 而不是短横线（速率里 0 是有意义的）。 */
function formatBytes(bytes?: number): string {
  if (bytes === undefined || bytes === null || Number.isNaN(bytes)) return "-";
  if (bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let value = bytes;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index += 1;
  }
  return `${value.toFixed(index === 0 ? 0 : 1)} ${units[index]}`;
}

/** formatRate 把字节/秒格式化为速率文本。 */
function formatRate(bytesPerSec?: number): string {
  const text = formatBytes(bytesPerSec);
  return text === "-" ? "-" : `${text}/s`;
}

/** usedOverTotal 拼接「已用 / 总量」。 */
function usedOverTotal(used?: number, total?: number): string {
  if (total === undefined || total <= 0) return "-";
  return `${formatBytes(used)} / ${formatBytes(total)}`;
}

/** formatDuration 把秒数格式化为「3d 4h / 3h 17m / 12m」。 */
function formatDuration(seconds?: number): string {
  if (!seconds || seconds <= 0) return "-";
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  return `${minutes}m`;
}

/** loadText 负载保留两位小数。 */
function loadText(value?: number): string {
  return typeof value === "number" ? value.toFixed(2) : "-";
}

/** formatOffset 时钟偏移：小于 1 秒用毫秒表示，读数更直观。 */
function formatOffset(seconds: number): string {
  const sign = seconds < 0 ? "-" : seconds > 0 ? "+" : "";
  const abs = Math.abs(seconds);
  if (abs < 0.001) return "0ms";
  if (abs < 1) return `${sign}${Math.round(abs * 1000)}ms`;
  return `${sign}${abs.toFixed(1)}s`;
}

/** barWidth 把百分比约束到 0~100 并转成 CSS 宽度。 */
function barWidth(percent?: number): string {
  if (percent === undefined || Number.isNaN(percent)) return "0%";
  return `${Math.min(100, Math.max(0, percent))}%`;
}

/** barLevel 按水位给出进度条配色，阈值与资源告警保持一致（85 警告 / 95 严重）。 */
function barLevel(percent?: number): string {
  if (percent === undefined) return "";
  if (percent >= 95) return "is-crit";
  if (percent >= 85) return "is-warn";
  return "";
}

/* ------------------------------------------------------------------ 数据加载 */

/** loadIdentity 拉取主机静态信息（一次即可，不会变化）。 */
async function loadIdentity(): Promise<void> {
  try {
    const detail = await MonitorAPI.getAgent(props.agentId);
    identity.ip = detail.agent.currentIp || "";
    identity.osVersion = detail.agent.osVersion || detail.agent.os || "";
    identity.architecture = detail.agent.architecture || "";
    identity.uptimeSeconds = detail.agent.systemUptimeSeconds || 0;
  } catch {
    // 请求拦截器已给出提示；这里保留空值，界面显示短横线即可。
  }
}

/** loadSnapshot 拉取主机概况快照（CPU / 内存 / 磁盘 / 网卡）。 */
async function loadSnapshot(): Promise<void> {
  try {
    snapshot.value = await MonitorAPI.getAgentSnapshot(props.agentId);
    noteSuccess();
  } catch {
    noteFailure();
  }
}

/**
 * loadClock 拉取时区与时钟（SSH 实时，仅 Linux）。
 *
 * 重复调用直接忽略：这是面板里最贵的一次请求（要建一条 SSH 连接），
 * 而定时轮询、切回前台、手动点刷新三个来源都可能撞在一起。
 */
async function loadClock(): Promise<void> {
  if (clockLoading.value) return;
  clockLoading.value = true;
  try {
    clock.value = await MonitorAPI.getAgentClock(props.agentId);
    clockFetchedAt.value = Date.now();
    noteSuccess();
  } catch {
    noteFailure();
  } finally {
    clockLoading.value = false;
  }
}

/** noteSuccess 记录一次成功，恢复轮询条件。 */
function noteSuccess(): void {
  consecutiveFailures = 0;
  stale.value = false;
}

/**
 * noteFailure 记录一次失败并做退避。
 *
 * 为什么需要退避：请求拦截器在每次失败时都会弹全局错误提示（它没有"静默"开关），
 * 若一直按 10 秒轮询，主机离线时会把界面刷成一片错误弹窗。
 * 这里连续失败到阈值就停表，并在面板底部说明原因。
 */
function noteFailure(): void {
  stale.value = true;
  consecutiveFailures += 1;
  if (consecutiveFailures >= maxConsecutiveFailures && !pollStopped.value) {
    pollStopped.value = true;
    stopTimers();
  }
}

/* ------------------------------------------------------------------ 轮询控制 */

/** startTimers 启动轮询与钟面计时器（幂等：重复调用不会叠加定时器）。 */
function startTimers(): void {
  stopTimers();
  pollStopped.value = false;
  consecutiveFailures = 0;
  snapshotTimer = window.setInterval(() => void loadSnapshot(), snapshotIntervalMs);
  clockTimer = window.setInterval(() => void loadClock(), clockIntervalMs);
  tickerTimer = window.setInterval(() => (nowTick.value = Date.now()), 1000);
}

/** stopTimers 停止全部定时器。 */
function stopTimers(): void {
  if (snapshotTimer !== undefined) window.clearInterval(snapshotTimer);
  if (clockTimer !== undefined) window.clearInterval(clockTimer);
  if (tickerTimer !== undefined) window.clearInterval(tickerTimer);
  snapshotTimer = undefined;
  clockTimer = undefined;
  tickerTimer = undefined;
}

/** openFullMonitor 在新标签页打开该服务器的完整监控详情。 */
function openFullMonitor(): void {
  // 用新标签页而不是同页跳转：控制台可能以全屏弹窗承载，直接改 hash 会把弹窗背后的
  // 页面换掉，关掉弹窗后用户会发现自己"迷路"了。
  const base = `${location.origin}${location.pathname}`;
  window.open(`${base}#/monitor/agents/${encodeURIComponent(props.agentId)}`, "_blank");
}

/* ------------------------------------------------------------------ 生命周期 */

/** refresh 清空状态并重新加载全部数据（供主机切换与重试使用）。 */
function refresh(): void {
  snapshot.value = undefined;
  clock.value = undefined;
  stale.value = false;
  void loadIdentity();
  void loadSnapshot();
  void loadClock();
  startTimers();
}

onMounted(() => {
  refresh();
  // 标签页切到后台就停表：没人看的时候不该继续查 InfluxDB、更不该反复建 SSH 连接。
  document.addEventListener("visibilitychange", onVisibilityChange);
});

onBeforeUnmount(() => {
  stopTimers();
  document.removeEventListener("visibilitychange", onVisibilityChange);
});

watch(() => props.agentId, refresh);

/** onVisibilityChange 按页面可见性启停轮询。 */
function onVisibilityChange(): void {
  if (document.hidden) {
    stopTimers();
    return;
  }
  // 回到前台时立即取一次，避免看到的是停表前的旧值。
  void loadSnapshot();
  // 时钟变化极慢，但既然已经付了「回到前台」这个触发点，顺手校正一次偏移，
  // 免得把周期拉长到 5 分钟后，偏移要等满 5 分钟才更新。
  void loadClock();
  startTimers();
}
</script>

<style scoped>
.host-stats {
  position: relative;
  display: flex;
  flex-shrink: 0;
  flex-direction: column;
  width: 250px;
  overflow: hidden;
  font-size: 12px;
  color: #ccc;
  background: #141414;
  border-right: 1px solid #333;
}
.host-stats.is-collapsed {
  width: 26px;
}
.hs-toggle {
  position: absolute;
  top: 4px;
  right: 4px;
  z-index: 1;
  width: 18px;
  height: 18px;
  padding: 0;
  font-size: 14px;
  line-height: 1;
  color: #8a8a8a;
  cursor: pointer;
  background: none;
  border: none;
}
.hs-toggle:hover {
  color: #4da3ff;
}
.hs-body {
  flex: 1;
  min-height: 0;
  padding: 6px 10px 0;
  overflow-x: hidden;
  overflow-y: auto;
}
.hs-sec {
  padding: 8px 0;
  border-bottom: 1px solid #262626;
}
.hs-sec:last-of-type {
  border-bottom: none;
}
.hs-line {
  display: flex;
  gap: 8px;
  justify-content: space-between;
  line-height: 20px;
}
.hs-line--sub {
  margin-top: 4px;
}
.hs-k {
  flex-shrink: 0;
  color: #8a8a8a;
}
.hs-v {
  overflow: hidden;
  text-overflow: ellipsis;
  color: #e0e0e0;
  white-space: nowrap;
}
.hs-muted {
  color: #8a8a8a;
}
.hs-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  margin-bottom: 6px;
}
.hs-label {
  color: #8a8a8a;
  letter-spacing: 0.5px;
}
.hs-metric {
  font-size: 14px;
  font-weight: 600;
  color: #4da3ff;
}
/* 时钟的手动刷新入口：面板里唯一走 SSH 的一节，给它一个按需重采的按钮。
   align-self 用 center 抵消 .hs-head 的 baseline（图标按基线对齐会偏下）。 */
.hs-refresh {
  display: inline-flex;
  align-items: center;
  align-self: center;
  padding: 0;
  font-size: 13px;
  color: #8a8a8a;
  cursor: pointer;
  background: none;
  border: none;
}
.hs-refresh:hover:not(:disabled) {
  color: #4da3ff;
}
.hs-refresh:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}
.hs-refresh .is-loading {
  animation: hs-spin 1s linear infinite;
}
@keyframes hs-spin {
  to {
    transform: rotate(360deg);
  }
}
.hs-bar {
  height: 4px;
  margin-bottom: 6px;
  overflow: hidden;
  background: #2a2a2a;
  border-radius: 2px;
}
.hs-bar > i {
  display: block;
  height: 100%;
  background: #4da3ff;
  transition: width 0.3s;
}
.hs-bar.is-warn > i {
  background: #e6a23c;
}
.hs-bar.is-crit > i {
  background: #f56c6c;
}
.hs-loads {
  display: flex;
  gap: 10px;
  color: #9a9a9a;
}
.hs-rates {
  display: flex;
  gap: 8px;
  justify-content: space-between;
}
.hs-rate {
  display: flex;
  flex-direction: column;
  line-height: 18px;
}
.hs-rate-v {
  color: #e0e0e0;
}
.hs-more {
  display: block;
  width: 100%;
  padding: 4px 0 0;
  font-size: 12px;
  color: #8a8a8a;
  text-align: left;
  cursor: pointer;
  background: none;
  border: none;
}
.hs-more:hover {
  color: #4da3ff;
}
.hs-caret {
  display: inline-block;
  width: 10px;
}
.hs-list {
  max-height: 168px;
  padding: 0;
  margin: 4px 0 0;
  overflow-y: auto;
  list-style: none;
}
.hs-list li {
  display: flex;
  gap: 8px;
  justify-content: space-between;
  line-height: 18px;
}
.hs-name {
  overflow: hidden;
  text-overflow: ellipsis;
  color: #bdbdbd;
  white-space: nowrap;
}
.hs-num {
  flex-shrink: 0;
  color: #8a8a8a;
}
.hs-note {
  font-size: 11px;
  line-height: 16px;
  color: #6f6f6f;
}
.hs-note--warn {
  margin-top: 6px;
  color: #e6a23c;
}
.hs-foot {
  flex-shrink: 0;
  padding: 8px 10px;
  border-top: 1px solid #262626;
}
.hs-open {
  display: flex;
  gap: 6px;
  align-items: center;
  justify-content: center;
  width: 100%;
  padding: 6px 0;
  font-size: 12px;
  color: #ccc;
  cursor: pointer;
  background: #1f1f1f;
  border: 1px solid #333;
  border-radius: 4px;
}
.hs-open:hover {
  color: #4da3ff;
  border-color: #4da3ff;
}
</style>
