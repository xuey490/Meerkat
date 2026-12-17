<template>
  <el-drawer
    :model-value="visible"
    :title="unit || '服务详情'"
    size="620px"
    append-to-body
    :modal="false"
    @update:model-value="(value: boolean) => emit('update:visible', value)"
    @open="onOpen"
  >
    <el-tabs v-model="activeTab" @tab-change="onTabChange">
      <el-tab-pane label="详情" name="detail">
        <div v-if="detailError" class="detail-error">{{ detailError }}</div>

        <el-alert
          v-if="detail?.protected"
          type="warning"
          :closable="false"
          show-icon
          class="detail-block"
        >
          <template #title>该服务不允许在界面上操作：{{ detail.blockReason }}</template>
        </el-alert>

        <div v-loading="detailLoading" class="info-list">
          <div v-for="item in infoItems" :key="item.label" class="info-row">
            <span class="info-label">{{ item.label }}</span>
            <span class="info-value">{{ item.value }}</span>
          </div>
          <div v-if="!infoItems.length && !detailLoading" class="info-empty">暂无数据</div>
        </div>
      </el-tab-pane>

      <el-tab-pane label="日志" name="logs">
        <div class="log-toolbar">
          <el-select v-model="logLineCount" size="small" class="log-count" @change="loadLogs">
            <el-option
              v-for="count in logLineOptions"
              :key="count"
              :label="String(count)"
              :value="count"
            />
          </el-select>
          <el-checkbox v-model="autoScroll" size="small">自动滚动</el-checkbox>
          <el-checkbox v-model="showTimestamp" size="small">时间戳</el-checkbox>
          <el-checkbox v-model="wrapLine" size="small">换行</el-checkbox>
          <el-button size="small" :icon="Refresh" :loading="logLoading" @click="loadLogs" />
        </div>

        <div v-if="logError" class="detail-error">{{ logError }}</div>

        <pre
          ref="logContainerRef"
          v-loading="logLoading"
          class="log-body"
          :class="{ 'is-wrap': wrapLine }"
          >{{ logText }}</pre>
      </el-tab-pane>
    </el-tabs>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, nextTick, ref } from "vue";
import { Refresh } from "@element-plus/icons-vue";

import MonitorAPI, { type MonitorServiceDetail, type MonitorServiceLogLine } from "@/api/monitor";
import { formatBinarySize } from "@/utils/format";

defineOptions({ name: "MonitorServiceDetailDrawer" });

const props = defineProps<{
  /** visible 抽屉显隐。 */
  visible: boolean;
  /** agentId 主机标识。 */
  agentId: string;
  /** unit 服务单元名。 */
  unit: string;
}>();

const emit = defineEmits<{
  "update:visible": [value: boolean];
}>();

/** logLineOptions 可选日志行数。上限与后端 serviceLogMaxLines 一致。 */
const logLineOptions = [200, 500, 1000, 2000];

const activeTab = ref("detail");
const detail = ref<MonitorServiceDetail>();
const detailLoading = ref(false);
const detailError = ref("");

const logs = ref<MonitorServiceLogLine[]>([]);
const logLoading = ref(false);
const logError = ref("");
const logLineCount = ref(200);
const logContainerRef = ref<HTMLElement>();

/** 三个显示开关都只作用于本地渲染，切换时不需要重新拉日志。 */
const autoScroll = ref(true);
const showTimestamp = ref(true);
const wrapLine = ref(true);

/** infoItems 详情页签的字段列表，顺序与运维的阅读习惯一致（是什么 → 什么状态 → 谁在跑 → 占多少）。 */
const infoItems = computed(() => {
  const value = detail.value;
  if (!value) return [];
  return [
    { label: "描述", value: value.description || "-" },
    { label: "加载", value: value.loadState || "-" },
    { label: "状态", value: formatState(value.activeState, value.subState) },
    { label: "自启", value: value.unitFileState || "-" },
    { label: "PID", value: value.mainPID > 0 ? String(value.mainPID) : "-" },
    { label: "内存", value: formatMemory(value) },
    { label: "单元文件", value: value.fragmentPath || "-" },
    { label: "启动命令", value: value.execStart || "-" },
    { label: "启动时间", value: value.startedAt || "-" },
    { label: "重启次数", value: String(value.restarts) },
  ];
});

/**
 * logText 日志正文。
 *
 * 时间戳在本地拼接而不是靠后端返回两版文本：这样切换开关是瞬时的，
 * 不必为了隐藏时间戳再跑一次 SSH 查询。
 */
const logText = computed(() => {
  if (!logs.value.length) return logLoading.value ? "" : "（暂无日志）";
  return logs.value
    .map((line) =>
      showTimestamp.value && line.time ? `${line.time} ${line.message}` : line.message
    )
    .join("\n");
});

/** formatState 拼接运行状态，形如 "active (running)"。 */
function formatState(activeState: string, subState: string): string {
  if (!activeState) return "-";
  return subState ? `${activeState} (${subState})` : activeState;
}

/** formatMemory 展示内存占用。 */
function formatMemory(value: MonitorServiceDetail): string {
  // 「不受限」与「未知」都必须和「占用 0 字节」区分开，否则会被读成服务坏了。
  if (value.memoryUnlimited) return "不受限";
  return value.memoryBytes > 0 ? formatBinarySize(value.memoryBytes) : "未知";
}

/** onOpen 每次打开都回到详情页并重新取数：服务状态可能已经变了。 */
function onOpen(): void {
  activeTab.value = "detail";
  detail.value = undefined;
  detailError.value = "";
  logs.value = [];
  logError.value = "";
  void loadDetail();
}

/** onTabChange 切到日志页时才拉日志：只看看详情的人不必为此多付一次 SSH 往返。 */
function onTabChange(name: string | number): void {
  if (name === "logs" && !logs.value.length) {
    void loadLogs();
  }
}

/** loadDetail 拉取服务详情。 */
async function loadDetail(): Promise<void> {
  if (!props.agentId || !props.unit) return;
  detailLoading.value = true;
  detailError.value = "";
  try {
    detail.value = await MonitorAPI.getAgentServiceDetail(props.agentId, props.unit);
  } catch (error) {
    detail.value = undefined;
    detailError.value = error instanceof Error ? error.message : "获取服务详情失败";
  } finally {
    detailLoading.value = false;
  }
}

/** loadLogs 拉取服务日志。 */
async function loadLogs(): Promise<void> {
  if (!props.agentId || !props.unit) return;
  logLoading.value = true;
  logError.value = "";
  try {
    logs.value = await MonitorAPI.getAgentServiceLogs(
      props.agentId,
      props.unit,
      logLineCount.value
    );
    await scrollToBottom();
  } catch (error) {
    logs.value = [];
    logError.value = error instanceof Error ? error.message : "获取服务日志失败";
  } finally {
    logLoading.value = false;
  }
}

/** scrollToBottom 滚到日志末尾；「自动滚动」关闭时不动视图。 */
async function scrollToBottom(): Promise<void> {
  await nextTick();
  const container = logContainerRef.value;
  if (!container || !autoScroll.value) return;
  container.scrollTop = container.scrollHeight;
}
</script>

<style scoped>
.detail-error {
  padding: 8px 10px;
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--el-color-danger);
  background: var(--el-color-danger-light-9);
  border-radius: 4px;
}
.detail-block {
  margin-bottom: 10px;
}
.info-list {
  min-height: 60px;
}
.info-row {
  display: flex;
  gap: 12px;
  padding: 8px 2px;
  font-size: 13px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.info-label {
  flex-shrink: 0;
  width: 88px;
  color: var(--el-text-color-secondary);
}
.info-value {
  flex: 1;
  color: var(--el-text-color-primary);
  word-break: break-all;
  white-space: pre-line;
}
.info-empty {
  padding: 16px 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
  text-align: center;
}
.log-toolbar {
  display: flex;
  gap: 12px;
  align-items: center;
  margin-bottom: 10px;
}
.log-count {
  width: 100px;
}
.log-body {
  box-sizing: border-box;
  height: calc(100vh - 250px);
  padding: 10px;
  margin: 0;
  overflow: auto;
  font-family: Menlo, Consolas, "Courier New", monospace;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-primary);
  /* 默认不换行：日志按列对齐时更易读，「换行」开关用于看长消息。 */
  white-space: pre;
  background: var(--el-fill-color-lighter);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
}
.log-body.is-wrap {
  word-break: break-all;
  white-space: pre-wrap;
}
</style>
