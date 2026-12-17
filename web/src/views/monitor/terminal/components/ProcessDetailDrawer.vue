<template>
  <el-drawer
    :model-value="visible"
    :title="title"
    size="620px"
    append-to-body
    :modal="false"
    @update:model-value="(value: boolean) => emit('update:visible', value)"
    @open="load"
  >
    <div v-if="errorText" class="detail-error">{{ errorText }}</div>

    <div v-loading="loading" class="info-list">
      <div v-for="item in infoItems" :key="item.label" class="info-row">
        <span class="info-label">{{ item.label }}</span>
        <span class="info-value">{{ item.value }}</span>
      </div>
      <div v-if="!infoItems.length && !loading" class="info-empty">暂无数据</div>
    </div>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";

import MonitorAPI, { type MonitorProcessDetail } from "@/api/monitor";
import { formatBinarySize } from "@/utils/format";

defineOptions({ name: "MonitorProcessDetailDrawer" });

const props = defineProps<{
  /** visible 抽屉显隐。 */
  visible: boolean;
  /** agentId 主机标识。 */
  agentId: string;
  /** pid 进程号。 */
  pid: number;
}>();

const emit = defineEmits<{
  "update:visible": [value: boolean];
}>();

const detail = ref<MonitorProcessDetail>();
const loading = ref(false);
const errorText = ref("");

/** title 标题优先用进程名，取不到时退回 PID，避免标题栏空着。 */
const title = computed(() => {
  const name = detail.value?.name;
  return name ? `${name}（PID ${props.pid}）` : `进程详情 - PID ${props.pid}`;
});

/** infoItems 详情字段列表，顺序与截图一致：先身份、再资源、最后 IO。 */
const infoItems = computed(() => {
  const value = detail.value;
  if (!value) return [];
  return [
    { label: "PID", value: String(value.pid) },
    { label: "父进程", value: String(value.ppid) },
    { label: "进程名", value: value.name || "-" },
    { label: "状态", value: value.state || "-" },
    { label: "线程数", value: String(value.threads) },
    { label: "可执行文件", value: value.exe || "-" },
    { label: "工作目录", value: value.cwd || "-" },
    { label: "命令行", value: value.command || "-" },
    { label: "启动时间", value: value.startedAt || "-" },
    { label: "文件描述符", value: formatFDs(value) },
    { label: "物理内存", value: value.rssBytes > 0 ? formatBinarySize(value.rssBytes) : "-" },
    { label: "虚拟内存", value: value.vszBytes > 0 ? formatBinarySize(value.vszBytes) : "-" },
    { label: "CPU 时间片", value: String(value.cpuTicks) },
    {
      label: "上下文切换",
      value: `vol: ${value.voluntaryCtxSwitches} / nonvol: ${value.nonVoluntaryCtxSwitches}`,
    },
    { label: "IO 统计", value: formatIO(value) },
  ];
});

/**
 * formatFDs 展开文件描述符的分类计数。
 *
 * 分类而不是只给总数：800 个套接字和 800 个普通文件意味着完全不同的问题
 * （连接泄漏 vs 文件泄漏），只报总数等于把判断依据藏起来。
 */
function formatFDs(value: MonitorProcessDetail): string {
  const { fds } = value;
  // 达到统计上限时必须说明，否则会把「至少这么多」当成精确值。
  const total = value.fdTruncated ? `${fds.total} 以上（已达统计上限）` : String(fds.total);
  return [
    `总计：${total}`,
    `文件：${fds.file}`,
    `套接字：${fds.socket}`,
    `管道：${fds.pipe}`,
    `匿名：${fds.anon}`,
    `设备：${fds.device}`,
    `其他：${fds.other}`,
  ].join("\n");
}

/** formatIO 展开 IO 计数：rchar/wchar 含缓存命中，read_bytes/write_bytes 才是真实落盘量。 */
function formatIO(value: MonitorProcessDetail): string {
  return [
    `rchar: ${formatBinarySize(value.io.rchar)}`,
    `wchar: ${formatBinarySize(value.io.wchar)}`,
    `read_bytes: ${formatBinarySize(value.io.readBytes)}`,
    `write_bytes: ${formatBinarySize(value.io.writeBytes)}`,
  ].join("\n");
}

/** load 拉取进程详情。进程可能刚好退出，此时错误会直接展示在抽屉里。 */
async function load(): Promise<void> {
  if (!props.agentId || !props.pid) return;
  loading.value = true;
  errorText.value = "";
  try {
    detail.value = await MonitorAPI.getAgentProcessDetail(props.agentId, props.pid);
  } catch (error) {
    detail.value = undefined;
    errorText.value = error instanceof Error ? error.message : "获取进程详情失败";
  } finally {
    loading.value = false;
  }
}
</script>

<style scoped>
.detail-error {
  margin-bottom: 10px;
  padding: 8px 10px;
  color: var(--el-color-danger);
  font-size: 12px;
  background: var(--el-color-danger-light-9);
  border-radius: 4px;
}
.info-list {
  min-height: 60px;
}
.info-row {
  display: flex;
  gap: 12px;
  padding: 8px 2px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  font-size: 13px;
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
  /* 文件描述符与 IO 统计是多行值，用 pre-line 保留换行。 */
  white-space: pre-line;
}
.info-empty {
  padding: 16px 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
  text-align: center;
}
</style>
