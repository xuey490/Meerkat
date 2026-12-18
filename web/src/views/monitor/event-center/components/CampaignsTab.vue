<template>
  <div class="campaigns-tab">
    <el-alert
      title="攻击链是按时间与共享指标做的关联推断（非因果定论）：几条独立事件被串成一次入侵时，优先级提高，但不会放大任何处置权限"
      type="info"
      :closable="false"
      class="hint"
    />

    <div class="tab-toolbar">
      <el-button
        v-hasPerm="'monitor:eventcenter:delete'"
        type="danger"
        plain
        :disabled="!hasSelection"
        @click="removeSelected"
      >
        删除所选{{ selectedCount ? `（${selectedCount}）` : "" }}
      </el-button>
    </div>

    <el-table
      ref="tableRef"
      v-loading="loading"
      :data="list"
      stripe
      @selection-change="handleSelectionChange"
    >
      <el-table-column type="selection" width="42" fixed="left" align="center" />
      <el-table-column label="时间" width="160">
        <template #default="{ row }">{{ formatTime(row.lastSeen) }}</template>
      </el-table-column>
      <el-table-column v-if="!fixedAgentId" label="主机" width="140" show-overflow-tooltip>
        <template #default="{ row }">{{ row.agentId || "-" }}</template>
      </el-table-column>
      <el-table-column label="攻击链" min-width="320">
        <template #default="{ row }">
          <div class="camp-title">{{ row.title }}</div>
          <div class="camp-sub">{{ row.narrative }}</div>
        </template>
      </el-table-column>
      <el-table-column label="等级" width="90">
        <template #default="{ row }">
          <el-tag size="small" :type="severityTagType(row.severity)">{{ row.severity }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="环节" width="90">
        <template #default="{ row }">{{ row.stageCount }}</template>
      </el-table-column>
      <el-table-column label="事件" width="80">
        <template #default="{ row }">{{ row.incidentCount }}</template>
      </el-table-column>
      <el-table-column label="置信度" width="90">
        <template #default="{ row }">{{ (row.score * 100).toFixed(0) }}%</template>
      </el-table-column>
      <el-table-column label="状态" width="90">
        <template #default="{ row }">
          <el-tag size="small" :type="row.status === 'open' ? 'danger' : 'info'">
            {{ row.status === "open" ? "进行中" : "已闭合" }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="90" fixed="right">
        <template #default="{ row }">
          <el-button size="small" link type="primary" @click="openCampaign(row as EventCampaign)">
            事件
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-pagination
      v-model:current-page="pageNum"
      v-model:page-size="pageSize"
      :total="total"
      layout="total, prev, pager, next"
      class="page-pagination"
      @current-change="fetchData"
    />

    <!-- 攻击链关联事件 -->
    <el-dialog
      v-model="detailVisible"
      :title="current?.title || '攻击链'"
      width="860px"
      append-to-body
    >
      <div v-if="current">
        <el-alert :title="current.narrative" type="warning" :closable="false" class="hint" />
        <el-table :data="incidents" size="small" stripe>
          <el-table-column label="时间" width="160">
            <template #default="{ row }">{{ formatTime(row.firstSeen) }}</template>
          </el-table-column>
          <el-table-column prop="title" label="事件" min-width="260" show-overflow-tooltip />
          <el-table-column label="等级" width="80">
            <template #default="{ row }">
              <el-tag size="small" :type="severityTagType(row.severity)">{{ row.severity }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-tag size="small" :type="statusTagType(row.status)">
                {{ statusText(row.status) }}
              </el-tag>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ElMessage, ElMessageBox, type TableInstance } from "element-plus";

import EventCenterAPI from "@/api/eventcenter";
import type { EventCampaign, EventIncident } from "@/api/eventcenter/types";
import { useTableSelection } from "@/composables";
import { formatTime, severityTagType, statusTagType, statusText } from "./display";

const props = defineProps<{
  fixedAgentId?: string;
  agentId?: string;
  /** 从变更页跳转过来时需要直接打开的攻击链 ID。 */
  highlightId?: string;
}>();

const emit = defineEmits<{ changed: [] }>();

const loading = ref(false);
const tableRef = ref<TableInstance>();
/** 多选：选中的攻击链 ID 用于批量删除。 */
const { selectedIds, selectedCount, hasSelection, handleSelectionChange, clearSelection } =
  useTableSelection<EventCampaign>();
const list = ref<EventCampaign[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);

const detailVisible = ref(false);
const current = ref<EventCampaign | null>(null);
const incidents = ref<EventIncident[]>([]);

const currentAgentId = computed(() => props.fixedAgentId || props.agentId || "");

async function fetchData(): Promise<void> {
  loading.value = true;
  try {
    const result = await EventCenterAPI.getCampaigns({
      pageNum: pageNum.value,
      pageSize: pageSize.value,
      agentId: currentAgentId.value || undefined,
    });
    list.value = result.list;
    total.value = result.total;
    clearSelection();
    tableRef.value?.clearSelection();
  } finally {
    loading.value = false;
  }
}

/** removeSelected 删除选中的攻击链（所属事件保留，仅解除归属）。 */
async function removeSelected(): Promise<void> {
  const ids = selectedIds.value.map(String);
  if (!ids.length) return;
  try {
    await ElMessageBox.confirm(
      `确认删除选中的 ${ids.length} 条攻击链？攻击链下的事件会保留，只是不再归属该攻击链。`,
      "删除攻击链",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    const res = await EventCenterAPI.deleteCampaigns(ids);
    ElMessage.success(`已删除 ${res.removed} 条攻击链`);
    if (pageNum.value > 1 && res.removed >= list.value.length) {
      pageNum.value -= 1;
    }
    await fetchData();
    emit("changed");
  } catch {
    // 拦截器已提示
  }
}

async function openCampaign(row: EventCampaign): Promise<void> {
  await openCampaignById(row.id);
}

async function openCampaignById(id: string): Promise<void> {
  const detail = await EventCenterAPI.getCampaign(id);
  current.value = detail.campaign;
  incidents.value = detail.incidents;
  detailVisible.value = true;
}

defineExpose({
  refresh: fetchData,
});

onMounted(async () => {
  await fetchData();
  if (props.highlightId) {
    try {
      await openCampaignById(props.highlightId);
    } catch {
      // 攻击链可能已关闭/被清理：忽略打开失败，列表仍可正常查看。
    }
  }
});
</script>

<style scoped>
.hint {
  margin-bottom: 10px;
}
.tab-toolbar {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 8px;
}
.camp-title {
  font-size: 13px;
  font-weight: 600;
}
.camp-sub {
  display: -webkit-box;
  margin-top: 2px;
  overflow: hidden;
  -webkit-line-clamp: 2;
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
  -webkit-box-orient: vertical;
}
.page-pagination {
  justify-content: flex-end;
  margin-top: 12px;
}
</style>
