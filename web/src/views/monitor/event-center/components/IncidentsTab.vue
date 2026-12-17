<template>
  <div class="incidents-tab">
    <!-- 状态 chips -->
    <div class="chip-row">
      <div
        v-for="chip in chips"
        :key="chip.key"
        class="status-chip"
        :class="{ active: status === chip.key }"
        @click="setStatus(chip.key)"
      >
        <span v-if="chip.dot" class="chip-dot" :style="{ background: chip.dot }" />
        {{ chip.label }}
        <span class="chip-count">{{ chipCount(chip.key) }}</span>
      </div>
    </div>

    <el-alert
      v-if="status === 'unresolved'"
      title="待处置 = 所有还没有结束的事件（待唤醒 + 执行中 + 失败的总和），不是独立状态"
      type="info"
      :closable="false"
      class="hint"
    />

    <!-- 筛选 -->
    <el-form inline class="filter-form">
      <el-form-item>
        <el-select
          v-model="family"
          placeholder="全部分类"
          clearable
          style="width: 160px"
          @change="fetchData"
        >
          <el-option
            v-for="f in families"
            :key="f.key"
            :value="f.key"
            :label="`${familyText(f.key)} (${f.total})`"
          />
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-select
          v-model="severity"
          placeholder="全部等级"
          clearable
          style="width: 130px"
          @change="fetchData"
        >
          <el-option v-for="s in severityOptions" :key="s" :value="s" :label="s" />
        </el-select>
      </el-form-item>
      <el-form-item class="filter-grow">
        <el-input
          v-model="keyword"
          placeholder="搜索事件标题、对象或结论"
          clearable
          @keyup.enter="fetchData"
          @clear="fetchData"
        />
      </el-form-item>
      <el-form-item>
        <el-button type="primary" @click="fetchData">搜索</el-button>
        <el-button @click="resetFilters">重置</el-button>
        <el-button
          v-hasPerm="'monitor:eventcenter:delete'"
          type="danger"
          plain
          :disabled="!hasSelection"
          @click="removeSelected"
        >
          删除所选{{ selectedCount ? `（${selectedCount}）` : "" }}
        </el-button>
      </el-form-item>
    </el-form>

    <el-table
      ref="tableRef"
      v-loading="loading"
      :data="list"
      stripe
      @selection-change="handleSelectionChange"
    >
      <el-table-column type="selection" width="42" fixed="left" align="center" />
      <el-table-column label="时间" width="150">
        <template #default="{ row }">
          <div class="time-cell">
            <div>{{ formatTime(row.lastSeen).slice(11) }}</div>
            <div class="time-sub">{{ formatTime(row.lastSeen).slice(0, 10) }}</div>
          </div>
        </template>
      </el-table-column>
      <el-table-column v-if="!fixedAgentId" label="主机" width="140" show-overflow-tooltip>
        <template #default="{ row }">{{ row.agentName || row.agentId || "-" }}</template>
      </el-table-column>
      <el-table-column label="分类" width="100">
        <template #default="{ row }">
          <span class="fam-cell">{{ familyText(row.family) }}</span>
        </template>
      </el-table-column>
      <el-table-column label="事件" min-width="320">
        <template #default="{ row }">
          <div class="inc-title">
            {{ row.title }}
            <el-tag v-if="row.count > 1" size="small" type="warning">×{{ row.count }}</el-tag>
            <el-tag v-if="row.campaignId" size="small" type="danger">攻击链</el-tag>
          </div>
          <div class="inc-subject mono">{{ row.subject }}</div>
        </template>
      </el-table-column>
      <el-table-column label="等级" width="90">
        <template #default="{ row }">
          <el-tag size="small" :type="severityTagType(row.severity)">{{ row.severity }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="110">
        <template #default="{ row }">
          <el-tag size="small" :type="statusTagType(row.status)">
            {{ statusText(row.status) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="模式" width="80">
        <template #default="{ row }">{{ modeText(row.mode) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="140" fixed="right">
        <template #default="{ row }">
          <el-button size="small" link type="primary" @click="openDetail(row as EventIncident)">
            详情
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-pagination
      v-model:current-page="pageNum"
      v-model:page-size="pageSize"
      :total="total"
      :page-sizes="[10, 20, 50]"
      layout="total, sizes, prev, pager, next"
      class="page-pagination"
      @size-change="fetchData"
      @current-change="fetchData"
    />

    <!-- 事件详情 -->
    <IncidentDetailDialog
      v-model="detailVisible"
      :incident-id="detailId"
      @changed="fetchData"
      @restore="onRestore"
      @unblock="onUnblock"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ElMessage, ElMessageBox, type TableInstance } from "element-plus";

import EventCenterAPI from "@/api/eventcenter";
import type {
  EventFacetCount,
  EventIncident,
  QuarantineItem,
  BlockedIP,
} from "@/api/eventcenter/types";
import { useTableSelection } from "@/composables";
import IncidentDetailDialog from "./IncidentDetailDialog.vue";
import {
  familyText,
  formatTime,
  modeText,
  severityTagType,
  statusTagType,
  statusText,
} from "./display";

const props = defineProps<{
  /** 固定主机过滤（服务器详情入口）；空表示按 selector 的值查询。 */
  fixedAgentId?: string;
  /** 非固定模式下由面板传入的当前主机过滤。 */
  agentId?: string;
}>();

const emit = defineEmits<{ changed: [] }>();

const loading = ref(false);
const tableRef = ref<TableInstance>();
/** 多选：选中的事件 ID 用于批量删除。 */
const { selectedIds, selectedCount, hasSelection, handleSelectionChange, clearSelection } =
  useTableSelection<EventIncident>();
const list = ref<EventIncident[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);

const status = ref("unresolved");
const family = ref("");
const severity = ref("");
const keyword = ref("");
const families = ref<EventFacetCount[]>([]);

const detailVisible = ref(false);
const detailId = ref("");

const severityOptions = ["critical", "high", "medium", "low", "info"];

/** chips 状态筛选条（带计数，语义与 OpsMini 一致）。 */
const chips = [
  { key: "unresolved", label: "待处置", dot: "#e6a23c" },
  { key: "open", label: "待唤醒", dot: "#409eff" },
  { key: "all", label: "全部", dot: "" },
  { key: "resolved", label: "已处置", dot: "#67c23a" },
  { key: "failed", label: "失败", dot: "#f56c6c" },
  { key: "ignored", label: "已忽略", dot: "#909399" },
] as const;

/** currentAgentId 实际生效的主机过滤。 */
const currentAgentId = computed(() => props.fixedAgentId || props.agentId || "");

/** byStatus 各状态计数（来自 KPI 接口）。 */
const byStatus = ref<Record<string, number>>({});
const allCount = ref(0);

async function loadCounts(): Promise<void> {
  try {
    const stats = await EventCenterAPI.getStats(currentAgentId.value || undefined);
    byStatus.value = stats.byStatus || {};
    allCount.value = stats.incidentsTotal;
  } catch {
    // 计数失败不阻塞列表
  }
}

function chipCount(key: string): number {
  if (key === "all") return allCount.value;
  if (key === "unresolved") {
    return (
      (byStatus.value.open || 0) +
      (byStatus.value.triggered || 0) +
      (byStatus.value.running || 0) +
      (byStatus.value.failed || 0)
    );
  }
  return byStatus.value[key] || 0;
}

function setStatus(key: string): void {
  status.value = key;
  pageNum.value = 1;
  void fetchData();
}

async function fetchData(): Promise<void> {
  loading.value = true;
  try {
    const result = await EventCenterAPI.getIncidents({
      pageNum: pageNum.value,
      pageSize: pageSize.value,
      agentId: currentAgentId.value || undefined,
      status: status.value,
      family: family.value || undefined,
      severity: severity.value || undefined,
      keyword: keyword.value || undefined,
    });
    list.value = result.list;
    total.value = result.total;
    clearSelection();
    tableRef.value?.clearSelection();
  } finally {
    loading.value = false;
  }
}

/** removeSelected 删除选中的事件（不可逆，先确认）。 */
async function removeSelected(): Promise<void> {
  const ids = selectedIds.value.map(String);
  if (!ids.length) return;
  try {
    await ElMessageBox.confirm(
      `确认删除选中的 ${ids.length} 条事件？事件及其运行记录会一并删除，关联信号保留为孤立证据。此操作不可撤销。`,
      "删除事件",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    const res = await EventCenterAPI.deleteIncidents(ids);
    ElMessage.success(`已删除 ${res.removed} 条事件`);
    // 整页被删空时回退一页，避免停在空页
    if (pageNum.value > 1 && res.removed >= list.value.length) {
      pageNum.value -= 1;
    }
    await fetchData();
    void loadCounts();
    void loadFacets();
    emit("changed");
  } catch {
    // 拦截器已提示
  }
}

function resetFilters(): void {
  family.value = "";
  severity.value = "";
  keyword.value = "";
  pageNum.value = 1;
  void fetchData();
}

function openDetail(row: EventIncident): void {
  detailId.value = row.id;
  detailVisible.value = true;
}

async function loadFacets(): Promise<void> {
  try {
    const facets = await EventCenterAPI.getFacets(currentAgentId.value || undefined);
    families.value = facets.families || [];
  } catch {
    families.value = [];
  }
}

/** 还原 / 解封动作由详情弹窗转发到这里执行（与隔离封禁页共用逻辑）。 */
async function onRestore(item: QuarantineItem): Promise<void> {
  try {
    await ElMessageBox.confirm(`还原文件到原路径 ${item.originalPath}？`, "还原确认", {
      confirmButtonText: "还原",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  try {
    await EventCenterAPI.restoreQuarantine(item.id);
    ElMessage.success("已还原");
    void fetchData();
  } catch {
    // 拦截器已提示
  }
}

async function onUnblock(item: BlockedIP): Promise<void> {
  try {
    await ElMessageBox.confirm(`解除对 ${item.ip} 的封禁？`, "解封确认", {
      confirmButtonText: "解封",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  try {
    await EventCenterAPI.unblockIP(item.id);
    ElMessage.success("已解封");
    void fetchData();
  } catch {
    // 拦截器已提示
  }
}

function refresh(): void {
  void fetchData();
  void loadCounts();
  void loadFacets();
}

defineExpose({ refresh });

onMounted(() => {
  refresh();
});
</script>

<style scoped>
.chip-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 10px;
}
.status-chip {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  padding: 4px 12px;
  font-size: 12px;
  color: var(--el-text-color-regular);
  cursor: pointer;
  user-select: none;
  border: 1px solid var(--el-border-color);
  border-radius: 14px;
}
.status-chip.active {
  color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
  border-color: var(--el-color-primary);
}
.chip-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}
.chip-count {
  color: var(--el-text-color-secondary);
}
.hint {
  margin-bottom: 10px;
}
.filter-form {
  margin-bottom: 8px;
}
.filter-grow {
  flex: 1;
}
.filter-grow :deep(.el-form-item__content) {
  min-width: 220px;
}
.time-cell .time-sub {
  font-size: 11px;
  color: var(--el-text-color-secondary);
}
.inc-title {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  font-size: 13px;
  font-weight: 600;
}
.inc-subject {
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
}
.mono {
  font-family: "JetBrains Mono", Consolas, monospace;
}
.page-pagination {
  justify-content: flex-end;
  margin-top: 12px;
}
</style>
