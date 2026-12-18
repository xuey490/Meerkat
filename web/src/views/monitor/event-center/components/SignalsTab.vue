<template>
  <div class="signals-tab">
    <el-form inline class="filter-form">
      <el-form-item>
        <el-select
          v-model="kind"
          placeholder="全部类型"
          clearable
          style="width: 170px"
          @change="fetchData"
        >
          <el-option
            v-for="k in kindOptions"
            :key="k.value"
            :value="k.value"
            :label="k.label"
            :disabled="isKindDisabled(k.value)"
          >
            <span class="kind-option">
              {{ k.label }}
              <el-tooltip
                v-if="disabledReason(k.value)"
                :content="disabledReason(k.value)"
                placement="right"
              >
                <el-icon class="kind-warn"><WarningFilled /></el-icon>
              </el-tooltip>
            </span>
          </el-option>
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
          placeholder="搜索对象或信号内容"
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
      <template #empty>
        <div class="empty-hint">
          <p>{{ emptyText }}</p>
          <p v-if="emptySubText" class="empty-sub">{{ emptySubText }}</p>
        </div>
      </template>
      <el-table-column label="时间" width="150">
        <template #default="{ row }">
          <div>{{ formatTime(row.observedAt).slice(0, 10) }}</div>
          <div class="time-sub">{{ formatTime(row.observedAt).slice(11) }}</div>
        </template>
      </el-table-column>
      <el-table-column v-if="!fixedAgentId" label="主机" width="130" show-overflow-tooltip>
        <template #default="{ row }">{{ row.agentName || row.agentId || "-" }}</template>
      </el-table-column>
      <el-table-column label="类型" width="90">
        <template #default="{ row }">{{ kindLabel(row.kind) }}</template>
      </el-table-column>
      <el-table-column label="等级" width="90">
        <template #default="{ row }">
          <el-tag size="small" :type="severityTagType(row.severity)">{{ row.severity }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="subject" label="对象" min-width="180" show-overflow-tooltip>
        <template #default="{ row }">
          <span class="mono">{{ row.subject }}</span>
        </template>
      </el-table-column>
      <el-table-column prop="message" label="内容" min-width="320" show-overflow-tooltip />
    </el-table>

    <div class="table-foot">
      <span class="mute">共 {{ total }} · 信号按保留天数自动清理，待处置事件不受影响</span>
      <el-pagination
        v-model:current-page="pageNum"
        v-model:page-size="pageSize"
        :total="total"
        layout="prev, pager, next"
        class="page-pagination"
        @current-change="fetchData"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { WarningFilled } from "@element-plus/icons-vue";
import { ElMessage, ElMessageBox, type TableInstance } from "element-plus";

import EventCenterAPI from "@/api/eventcenter";
import type { AgentCapabilities, EventSignal, SignalKind } from "@/api/eventcenter/types";
import { useTableSelection } from "@/composables";
import { formatTime, severityTagType } from "./display";

const props = defineProps<{
  fixedAgentId?: string;
  agentId?: string;
}>();

const emit = defineEmits<{ changed: [] }>();

const loading = ref(false);
const tableRef = ref<TableInstance>();
/** 多选：选中的信号 ID 用于批量删除。 */
const { selectedIds, selectedCount, hasSelection, handleSelectionChange, clearSelection } =
  useTableSelection<EventSignal>();
const list = ref<EventSignal[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);
const kind = ref("");
const severity = ref("");
const keyword = ref("");

// 当前主机的感知能力表（Agent 心跳上报，旧版 Agent 回退按平台推断）。
const caps = ref<AgentCapabilities | null>(null);

const severityOptions = ["critical", "high", "medium", "low", "info"];

// 类型清单。file 的语义与「变更 change」不同：change 是配置/服务/账号等
// 事实变更；file 是安全发现（WebShell / 关键文件篡改 / authorized_keys
// 后门 / 启动项持久化），对齐 OpsMini 的 filewatch。
const kindOptions: { value: SignalKind; label: string; hint?: string }[] = [
  { value: "metric", label: "指标 metric" },
  { value: "log", label: "日志 log", hint: "日志异常增长（EWMA 基线检测）" },
  { value: "auth", label: "登录 auth", hint: "登录异常（爆破 / 首次 IP / 非工作时段）" },
  {
    value: "file",
    label: "文件 file",
    hint: "安全发现：WebShell / 关键文件篡改（配置类变更在「变更 change」里）",
  },
  { value: "proc", label: "进程 proc", hint: "可疑进程（挖矿 / 反弹 Shell / Web 服务派生 Shell）" },
  { value: "net", label: "网络 net", hint: "异常外联（可疑端口 / Web 服务非常规外联）" },
  { value: "change", label: "变更 change", hint: "配置 / 服务 / 账号 / 防火墙 / 定时任务变更" },
];

const currentAgentId = computed(() => props.fixedAgentId || props.agentId || "");

// 按主机的能力表禁用不可用类型。「全部主机」视图能力因主机而异，不做禁用。
function isKindDisabled(value: string): boolean {
  if (!currentAgentId.value || !caps.value) {
    return false;
  }
  const found = caps.value.capabilities.find((c) => c.key === value);
  return found ? !found.enabled : false;
}

function disabledReason(value: string): string {
  if (!isKindDisabled(value)) {
    return "";
  }
  const found = caps.value?.capabilities.find((c) => c.key === value);
  return found?.reason || "当前主机不支持该类信号采集";
}

function kindLabel(kind: string): string {
  const found = kindOptions.find((k) => k.value === kind);
  return found ? found.label : kind;
}

// 空态文案：区分「当前主机不支持」与「暂无数据」——空列表被读成
// 「一切正常」而实际是「根本没人看」是最危险的误读（对齐 OpsMini）。
const emptyText = computed(() => {
  if (kind.value && isKindDisabled(kind.value)) {
    return "该主机不支持此类信号采集";
  }
  return "暂无数据";
});

const emptySubText = computed(() => {
  if (kind.value && isKindDisabled(kind.value)) {
    return disabledReason(kind.value) || undefined;
  }
  return undefined;
});

async function fetchCapabilities(): Promise<void> {
  caps.value = null;
  if (!currentAgentId.value) {
    return;
  }
  try {
    const result = await EventCenterAPI.getCapabilities(currentAgentId.value);
    caps.value = result.list.find((a) => a.agentId === currentAgentId.value) || null;
  } catch {
    // 能力查询失败不阻塞信号流：下拉照常显示，禁用逻辑退化为「不禁用」。
    caps.value = null;
  }
}

async function fetchData(): Promise<void> {
  loading.value = true;
  try {
    const result = await EventCenterAPI.getSignals({
      pageNum: pageNum.value,
      pageSize: pageSize.value,
      agentId: currentAgentId.value || undefined,
      kind: kind.value || undefined,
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

/** removeSelected 批量删除选中的信号（待处置事件本身不受影响）。 */
async function removeSelected(): Promise<void> {
  const ids = selectedIds.value.map(String);
  if (!ids.length) return;
  try {
    await ElMessageBox.confirm(
      `确认删除选中的 ${ids.length} 条信号？事件本身不受影响，但事件详情里将不再展示这些信号。此操作不可撤销。`,
      "删除信号",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    const res = await EventCenterAPI.deleteSignals(ids);
    ElMessage.success(`已删除 ${res.removed} 条信号`);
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
  kind.value = "";
  severity.value = "";
  keyword.value = "";
  pageNum.value = 1;
  void fetchData();
}

watch(
  () => currentAgentId.value,
  () => {
    // 换主机后原选中类型可能不可用：清掉，避免「看着有筛选、实际查不到」。
    if (kind.value && isKindDisabled(kind.value)) {
      kind.value = "";
    }
    void fetchCapabilities();
  }
);

defineExpose({
  refresh: fetchData,
});

onMounted(() => {
  void fetchCapabilities();
  void fetchData();
});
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
.kind-option {
  display: inline-flex;
  gap: 4px;
  align-items: center;
}
.kind-warn {
  font-size: 13px;
  color: var(--el-color-warning);
}
.empty-hint {
  padding: 24px 0;
  color: var(--el-text-color-secondary);
  text-align: center;
}
.empty-sub {
  max-width: 480px;
  margin-top: 4px;
  margin-right: auto;
  margin-left: auto;
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}
.time-sub {
  font-size: 11px;
  color: var(--el-text-color-secondary);
}
.mono {
  font-family: "JetBrains Mono", Consolas, monospace;
  font-size: 12px;
}
.table-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 10px;
}
.mute {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.page-pagination {
  justify-content: flex-end;
}
</style>
