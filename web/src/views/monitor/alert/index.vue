<template>
  <div class="monitor-page">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>告警中心</span>
          <span class="header-hint">
            资源类告警由「告警规则」页与服务器列表的「告警设置」配置阈值与判定期。
          </span>
          <div class="header-stats">
            <el-tag size="small" type="danger" effect="plain">严重 {{ stats.critical }}</el-tag>
            <el-tag size="small" type="warning" effect="plain">警告 {{ stats.warning }}</el-tag>
            <el-tag size="small" type="info" effect="plain">共 {{ stats.total }} 条</el-tag>
          </div>
        </div>
      </template>

      <!-- 活动 / 历史 两个页签：默认只看活动告警，已结束的进历史记录 -->
      <el-tabs v-model="scope" class="alert-tabs" @tab-change="search">
        <el-tab-pane label="活动告警" name="active" />
        <el-tab-pane label="历史记录" name="history" />
      </el-tabs>

      <div class="alert-toolbar">
        <el-input
          v-model="keyword"
          placeholder="搜索主机 / 指标 / 目标"
          clearable
          class="alert-search"
          @keyup.enter="search"
          @clear="search"
        />
        <el-button type="primary" plain @click="search">查询</el-button>
        <el-button
          v-hasPerm="'monitor:alert:delete'"
          type="danger"
          plain
          class="alert-clean"
          :disabled="!hasSelection"
          @click="handleClean"
        >
          清理告警
        </el-button>
      </div>

      <el-table
        v-loading="loading"
        :data="page.list"
        stripe
        @selection-change="handleSelectionChange"
      >
        <el-table-column type="selection" width="42" fixed="left" align="center" />
        <el-table-column prop="agentId" label="Agent" min-width="140" />
        <el-table-column label="规则名称" min-width="170">
          <template #default="{ row }">
            {{ row.ruleName || metricLabel(row.metricKey) }}
          </template>
        </el-table-column>
        <el-table-column label="告警内容" min-width="280" show-overflow-tooltip>
          <template #default="{ row }">
            <span v-if="row.message">{{ row.message }}</span>
            <span v-else class="dim">
              {{ metricLabel(row.metricKey) }} 当前
              {{ formatValue(row.currentValue, row.metricKey) }}
            </span>
          </template>
        </el-table-column>
        <el-table-column label="目标" width="110" show-overflow-tooltip>
          <template #default="{ row }">{{ row.targetId || "-" }}</template>
        </el-table-column>
        <el-table-column label="级别" width="100">
          <template #default="{ row }">
            <el-tag :type="levelTagType(row.level || row.state)">
              {{ levelLabel(row.level || row.state) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="当前值" width="110">
          <template #default="{ row }">{{ formatValue(row.currentValue, row.metricKey) }}</template>
        </el-table-column>
        <el-table-column label="推送" width="110">
          <template #default="{ row }">
            <el-tooltip
              v-if="row.notifiedAt"
              placement="top"
              :content="`最近推送：${formatDateTime(row.notifiedAt)}`"
            >
              <el-tag size="small" type="success" effect="plain">已通知</el-tag>
            </el-tooltip>
            <el-tooltip
              v-else
              placement="top"
              content="尚未推送出去，仅面板可见（检查通知渠道配置）"
            >
              <el-tag size="small" type="info" effect="plain">仅面板</el-tag>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="首次触发" width="170">
          <template #default="{ row }">{{ formatDateTime(row.firstFiredAt) }}</template>
        </el-table-column>
        <el-table-column label="更新时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.updatedAt) }}</template>
        </el-table-column>
        <!-- 结束信息只在历史页签展示：活动告警没有结束时间，多一列空值只会把表格撑宽 -->
        <el-table-column v-if="scope === 'history'" label="结束" width="200">
          <template #default="{ row }">
            <span class="close-time">{{ formatDateTime(row.closedAt) }}</span>
            <el-tag size="small" type="info">{{ closeReasonLabel(row.closeReason) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="重申" width="120">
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
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="openDetail(row as MonitorAlert)">
              详情
            </el-button>
            <el-button link type="primary" size="small" @click="openAiAnalysis(row.id)">
              AI 分析
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="pageNum"
          v-model:page-size="pageSize"
          :total="page.total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          @current-change="reload"
          @size-change="search"
        />
      </div>
    </el-card>

    <AlertDetailDrawer v-model="detailVisible" :alert-id="detailId" @acked="reload" />
    <AlertAiAnalysisDialog v-model="aiVisible" :alert-id="aiAlertId" />
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import MonitorAPI, {
  type AlertMetricSpec,
  type MonitorAlert,
  type PageResult,
} from "@/api/monitor";
import { useTableSelection } from "@/composables";
import { formatDateTime } from "@/utils/format";
import AlertDetailDrawer from "./components/AlertDetailDrawer.vue";
import AlertAiAnalysisDialog from "./components/AlertAiAnalysisDialog.vue";

defineOptions({ name: "MonitorAlerts" });

const loading = ref(false);
const page = ref<PageResult<MonitorAlert>>({ list: [], total: 0 });
/** 分页：统一每页 10 条。 */
const pageNum = ref(1);
const pageSize = ref(10);
/** metrics 指标口径（按 key 建索引），用于把标识渲染成中文名与正确单位。 */
const metrics = ref<Record<string, AlertMetricSpec>>({});
/** stats 顶部状态统计：总数取后端 total，严重 / 警告按当前页计数。 */
const stats = computed(() => {
  const counter = { critical: 0, warning: 0, total: page.value.total };
  for (const item of page.value.list) {
    const level = item.level || item.state;
    if (level === "critical") counter.critical += 1;
    else if (level === "warning") counter.warning += 1;
  }
  return counter;
});
const detailVisible = ref(false);
const detailId = ref(0);
const aiVisible = ref(false);
const aiAlertId = ref(0);

/** 多选：选中的告警 ID 用于批量清理。 */
const { selectedIds, hasSelection, handleSelectionChange, clearSelection } =
  useTableSelection<MonitorAlert>();

/** scope 当前页签：active=活动告警（默认），history=已结束的历史记录。 */
const scope = ref<"active" | "history">("active");
/** keyword 搜索关键字：模糊匹配主机、指标与目标。 */
const keyword = ref("");

/** closeReasonLabel 把告警结束原因映射为中文。 */
function closeReasonLabel(reason?: string): string {
  switch (reason) {
    case "acknowledged":
      return "人工确认";
    case "recovered":
      return "自动恢复";
    default:
      return "已结束";
  }
}

/** metricLabel 把指标标识映射为中文名。
 *
 * 走后端下发的口径表而不是前端硬编码 switch：指标从 4 个扩到 23 个之后，
 * 每加一个指标都要改前端，漏改就显示成 "-"，看上去像数据丢了。
 */
function metricLabel(metricKey?: string): string {
  if (!metricKey) return "-";
  return metrics.value[metricKey]?.name ?? metricKey;
}

/** levelLabel 返回级别中文标签。 */
function levelLabel(level?: string): string {
  switch (level) {
    case "critical":
      return "严重";
    case "warning":
      return "警告";
    case "offline":
      return "离线";
    case "ok":
      return "已恢复";
    default:
      return level || "-";
  }
}

/** levelTagType 把级别映射为标签样式。 */
function levelTagType(level?: string): "danger" | "warning" | "success" | "info" {
  switch (level) {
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

/** formatValue 按指标单位格式化数值。
 *
 * 单位决定小数位而不是统一保留一位：进程数写成「487.0 个」、事件数写成「2.0 次」
 * 都会让人怀疑数据精度。
 */
function formatValue(value?: number, metricKey?: string): string {
  if (value === undefined || value === null) return "-";
  const spec = metricKey ? metrics.value[metricKey] : undefined;
  const unit = spec?.unit ?? "";
  const digits = unit === "%" || unit === "°C" || unit === "倍" ? 1 : 0;
  return Number(value).toFixed(digits) + unit;
}

/** openDetail 打开详情抽屉。 */
function openDetail(row: MonitorAlert): void {
  detailId.value = row.id;
  detailVisible.value = true;
}

/** openAiAnalysis 直接对该条告警发起 AI 分析弹窗。 */
function openAiAnalysis(alertId: number): void {
  aiAlertId.value = alertId;
  aiVisible.value = true;
}

/**
 * handleClean 清理选中的告警记录。
 *
 * 不可逆，先做一次确认；仍在活动的告警被清理时，后端会同时结束它的状态机周期
 * （与「确认并结束」同一语义），因此不会出现「清理完又自己冒出来」。
 */
async function handleClean(): Promise<void> {
  const ids = selectedIds.value.join(",");
  if (!ids) return;
  try {
    await ElMessageBox.confirm(
      `确认清理选中的 ${selectedIds.value.length} 条告警记录吗？记录与其流转时间线将一并删除，且不可恢复。`,
      "清理告警",
      { type: "warning", confirmButtonText: "清理", cancelButtonText: "取消" }
    );
  } catch {
    return; // 用户取消
  }
  const result = await MonitorAPI.cleanAlerts(ids);
  ElMessage.success(`已清理 ${result.removed} 条告警记录`);
  clearSelection();
  // 整页被清空时回退一页，避免停在空页
  if (pageNum.value > 1 && result.removed >= page.value.list.length) {
    pageNum.value -= 1;
  }
  await reload();
}

/** search 带筛选条件查询：回到第一页。 */
async function search(): Promise<void> {
  pageNum.value = 1;
  await reload();
}

/** reload 按当前页签、关键字与分页重新拉取列表。 */
async function reload(): Promise<void> {
  loading.value = true;
  try {
    page.value = await MonitorAPI.getAlerts({
      pageNum: pageNum.value,
      pageSize: pageSize.value,
      scope: scope.value,
      // 空串不传：后端按「不过滤」处理，避免拼出 %% 这种无意义的模糊条件
      keyword: keyword.value.trim() || undefined,
    });
  } finally {
    loading.value = false;
  }
}

// formatDateTime 已收编至 @/utils/format（P2-3），模板中直接使用导入的实现。

/** loadMetrics 加载指标口径（失败不阻断列表：只是名称与单位退化为标识）。 */
async function loadMetrics(): Promise<void> {
  try {
    const specs = await MonitorAPI.getAlertMetrics();
    const map: Record<string, AlertMetricSpec> = {};
    for (const spec of specs) map[spec.key] = spec;
    metrics.value = map;
  } catch {
    metrics.value = {};
  }
}

onMounted(async () => {
  await loadMetrics();
  await reload();
});
</script>
<style scoped>
.monitor-page {
  padding: 16px;
}
.card-header {
  display: flex;
  gap: 12px;
  align-items: baseline;
}
.header-hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

/* 页签紧贴下方工具栏：el-tabs 自带下边距，叠上工具栏会显得松散 */
.alert-tabs {
  margin-bottom: -8px;
}
.alert-toolbar {
  display: flex;
  gap: 8px;
  margin: 12px 0;
}
.alert-search {
  width: 260px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}
/* 清理是批量危险操作，推到工具栏最右侧，与「查询」拉开距离避免误点 */
.alert-clean {
  margin-left: auto;
}
.close-time {
  margin-right: 6px;
}
.header-stats {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
.dim {
  color: var(--el-text-color-secondary);
}
</style>
