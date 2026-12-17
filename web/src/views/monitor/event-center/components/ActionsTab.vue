<template>
  <div class="actions-tab">
    <el-form inline class="filter-form">
      <el-form-item>
        <el-select
          v-model="tool"
          placeholder="全部工具"
          clearable
          filterable
          style="width: 180px"
          @change="fetchData"
        >
          <el-option v-for="t in toolOptions" :key="t" :value="t" :label="t" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-select
          v-model="verdict"
          placeholder="全部裁决"
          clearable
          style="width: 130px"
          @change="fetchData"
        >
          <el-option v-for="v in verdictOptions" :key="v.value" :value="v.value" :label="v.label" />
        </el-select>
      </el-form-item>
      <el-form-item class="filter-grow">
        <el-input
          v-model="keyword"
          placeholder="搜索工具或结果内容"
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
      <el-table-column label="时间" width="160">
        <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
      </el-table-column>
      <el-table-column v-if="!fixedAgentId" label="主机" width="130" show-overflow-tooltip>
        <template #default="{ row }">{{ agentLabel(row as EventAction) }}</template>
      </el-table-column>
      <el-table-column prop="tool" label="工具" width="150">
        <template #default="{ row }">
          <span class="mono">{{ row.tool }}</span>
        </template>
      </el-table-column>
      <el-table-column label="风险" width="80">
        <template #default="{ row }">
          <el-tag size="small" :type="riskTagType(row.risk)">{{ row.risk || "-" }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="裁决" width="90">
        <template #default="{ row }">
          <el-tag size="small" :type="verdictTagType(row.verdict)">
            {{ verdictText(row.verdict) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="耗时" width="90">
        <template #default="{ row }">{{ row.durationMs ? `${row.durationMs}ms` : "-" }}</template>
      </el-table-column>
      <el-table-column prop="args" label="命令/参数" min-width="220" show-overflow-tooltip>
        <template #default="{ row }">
          <span class="mono">{{ row.args || "-" }}</span>
        </template>
      </el-table-column>
      <el-table-column prop="result" label="结果" min-width="200" show-overflow-tooltip />
      <el-table-column prop="operator" label="操作人" width="100" />
      <el-table-column label="来源" width="100">
        <template #default="{ row }">
          <el-tag size="small" :type="sourceTagType(row.source)">
            {{ sourceText(row.source) }}
          </el-tag>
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
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ElMessage, ElMessageBox, type TableInstance } from "element-plus";

import EventCenterAPI from "@/api/eventcenter";
import type { EventAction } from "@/api/eventcenter/types";
import { useTableSelection } from "@/composables";
import { formatTime, verdictTagType, verdictText } from "./display";

const props = defineProps<{
  fixedAgentId?: string;
  agentId?: string;
  /** 主机 id → 名称映射（列表展示主机名）。 */
  agentNames?: Record<string, string>;
}>();

const emit = defineEmits<{ changed: [] }>();

const loading = ref(false);
const tableRef = ref<TableInstance>();
/** 多选：选中的动作审计 ID 用于批量删除。 */
const { selectedIds, selectedCount, hasSelection, handleSelectionChange, clearSelection } =
  useTableSelection<EventAction>();
const list = ref<EventAction[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);
const tool = ref("");
const verdict = ref("");
const keyword = ref("");

const currentAgentId = computed(() => props.fixedAgentId || props.agentId || "");

const toolOptions = [
  "quarantine_file",
  "restore_quarantine",
  "freeze_process",
  "resume_process",
  "block_ip",
  "unblock_ip",
  "truncate_log",
  "snapshot_path",
  "terminal_exec",
  "exec_command",
  "read_file",
  "search_logs",
  "list_processes",
];

const verdictOptions = [
  { value: "allow", label: "放行" },
  { value: "confirm", label: "已确认" },
  { value: "deny", label: "拒绝" },
  { value: "shadow", label: "影子" },
];

function agentLabel(row: EventAction): string {
  return (row.agentId && props.agentNames?.[row.agentId]) || row.agentId || "-";
}

function riskTagType(risk: string): "info" | "warning" | "danger" {
  switch (risk) {
    case "readonly":
    case "low":
      return "info";
    case "medium":
      return "warning";
    default:
      return "danger";
  }
}

function sourceText(source: string): string {
  const map: Record<string, string> = {
    ai: "AI 助手",
    eventcenter: "事件处置",
    manual: "人工",
  };
  return map[source] || source || "-";
}

function sourceTagType(source: string): "warning" | "primary" | "info" {
  switch (source) {
    case "ai":
      return "warning";
    case "eventcenter":
      return "primary";
    default:
      return "info";
  }
}

async function fetchData(): Promise<void> {
  loading.value = true;
  try {
    const result = await EventCenterAPI.getActions({
      pageNum: pageNum.value,
      pageSize: pageSize.value,
      agentId: currentAgentId.value || undefined,
      tool: tool.value || undefined,
      verdict: verdict.value || undefined,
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

/** removeSelected 批量删除选中的动作审计记录（不可逆，先确认）。 */
async function removeSelected(): Promise<void> {
  const ids = selectedIds.value.map(Number);
  if (!ids.length) return;
  try {
    await ElMessageBox.confirm(
      `确认删除选中的 ${ids.length} 条动作审计记录？动作审计是处置留痕，删除后不可恢复。`,
      "删除动作审计",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    const res = await EventCenterAPI.deleteActions(ids);
    ElMessage.success(`已删除 ${res.removed} 条动作审计记录`);
    if (pageNum.value > 1 && res.removed >= list.value.length) {
      pageNum.value -= 1;
    }
    await fetchData();
    emit("changed");
  } catch {
    // 拦截器已提示
  }
}

function resetFilters(): void {
  tool.value = "";
  verdict.value = "";
  keyword.value = "";
  pageNum.value = 1;
  void fetchData();
}

defineExpose({
  refresh: fetchData,
});

onMounted(fetchData);
</script>

<style scoped>
.filter-form {
  margin-bottom: 8px;
}
.filter-grow {
  flex: 1;
}
.filter-grow :deep(.el-form-item__content) {
  min-width: 220px;
}
.mono {
  font-family: "JetBrains Mono", Consolas, monospace;
  font-size: 12px;
}
.page-pagination {
  justify-content: flex-end;
  margin-top: 12px;
}
</style>
