<template>
  <el-drawer
    :model-value="modelValue"
    title="告警详情"
    size="720px"
    @update:model-value="(value: boolean) => emit('update:modelValue', value)"
    @open="load"
  >
    <div v-loading="loading" class="detail-body">
      <template v-if="detail">
        <el-descriptions :column="2" size="small" border>
          <el-descriptions-item label="主机">{{ detail.alert.agentId }}</el-descriptions-item>
          <el-descriptions-item label="状态">
            <el-tag :type="stateTagType(detail.alert.state)">{{ detail.alert.state }}</el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="指标">
            {{ report?.metric.name || detail.alert.metricKey || "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="当前值">
            {{ detail.alert.currentValue }}{{ report?.metric.unit || "" }}
            <span v-if="detail.alert.targetId" class="dim">（{{ detail.alert.targetId }}）</span>
          </el-descriptions-item>
          <el-descriptions-item label="首次触发">
            {{ formatTime(detail.alert.firstFiredAt) }}
          </el-descriptions-item>
          <el-descriptions-item label="恢复时间">
            {{ detail.alert.recoveredAt ? formatTime(detail.alert.recoveredAt) : "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="规则来源">
            {{ sourceLabel(report?.ruleSource) }}
          </el-descriptions-item>
          <el-descriptions-item label="已确认">
            {{ detail.alert.acknowledged ? "是" : "否" }}
          </el-descriptions-item>
        </el-descriptions>

        <template v-if="report">
          <div class="section-title">判定依据</div>
          <el-descriptions :column="2" size="small" border>
            <el-descriptions-item label="命中阈值">
              {{ report.metric.threshold }}{{ report.metric.unit }}
            </el-descriptions-item>
            <el-descriptions-item label="生效阈值">
              警告 {{ report.metric.warning }} / 严重 {{ report.metric.critical
              }}{{ report.metric.unit }}
            </el-descriptions-item>
            <el-descriptions-item label="窗口超标点">
              {{ report.metric.breachPoints }}/{{ report.metric.totalPoints }} （{{
                Math.round(report.metric.breachRatio * 100)
              }}%）
            </el-descriptions-item>
            <el-descriptions-item label="已持续">
              {{ formatDuration(report.metric.sustainedSeconds) }}
            </el-descriptions-item>
            <el-descriptions-item label="判定口径" :span="2">
              {{ report.metric.explain }}
            </el-descriptions-item>
            <el-descriptions-item v-if="report.cpuDetail" label="CPU 明细" :span="2">
              user {{ report.cpuDetail.user }}% · system {{ report.cpuDetail.system }}% · iowait
              {{ report.cpuDetail.iowait }}%
            </el-descriptions-item>
          </el-descriptions>

          <div class="section-title">进程归因</div>
          <el-table :data="report.attribution || []" size="small" stripe>
            <el-table-column type="index" label="#" width="46" />
            <el-table-column prop="process" label="进程" min-width="150" />
            <el-table-column label="CPU 占比" width="110">
              <template #default="{ row }">{{ row.cpuPercent.toFixed(1) }}%</template>
            </el-table-column>
            <el-table-column label="内存 RSS" width="120">
              <template #default="{ row }">{{ formatMB(row.memoryRssMb) }}</template>
            </el-table-column>
            <el-table-column prop="user" label="属主" width="100">
              <template #default="{ row }">{{ row.user || "-" }}</template>
            </el-table-column>
          </el-table>
          <div v-if="attributionSource" class="dim">
            数据来源：{{
              attributionSource === "procstat" ? "进程级采集（procstat）" : "心跳进程内存快照"
            }}
            <template v-if="attributionSource === 'heartbeat'">
              —— 未启用进程级采集时只能给出内存维度，CPU 占比为空
            </template>
          </div>

          <div class="section-title">系统上下文</div>
          <el-descriptions :column="2" size="small" border>
            <el-descriptions-item label="load1（核数倍数）">
              {{ report.context.load1 }}（{{ report.context.cpuCores }} 核，{{
                report.context.loadPerCore.toFixed(2)
              }}
              倍）
            </el-descriptions-item>
            <el-descriptions-item label="内存利用率">
              {{ report.context.memoryUsedPercent.toFixed(1) }}%
            </el-descriptions-item>
            <el-descriptions-item v-if="report.context.swapUsedPercent" label="swap 使用率">
              {{ report.context.swapUsedPercent.toFixed(1) }}%
            </el-descriptions-item>
            <el-descriptions-item label="进程总数">
              {{ report.context.processCount ?? "-" }}
            </el-descriptions-item>
          </el-descriptions>

          <template v-if="(report.correlated || []).length > 0">
            <div class="section-title">同机关联指标</div>
            <div class="correlated">
              <el-tag
                v-for="item in report.correlated"
                :key="item"
                size="small"
                :type="correlatedTagType(item)"
                class="correlated-tag"
              >
                {{ item }}
              </el-tag>
            </div>
          </template>
        </template>

        <div class="section-title">状态流转</div>
        <el-timeline>
          <el-timeline-item
            v-for="event in pagedEvents"
            :key="event.id"
            :timestamp="formatTime(event.createdAt)"
            :type="timelineType(event.toState)"
          >
            <div class="event-line">
              <el-tag size="small" :type="stateTagType(event.toState)">
                {{ eventLabel(event.event) }}
              </el-tag>
              <span class="dim">
                {{ event.fromState }} → {{ event.toState }}，值 {{ event.value }}
              </span>
            </div>
          </el-timeline-item>
        </el-timeline>
        <el-pagination
          v-model:current-page="eventPage"
          class="event-pagination"
          :page-size="EVENT_PAGE_SIZE"
          :total="detail.events.length"
          :pager-count="5"
          layout="prev, pager, next"
          small
          hide-on-single-page
        />
      </template>
    </div>

    <template #footer>
      <el-button :disabled="!alertId" @click="aiVisible = true">AI 分析</el-button>
      <el-button
        v-if="detail && !detail.alert.closedAt"
        type="primary"
        :loading="acking"
        @click="handleAck"
      >
        确认并结束
      </el-button>
      <el-button @click="emit('update:modelValue', false)">关闭</el-button>
    </template>

    <!-- AI 告警分析弹窗：append-to-body 保证盖住抽屉遮罩 -->
    <AlertAiAnalysisDialog v-model="aiVisible" :alert-id="alertId" />
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";

import MonitorAPI, { type AlertDetail, type AlertReport } from "@/api/monitor";
import AlertAiAnalysisDialog from "./AlertAiAnalysisDialog.vue";

defineOptions({ name: "AlertDetailDrawer" });

const props = defineProps<{
  /** 抽屉显隐（v-model） */
  modelValue: boolean;
  /** 告警主键 */
  alertId: number;
}>();

const emit = defineEmits<{
  (event: "update:modelValue", value: boolean): void;
  (event: "acked"): void;
}>();

const loading = ref(false);
const acking = ref(false);
const detail = ref<AlertDetail | null>(null);
/** aiVisible AI 告警分析弹窗显隐。 */
const aiVisible = ref(false);

/** EVENT_PAGE_SIZE 状态流转每页条数。 */
const EVENT_PAGE_SIZE = 5;
const eventPage = ref(1);

/** pagedEvents 当前页的流转事件（前端分页，详情接口一次返回全部）。 */
const pagedEvents = computed(() => {
  const events = detail.value?.events ?? [];
  const start = (eventPage.value - 1) * EVENT_PAGE_SIZE;
  return events.slice(start, start + EVENT_PAGE_SIZE);
});

/** report 解析 detailsJson，得到归因与上下文快照；解析失败时返回 null。 */
const report = computed<AlertReport | null>(() => {
  const raw = detail.value?.alert?.detailsJson;
  if (!raw) return null;
  try {
    return JSON.parse(raw) as AlertReport;
  } catch {
    return null;
  }
});

/** attributionSource 返回归因数据来源（procstat / heartbeat）。 */
const attributionSource = computed(() => report.value?.attribution?.[0]?.source ?? "");

/** load 拉取告警详情。 */
async function load(): Promise<void> {
  if (!props.alertId) return;
  loading.value = true;
  try {
    detail.value = await MonitorAPI.getAlertDetail(props.alertId);
    // 换一条告警重新打开时回到第一页。
    eventPage.value = 1;
  } finally {
    loading.value = false;
  }
}

/**
 * handleAck 人工确认并结束告警。
 *
 * 确认即关闭：结束后这条记录不再重申，后端同时结束对应的告警周期并进入恢复冷却期。
 * 冷却期过后指标仍超限，会重新产生**一条全新告警**（首次触发时间与重申次数都重新计算，
 * 不会叠加到刚结束的这条记录上）——所以这里先做一次确认，避免误点后
 * 让人误以为「已经处理完了、不会再提醒」。
 */
async function handleAck(): Promise<void> {
  const confirmed = await ElMessageBox.confirm(
    "确认后这条告警将结束、不再重申。若指标仍未恢复，冷却期（规则里的「恢复冷却」，默认 10 分钟）过后会重新产生一条全新告警，时间与重申次数重新计算。",
    "确认并结束告警",
    { type: "warning", confirmButtonText: "确认并结束", cancelButtonText: "取消" }
  )
    .then(() => true)
    .catch(() => false);
  if (!confirmed) return;

  acking.value = true;
  try {
    await MonitorAPI.ackAlert(props.alertId);
    ElMessage.success("已确认，该告警结束");
    await load();
    emit("acked");
  } finally {
    acking.value = false;
  }
}

/** correlatedTagType 把同机关联指标文案映射为标签样式：正常用绿色、报警用红色。 */
function correlatedTagType(label: string): "success" | "danger" {
  // 后端把关联指标压成了「名称 状态 [值]」的文案（见 resourcealert 的 correlatedFor），
  // 级别没有独立字段，所以这里按文字判断。当前状态词只有「正常 / 警告 / 严重」三种，
  // 但判断写成「只有明确正常才算绿」：将来后端若新增状态词，宁可显示成红色被注意到，
  // 也不要因为漏判而把异常指标显示成正常的绿色。
  return label.includes("正常") ? "success" : "danger";
}

/** eventLabel 返回流转事件的中文说明。 */
function eventLabel(event: string): string {
  switch (event) {
    case "fired":
      return "触发";
    case "upgraded":
      return "升级";
    case "downgraded":
      return "降级";
    case "recovered":
      return "恢复";
    case "repeated":
      return "持续";
    default:
      return event;
  }
}

/** sourceLabel 返回规则来源的中文说明。 */
function sourceLabel(source?: string): string {
  switch (source) {
    case "agent":
      return "单机覆盖";
    case "role":
      return "角色规则";
    case "global":
      return "全局默认";
    default:
      return "-";
  }
}

/** stateTagType 把状态映射为标签样式。 */
function stateTagType(state?: string): "success" | "warning" | "danger" | "info" {
  switch (state) {
    case "critical":
      return "danger";
    case "warning":
      return "warning";
    case "ok":
      return "success";
    default:
      return "info";
  }
}

/** timelineType 把状态映射为时间轴节点样式。 */
function timelineType(state: string): "primary" | "success" | "warning" | "danger" {
  switch (state) {
    case "critical":
      return "danger";
    case "warning":
      return "warning";
    case "ok":
      return "success";
    default:
      return "primary";
  }
}

/** formatMB 把 MB 数值渲染为易读形式。 */
function formatMB(value: number): string {
  if (value >= 1024) return `${(value / 1024).toFixed(1)} GB`;
  return `${Math.round(value)} MB`;
}

/** formatDuration 把秒渲染为「7m20s」形式。 */
function formatDuration(seconds: number): string {
  if (seconds <= 0) return "-";
  const minutes = Math.floor(seconds / 60);
  const rest = Math.floor(seconds % 60);
  if (minutes <= 0) return `${rest}s`;
  return rest > 0 ? `${minutes}m${rest}s` : `${minutes}m`;
}

/** formatTime 统一时间展示格式。 */
function formatTime(value?: string): string {
  if (!value) return "-";
  const normalized = value.replace("T", " ").replace(/\.\d+(?=[+-]\d{2}:?\d{2}|Z)?/, "");
  return normalized.slice(0, 19);
}
</script>

<style scoped>
.detail-body {
  min-height: 200px;
}
.section-title {
  margin: 18px 0 8px;
  font-weight: 600;
}
.dim {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.correlated {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.correlated-tag {
  margin-right: 0;
}
.event-line {
  display: flex;
  gap: 8px;
  align-items: center;
}
.event-pagination {
  justify-content: flex-end;
  margin-top: 4px;
}
</style>
