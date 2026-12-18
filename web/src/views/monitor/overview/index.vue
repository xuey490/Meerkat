<template>
  <div class="monitor-page">
    <div class="page-header">
      <div>
        <h2>服务器监控总览</h2>
        <p>实时查看 Agent、Telegraf 和主机资源状态</p>
      </div>
      <el-tag :type="isConnected ? 'success' : 'warning'" effect="dark">
        {{ isConnected ? "实时连接" : "正在重连" }}
      </el-tag>
    </div>

    <el-row :gutter="16">
      <el-col v-for="item in cards" :key="item.key" :xs="12" :sm="8" :lg="4">
        <el-card shadow="hover" class="summary-card">
          <div class="summary-card__label">{{ item.label }}</div>
          <div class="summary-card__value" :class="`is-${item.type}`">{{ item.value }}</div>
        </el-card>
      </el-col>
    </el-row>

    <el-card shadow="never" class="table-card">
      <template #header>
        <div class="table-header">
          <span>服务器状态</span>
          <el-button :loading="loading" @click="load">刷新</el-button>
        </div>
      </template>
      <el-table v-loading="loading" :data="agents" stripe>
        <el-table-column label="主机名" min-width="170">
          <template #default="{ row }">
            <el-link type="primary" @click="openDetail(row.id)">
              {{ row.hostname || row.id }}
            </el-link>
          </template>
        </el-table-column>
        <el-table-column prop="currentIp" label="IP" width="150" />
        <el-table-column label="状态" width="110">
          <template #default="{ row }">
            <el-tag :type="stateType(row.onlineState)" effect="light">
              {{ stateText(row.onlineState) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="系统" min-width="180">
          <template #default="{ row }">{{ row.osVersion || row.os }}</template>
        </el-table-column>
        <el-table-column label="内存" width="160">
          <template #default="{ row }">
            {{ memory(row.memoryUsedBytes) }} / {{ memory(row.memoryTotalBytes) }}
          </template>
        </el-table-column>
        <el-table-column prop="processCount" label="进程" width="80" />
        <el-table-column prop="listeningPortCount" label="端口" width="80" />
        <el-table-column label="最后心跳" min-width="180">
          <template #default="{ row }">{{ formatDateTime(row.lastHeartbeatAt) }}</template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="pageNum"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          @current-change="load"
          @size-change="onSizeChange"
        />
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from "vue";
import { useRouter } from "vue-router";
import MonitorAPI, { type MonitorAgent, type MonitorOverview } from "@/api/monitor";
import { SseTopics } from "@/enums/sse";
import { useSse } from "@/utils/sse";
import { formatDateTime } from "@/utils/format";

defineOptions({ name: "MonitorOverview" });

const overview = ref<MonitorOverview>({
  total: 0,
  online: 0,
  suspect: 0,
  offline: 0,
  activeAlerts: 0,
  telegrafStale: 0,
  telegrafDown: 0,
});
const agents = ref<MonitorAgent[]>([]);
const loading = ref(false);
const total = ref(0);
/** 分页：统一每页 10 条。 */
const pageNum = ref(1);
const pageSize = ref(10);
const router = useRouter();
const { isConnected, on } = useSse();
let unsubscribe: (() => void) | null = null;

const cards = computed(() => [
  { key: "total", label: "服务器总数", value: overview.value.total, type: "primary" },
  { key: "online", label: "在线", value: overview.value.online, type: "success" },
  { key: "suspect", label: "疑似异常", value: overview.value.suspect, type: "warning" },
  { key: "offline", label: "离线", value: overview.value.offline, type: "danger" },
  { key: "alerts", label: "活跃告警", value: overview.value.activeAlerts, type: "danger" },
  {
    key: "telegraf",
    label: "Telegraf 异常",
    value: overview.value.telegrafDown + overview.value.telegrafStale,
    type: "warning",
  },
]);

function stateType(state: string) {
  return state === "online" ? "success" : state === "suspect" ? "warning" : "danger";
}
function stateText(state: string) {
  return state === "online" ? "在线" : state === "suspect" ? "疑似异常" : "离线";
}
function openDetail(id: string) {
  if (!id || id === "undefined" || id === "null") return;
  router.push(`/monitor/agents/${encodeURIComponent(id)}`);
}
// formatDateTime 已收编至 @/utils/format（P2-3），模板中直接使用导入的实现。
function memory(value: number) {
  if (!value) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB"];
  let index = 0;
  let current = value;
  while (current >= 1024 && index < units.length - 1) {
    current /= 1024;
    index++;
  }
  return `${current.toFixed(1)} ${units[index]}`;
}
async function load() {
  loading.value = true;
  try {
    const [summary, page] = await Promise.all([
      MonitorAPI.getOverview(),
      MonitorAPI.getAgents({ pageNum: pageNum.value, pageSize: pageSize.value }),
    ]);
    overview.value = summary;
    agents.value = page.list;
    total.value = page.total;
  } finally {
    loading.value = false;
  }
}
function onSizeChange() {
  pageNum.value = 1;
  void load();
}
onMounted(() => {
  load();
  unsubscribe = on(SseTopics.MONITOR_AGENT_STATUS, () => load());
});
onUnmounted(() => unsubscribe?.());
</script>

<style scoped>
.monitor-page {
  padding: 16px;
}
.page-header,
.table-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}
.page-header h2 {
  margin: 0 0 6px;
  color: var(--el-text-color-primary);
}
.page-header p {
  margin: 0;
  color: var(--el-text-color-secondary);
}
.summary-card {
  margin-bottom: 16px;
}
.summary-card__label {
  color: var(--el-text-color-secondary);
}
.summary-card__value {
  margin-top: 12px;
  font-size: 30px;
  font-weight: 700;
  color: var(--el-color-primary);
}
.summary-card__value.is-success {
  color: var(--el-color-success);
}
.summary-card__value.is-warning {
  color: var(--el-color-warning);
}
.summary-card__value.is-danger {
  color: var(--el-color-danger);
}
.table-card {
  margin-top: 4px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}
</style>
