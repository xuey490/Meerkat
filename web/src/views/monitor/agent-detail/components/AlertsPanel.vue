<!--
  服务器详情 - 告警事件

  只展示与当前服务器关联的告警（GET /monitor/alerts?agentId=...），
  支持按「告警状态」与「确认状态」过滤；详情抽屉与告警中心复用同一个组件。
-->
<template>
  <div class="alerts">
    <el-card shadow="never" class="alerts__filter">
      <div class="filter">
        <div class="filter__fields">
          <span class="filter__label">范围</span>
          <el-select v-model="query.scope" size="small" class="filter__select">
            <el-option label="活动告警" value="active" />
            <el-option label="历史记录" value="history" />
          </el-select>
          <span class="filter__label">告警状态</span>
          <el-select
            v-model="query.state"
            size="small"
            class="filter__select"
            placeholder="全部状态"
            clearable
          >
            <el-option
              v-for="item in STATE_OPTIONS"
              :key="item.value"
              :label="item.label"
              :value="item.value"
            />
          </el-select>
          <span class="filter__label">处理状态</span>
          <el-select
            v-model="query.acknowledged"
            size="small"
            class="filter__select"
            placeholder="全部"
            clearable
          >
            <el-option
              v-for="item in ACK_OPTIONS"
              :key="item.value"
              :label="item.label"
              :value="item.value"
            />
          </el-select>
        </div>
        <div class="filter__actions">
          <el-button size="small" @click="resetQuery">重置</el-button>
          <el-button size="small" type="primary" :loading="loading" @click="reload">搜索</el-button>
        </div>
      </div>
    </el-card>

    <el-card shadow="never" class="alerts__table">
      <template #header>
        <div class="table-header">
          <span class="table-header__title">告警事件列表</span>
          <el-button size="small" :loading="loading" @click="reload">刷新</el-button>
        </div>
      </template>

      <el-table v-loading="loading" :data="page.list" stripe>
        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column label="告警状态" width="100">
          <template #default="{ row }">
            <el-tag :type="stateTagType(row.state)" size="small">
              {{ stateLabel(row.state) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="告警级别" width="100">
          <template #default="{ row }">
            <el-tag :type="levelTagType(row.level)" size="small" effect="plain">
              {{ levelLabel(row.level) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="告警标识" min-width="150">
          <template #default="{ row }">
            <span>{{ metricLabel(row.metricKey) }}</span>
            <span v-if="row.targetId" class="dim">（{{ row.targetId }}）</span>
          </template>
        </el-table-column>
        <el-table-column label="告警值" width="100">
          <template #default="{ row }">{{ row.currentValue }}</template>
        </el-table-column>
        <el-table-column label="告警摘要" min-width="260" show-overflow-tooltip>
          <template #default="{ row }">{{ summaryOf(row as MonitorAlert) }}</template>
        </el-table-column>
        <el-table-column label="连续触发次数" width="120">
          <template #default="{ row }">
            <el-tooltip
              v-if="row.repeatCount"
              placement="top"
              :content="`最近重申：${formatDateTime(row.lastRepeatedAt)}`"
            >
              <el-tag size="small" type="info">{{ row.repeatCount }} 次</el-tag>
            </el-tooltip>
            <span v-else class="dim">-</span>
          </template>
        </el-table-column>
        <el-table-column label="确认状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.acknowledged ? 'success' : 'warning'" effect="plain">
              {{ row.acknowledged ? "已确认" : "待确认" }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="告警时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.firstFiredAt) }}</template>
        </el-table-column>
        <el-table-column label="更新时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.updatedAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="openDetail(row as MonitorAlert)">
              详情
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-pagination
        v-model:current-page="query.pageNum"
        v-model:page-size="query.pageSize"
        class="alerts__pagination"
        background
        layout="total, sizes, prev, pager, next, jumper"
        :total="page.total"
        :page-sizes="[10, 20, 50, 100]"
        @current-change="reload"
        @size-change="reload"
      />
    </el-card>

    <AlertDetailDrawer v-model="detailVisible" :alert-id="detailId" @acked="reload" />
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from "vue";
import MonitorAPI, {
  type AlertReport,
  type MonitorAgent,
  type MonitorAlert,
  type PageResult,
} from "@/api/monitor";
import AlertDetailDrawer from "@/views/monitor/alert/components/AlertDetailDrawer.vue";

defineOptions({ name: "AgentAlertsPanel" });

const props = defineProps<{
  /** 服务器资产 */
  agent: MonitorAgent;
}>();

/** 告警状态过滤项（对应 alerts.state）。 */
const STATE_OPTIONS = [
  { label: "严重", value: "critical" },
  { label: "警告", value: "warning" },
  { label: "已恢复", value: "ok" },
  { label: "离线", value: "offline" },
];

/** 确认状态过滤项（对应 alerts.acknowledged）。 */
const ACK_OPTIONS = [
  { label: "待确认", value: "false" },
  { label: "已确认", value: "true" },
];

const loading = ref(false);
const page = ref<PageResult<MonitorAlert>>({ list: [], total: 0 });
const detailVisible = ref(false);
const detailId = ref(0);
const query = reactive({
  /** 范围：active=活动告警（默认）/ history=已结束的历史记录 */
  scope: "active" as "active" | "history",
  state: "",
  acknowledged: "",
  pageNum: 1,
  pageSize: 10,
});

/** metricLabel 把指标标识映射为中文名（历史告警可能没有 metricKey）。 */
function metricLabel(metricKey?: string): string {
  switch (metricKey) {
    case "cpu_usage":
      return "CPU 利用率";
    case "mem_usage":
      return "内存利用率";
    case "load_per_core":
      return "系统负载";
    case "disk_usage":
      return "磁盘利用率";
    default:
      return metricKey || "主机离线";
  }
}

/** stateLabel 返回告警状态中文标签。 */
function stateLabel(state?: string): string {
  switch (state) {
    case "critical":
      return "严重";
    case "warning":
      return "警告";
    case "ok":
      return "已恢复";
    case "offline":
      return "离线";
    default:
      return state || "-";
  }
}

/** stateTagType 把告警状态映射为标签样式。 */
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

/** levelLabel 返回告警级别中文标签。 */
function levelLabel(level?: string): string {
  switch (level) {
    case "critical":
      return "严重";
    case "warning":
      return "警告";
    default:
      return level || "-";
  }
}

/** levelTagType 把告警级别映射为标签样式。 */
function levelTagType(level?: string): "success" | "warning" | "danger" | "info" {
  switch (level) {
    case "critical":
      return "danger";
    case "warning":
      return "warning";
    default:
      return "info";
  }
}

/** summaryOf 解析归因快照中的告警摘要；解析失败时不显示原始 JSON。 */
function summaryOf(row: MonitorAlert): string {
  if (!row.detailsJson) return "-";
  try {
    const report = JSON.parse(row.detailsJson) as AlertReport;
    return report.message || "-";
  } catch {
    return "-";
  }
}

/** formatDateTime 统一时间展示格式。 */
function formatDateTime(value?: string): string {
  if (!value) return "-";
  const normalized = value.replace("T", " ").replace(/\.\d+(?=[+-]\d{2}:?\d{2}|Z)?/, "");
  return normalized.slice(0, 19);
}

/** openDetail 打开告警详情抽屉。 */
function openDetail(row: MonitorAlert): void {
  detailId.value = row.id;
  detailVisible.value = true;
}

/** resetQuery 清空过滤条件并回到第一页。 */
function resetQuery(): void {
  query.state = "";
  query.acknowledged = "";
  query.pageNum = 1;
  void reload();
}

/**
 * reload 拉取当前服务器的告警列表。
 *
 * 行为约束：只读；空过滤条件不发送（避免后端把空串当成有效取值）。
 */
async function reload(): Promise<void> {
  loading.value = true;
  try {
    page.value = await MonitorAPI.getAlerts({
      agentId: props.agent.id,
      pageNum: query.pageNum,
      pageSize: query.pageSize,
      scope: query.scope,
      ...(query.state ? { state: query.state } : {}),
      ...(query.acknowledged ? { acknowledged: query.acknowledged } : {}),
    });
  } finally {
    loading.value = false;
  }
}

// 切换服务器（详情页可直接换 id）时重新查询并回到第一页。
watch(
  () => props.agent.id,
  () => {
    query.pageNum = 1;
    void reload();
  }
);

onMounted(reload);
</script>

<style scoped>
.alerts__filter {
  margin-bottom: 12px;
}
.filter {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
}
.filter__fields,
.filter__actions {
  display: flex;
  gap: 8px;
  align-items: center;
}
.filter__label {
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.filter__select {
  width: 150px;
}
.table-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.table-header__title {
  font-size: 15px;
  font-weight: 600;
}
.alerts__pagination {
  justify-content: flex-end;
  margin-top: 12px;
}
.dim {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
</style>
