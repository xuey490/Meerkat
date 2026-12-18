<template>
  <div class="safety-tab">
    <!-- 隔离文件（可还原） -->
    <el-card shadow="never" class="block-card">
      <template #header>
        <div class="card-header">
          <span>隔离文件（可还原）</span>
          <div class="header-right">
            <el-button
              v-hasPerm="'monitor:eventcenter:quarantine'"
              type="danger"
              plain
              size="small"
              :disabled="!hasQueSelection"
              @click="removeSelectedQuarantine"
            >
              删除所选{{ queSelectedCount ? `（${queSelectedCount}）` : "" }}
            </el-button>
            <span class="mute">共 {{ quarantineTotal }}</span>
          </div>
        </div>
      </template>
      <el-table
        ref="queTableRef"
        v-loading="queLoading"
        :data="quarantine"
        stripe
        @selection-change="handleQueSelectionChange"
      >
        <el-table-column type="selection" width="42" fixed="left" align="center" />
        <el-table-column label="时间" width="160">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column v-if="!fixedAgentId" label="主机" width="130" show-overflow-tooltip>
          <template #default="{ row }">{{ agentLabel(String(row.agentId)) }}</template>
        </el-table-column>
        <el-table-column prop="originalPath" label="文件" min-width="280" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="mono">{{ row.originalPath }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="reason" label="原因" min-width="180" show-overflow-tooltip />
        <el-table-column label="大小" width="90">
          <template #default="{ row }">{{ formatSize(row.size) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.restoredAt ? 'success' : 'warning'">
              {{ row.restoredAt ? "已还原" : "隔离中" }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="140" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="!(row as QuarantineItem).restoredAt"
              v-hasPerm="'monitor:eventcenter:quarantine'"
              size="small"
              link
              type="primary"
              @click="restore(row as QuarantineItem)"
            >
              还原
            </el-button>
            <el-button
              v-hasPerm="'monitor:eventcenter:quarantine'"
              size="small"
              link
              type="danger"
              @click="remove(row as QuarantineItem)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-model:current-page="quePage"
        v-model:page-size="queSize"
        :total="quarantineTotal"
        layout="total, prev, pager, next"
        class="page-pagination"
        @current-change="fetchQuarantine"
      />
    </el-card>

    <!-- 临时封禁的 IP -->
    <el-card shadow="never" class="block-card">
      <template #header>
        <div class="card-header">
          <span>临时封禁的 IP</span>
          <div class="header-right">
            <el-button
              v-hasPerm="'monitor:eventcenter:block'"
              type="danger"
              plain
              size="small"
              :disabled="!hasBlockSelection"
              @click="removeSelectedBlocks"
            >
              删除所选{{ blockSelectedCount ? `（${blockSelectedCount}）` : "" }}
            </el-button>
            <el-checkbox v-model="blocksActiveOnly" @change="fetchBlocks">只看生效中</el-checkbox>
            <span class="mute">共 {{ blocksTotal }}</span>
          </div>
        </div>
      </template>
      <el-table
        ref="blockTableRef"
        v-loading="blocksLoading"
        :data="blocks"
        stripe
        @selection-change="handleBlockSelectionChange"
      >
        <el-table-column type="selection" width="42" fixed="left" align="center" />
        <el-table-column label="时间" width="160">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column v-if="!fixedAgentId" label="主机" width="130" show-overflow-tooltip>
          <template #default="{ row }">{{ agentLabel(String(row.agentId)) }}</template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" width="150">
          <template #default="{ row }">
            <span class="mono">{{ row.ip }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="reason" label="原因" min-width="220" show-overflow-tooltip />
        <el-table-column label="到期" width="160">
          <template #default="{ row }">{{ formatTime(row.expiresAt) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="isActiveBlock(row as BlockedIP) ? 'danger' : 'info'">
              {{ isActiveBlock(row as BlockedIP) ? "生效中" : "已解封" }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="isActiveBlock(row as BlockedIP)"
              v-hasPerm="'monitor:eventcenter:block'"
              size="small"
              link
              type="primary"
              @click="unblock(row as BlockedIP)"
            >
              解封
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-model:current-page="blocksPage"
        v-model:page-size="blocksSize"
        :total="blocksTotal"
        layout="total, prev, pager, next"
        class="page-pagination"
        @current-change="fetchBlocks"
      />
    </el-card>

    <!-- 数据保留与清理 -->
    <el-card v-if="!readonly" shadow="never" class="block-card">
      <template #header>
        <div class="card-header">
          <span>数据保留与清理</span>
          <div class="header-right">
            <el-button v-hasPerm="'monitor:eventcenter:config'" size="small" @click="previewPurge">
              预览可清理量
            </el-button>
            <el-button
              v-hasPerm="'monitor:eventcenter:config'"
              size="small"
              type="primary"
              :loading="purging"
              @click="purgeNow"
            >
              立即清理
            </el-button>
          </div>
        </div>
      </template>

      <el-form inline>
        <el-form-item label="事件与信号保留">
          <el-input-number v-model="retention.signalDays" :min="0" :max="3650" />
          <span class="unit">天</span>
          <el-button
            v-hasPerm="'monitor:eventcenter:config'"
            size="small"
            class="apply-btn"
            @click="saveRetentionPolicy"
          >
            保存
          </el-button>
        </el-form-item>
        <el-form-item label="动作审计保留">
          <el-input-number v-model="retention.actionDays" :min="0" :max="3650" />
          <span class="unit">天</span>
        </el-form-item>
      </el-form>
      <div class="form-help">
        同时用于信号、事件、运行记录三项（默认 30 天）；动作审计建议不低于 180 天。填 0
        表示永久保留。
        采集器每小时自动清理一次过期数据；待处置事件连同它的信号与动作链永不自动删除。
      </div>

      <el-table :data="retentionStats" size="small" stripe class="retention-table">
        <el-table-column label="数据表" min-width="200">
          <template #default="{ row }">{{ tableName(row.table) }}</template>
        </el-table-column>
        <el-table-column prop="rows" label="行数" width="110" />
        <el-table-column label="保留天数" width="110">
          <template #default="{ row }">{{ row.days === 0 ? "永久" : `${row.days} 天` }}</template>
        </el-table-column>
        <el-table-column label="最早记录" min-width="170">
          <template #default="{ row }">{{ row.oldest ? formatTime(row.oldest) : "-" }}</template>
        </el-table-column>
      </el-table>

      <div class="danger-zone">
        <div class="danger-title">清空事件历史</div>
        <div class="form-help">
          把事件、信号、运行记录、动作审计、隔离项、封禁记录全部删除，等于把事件中心归零重来。
          隔离的文件副本会被永久删除（无法再还原），所有 IP 封禁会被解除。这个操作不可撤销。
        </div>
        <el-button
          v-hasPerm="'monitor:eventcenter:config'"
          size="small"
          type="danger"
          plain
          @click="resetHistory"
        >
          清空全部事件历史
        </el-button>
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ElMessage, ElMessageBox, type TableInstance } from "element-plus";

import EventCenterAPI from "@/api/eventcenter";
import type {
  BlockedIP,
  QuarantineItem,
  RetentionPolicy,
  RetentionStat,
} from "@/api/eventcenter/types";
import { useTableSelection } from "@/composables";
import { formatSize, formatTime } from "./display";

const props = defineProps<{
  fixedAgentId?: string;
  agentId?: string;
  readonly?: boolean;
  /** 主机 id → 名称映射。 */
  agentNames?: Record<string, string>;
}>();

const currentAgentId = computed(() => props.fixedAgentId || props.agentId || "");
const readonly = computed(() => !!props.readonly);

const emit = defineEmits<{ changed: [] }>();

// --- 隔离 ---
const queLoading = ref(false);
const queTableRef = ref<TableInstance>();
const quarantine = ref<QuarantineItem[]>([]);
const quarantineTotal = ref(0);
const quePage = ref(1);
const queSize = ref(10);
/** 多选：选中的隔离记录 ID 用于批量删除。 */
const {
  selectedIds: queSelectedIds,
  selectedCount: queSelectedCount,
  hasSelection: hasQueSelection,
  handleSelectionChange: handleQueSelectionChange,
  clearSelection: clearQueSelection,
} = useTableSelection<QuarantineItem>();

// --- 封禁 ---
const blocksLoading = ref(false);
const blockTableRef = ref<TableInstance>();
const blocks = ref<BlockedIP[]>([]);
const blocksTotal = ref(0);
const blocksPage = ref(1);
const blocksSize = ref(10);
const blocksActiveOnly = ref(false);
/** 多选：选中的封禁记录 ID 用于批量删除。 */
const {
  selectedIds: blockSelectedIds,
  selectedCount: blockSelectedCount,
  hasSelection: hasBlockSelection,
  handleSelectionChange: handleBlockSelectionChange,
  clearSelection: clearBlockSelection,
} = useTableSelection<BlockedIP>();

// --- 保留 ---
const retention = ref<RetentionPolicy>({
  signalDays: 30,
  incidentDays: 30,
  actionDays: 180,
  runDays: 30,
  quarantineDays: 30,
  blockDays: 30,
});
const retentionStats = ref<RetentionStat[]>([]);
const purging = ref(false);

function agentLabel(agentId: string): string {
  return (agentId && props.agentNames?.[agentId]) || agentId || "-";
}

function tableName(table: string): string {
  const map: Record<string, string> = {
    signals: "信号 signals",
    incidents: "事件 incidents",
    actions: "动作审计 actions",
    runs: "运行记录 runs",
    quarantine: "隔离项 quarantine",
    blocks: "封禁记录 blocks",
  };
  return map[table] || table;
}

function isActiveBlock(row: BlockedIP): boolean {
  return !row.releasedAt && new Date(row.expiresAt).getTime() > Date.now();
}

async function fetchQuarantine(): Promise<void> {
  queLoading.value = true;
  try {
    const result = await EventCenterAPI.getQuarantine({
      pageNum: quePage.value,
      pageSize: queSize.value,
      agentId: currentAgentId.value || undefined,
    });
    quarantine.value = result.list;
    quarantineTotal.value = result.total;
    clearQueSelection();
    queTableRef.value?.clearSelection();
  } finally {
    queLoading.value = false;
  }
}

async function fetchBlocks(): Promise<void> {
  blocksLoading.value = true;
  try {
    const result = await EventCenterAPI.getBlocks(
      {
        pageNum: blocksPage.value,
        pageSize: blocksSize.value,
        agentId: currentAgentId.value || undefined,
      },
      blocksActiveOnly.value
    );
    blocks.value = result.list;
    blocksTotal.value = result.total;
    clearBlockSelection();
    blockTableRef.value?.clearSelection();
  } finally {
    blocksLoading.value = false;
  }
}

async function restore(row: QuarantineItem): Promise<void> {
  try {
    await ElMessageBox.confirm(`还原文件到原路径 ${row.originalPath}？`, "还原确认", {
      confirmButtonText: "还原",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  try {
    await EventCenterAPI.restoreQuarantine(row.id);
    ElMessage.success("已还原");
    void fetchQuarantine();
  } catch {
    // 拦截器已提示
  }
}

async function remove(row: QuarantineItem): Promise<void> {
  const withFile = !row.restoredAt;
  try {
    await ElMessageBox.confirm(
      withFile
        ? `删除隔离记录并永久删除远端副本 ${row.storedPath}？不可恢复。`
        : "删除这条已还原的隔离记录？",
      "删除确认",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    await EventCenterAPI.deleteQuarantine(row.id, withFile);
    ElMessage.success("已删除");
    void fetchQuarantine();
  } catch {
    // 拦截器已提示
  }
}

async function unblock(row: BlockedIP): Promise<void> {
  try {
    await ElMessageBox.confirm(`解除对 ${row.ip} 的封禁？`, "解封确认", {
      confirmButtonText: "解封",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  try {
    await EventCenterAPI.unblockIP(row.id);
    ElMessage.success("已解封");
    void fetchBlocks();
  } catch {
    // 拦截器已提示
  }
}

/** removeSelectedQuarantine 批量删除选中的隔离记录（仍在隔离中的连远端副本一起删，不可逆）。 */
async function removeSelectedQuarantine(): Promise<void> {
  const ids = queSelectedIds.value.map(Number);
  if (!ids.length) return;
  const withFileCount = quarantine.value.filter(
    (item) => ids.includes(item.id) && !item.restoredAt
  ).length;
  try {
    await ElMessageBox.confirm(
      withFileCount > 0
        ? `确认删除选中的 ${ids.length} 条隔离记录？其中 ${withFileCount} 条仍在隔离中，会同时永久删除远端文件副本，无法恢复。`
        : `确认删除选中的 ${ids.length} 条已还原的隔离记录？`,
      "删除确认",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    const res = await EventCenterAPI.deleteQuarantineBatch(ids, true);
    ElMessage.success(`已删除 ${res.removed} 条隔离记录`);
    if (quePage.value > 1 && res.removed >= quarantine.value.length) {
      quePage.value -= 1;
    }
    await fetchQuarantine();
    emit("changed");
  } catch {
    // 拦截器已提示
  }
}

/** removeSelectedBlocks 批量删除选中的封禁记录（生效中的先解封再删记录）。 */
async function removeSelectedBlocks(): Promise<void> {
  const ids = blockSelectedIds.value.map(Number);
  if (!ids.length) return;
  const activeCount = blocks.value.filter(
    (item) => ids.includes(item.id) && isActiveBlock(item)
  ).length;
  try {
    await ElMessageBox.confirm(
      activeCount > 0
        ? `确认删除选中的 ${ids.length} 条封禁记录？其中 ${activeCount} 条仍在生效，会先解封对应 IP 再删除记录。`
        : `确认删除选中的 ${ids.length} 条封禁记录？`,
      "删除确认",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    const res = await EventCenterAPI.deleteBlocks(ids);
    if (res.failed > 0) {
      ElMessage.warning(`已删除 ${res.removed} 条，${res.failed} 条解封失败已保留`);
    } else {
      ElMessage.success(`已删除 ${res.removed} 条封禁记录`);
    }
    if (blocksPage.value > 1 && res.removed >= blocks.value.length) {
      blocksPage.value -= 1;
    }
    await fetchBlocks();
    emit("changed");
  } catch {
    // 拦截器已提示
  }
}

async function fetchSettings(): Promise<void> {
  try {
    const settings = await EventCenterAPI.getSettings();
    retention.value = settings.retention;
    retentionStats.value = settings.stats;
  } catch {
    // 拦截器已提示
  }
}

async function saveRetentionPolicy(): Promise<void> {
  try {
    await EventCenterAPI.updateRetention(retention.value);
    ElMessage.success("已保存，立即生效");
    void fetchSettings();
  } catch {
    // 拦截器已提示
  }
}

async function previewPurge(): Promise<void> {
  try {
    const res = await EventCenterAPI.purgeRetention("all", true);
    ElMessage.info(`按当前保留策略，预计可清理 ${res.total} 条记录（未删除）`);
  } catch {
    // 拦截器已提示
  }
}

async function purgeNow(): Promise<void> {
  try {
    await ElMessageBox.confirm("立即按保留策略清理过期数据？待处置事件不受影响。", "清理确认", {
      confirmButtonText: "清理",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  purging.value = true;
  try {
    const res = await EventCenterAPI.purgeRetention("all", false);
    if (res.total === 0) {
      ElMessage.info("没有需要清理的数据");
    } else {
      ElMessage.success(`已清理 ${res.total} 条记录`);
    }
    void fetchSettings();
    void fetchQuarantine();
    void fetchBlocks();
  } catch {
    // 拦截器已提示
  } finally {
    purging.value = false;
  }
}

async function resetHistory(): Promise<void> {
  try {
    const res = await EventCenterAPI.resetHistory("all", true);
    await ElMessageBox.confirm(
      `预览：将清空 ${res.total} 条记录（信号 ${res.signals}、事件 ${res.incidents}、运行 ${res.runs}、动作 ${res.actions}）。确认清空全部事件历史？此操作不可撤销。`,
      "危险操作",
      { confirmButtonText: "确认清空", cancelButtonText: "取消", type: "error" }
    );
  } catch {
    return;
  }
  try {
    const res = await EventCenterAPI.resetHistory("all", false, "RESET");
    ElMessage.success(`已清空 ${res.total} 条记录`);
    void fetchSettings();
    void fetchQuarantine();
    void fetchBlocks();
  } catch {
    // 拦截器已提示
  }
}

defineExpose({
  refresh: () => {
    void fetchQuarantine();
    void fetchBlocks();
    void fetchSettings();
  },
});

onMounted(() => {
  void fetchQuarantine();
  void fetchBlocks();
  void fetchSettings();
});
</script>

<style scoped>
.block-card {
  margin-bottom: 14px;
}
.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.header-right {
  display: flex;
  gap: 10px;
  align-items: center;
}
.mute {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.unit {
  margin-left: 6px;
  color: var(--el-text-color-secondary);
}
.apply-btn {
  margin-left: 10px;
}
.form-help {
  margin-bottom: 10px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}
.retention-table {
  margin-top: 6px;
}
.mono {
  font-family: "JetBrains Mono", Consolas, monospace;
  font-size: 12px;
}
.page-pagination {
  justify-content: flex-end;
  margin-top: 10px;
}
.danger-zone {
  padding: 12px;
  margin-top: 12px;
  border: 1px solid var(--el-color-danger-light-7);
  border-radius: 6px;
}
.danger-title {
  margin-bottom: 6px;
  font-weight: 600;
  color: var(--el-color-danger);
}
</style>
