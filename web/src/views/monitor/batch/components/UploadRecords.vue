<template>
  <div class="records-panel">
    <div class="filter-bar">
      <el-select
        v-model="query.os"
        placeholder="全部系统"
        clearable
        size="default"
        class="filter-select"
        @change="handleSearch"
      >
        <el-option label="Linux" value="linux" />
        <el-option label="Windows" value="windows" />
      </el-select>
      <el-select
        v-model="query.status"
        placeholder="全部状态"
        clearable
        class="filter-select"
        @change="handleSearch"
      >
        <el-option
          v-for="item in statusOptions"
          :key="item.value"
          :label="item.label"
          :value="item.value"
        />
      </el-select>
      <el-input
        v-model="query.keyword"
        placeholder="操作人 / 目标目录 / 文件名"
        clearable
        class="keyword-input"
        @keyup.enter="handleSearch"
        @clear="handleSearch"
      />
      <el-button type="primary" @click="handleSearch">查询</el-button>
      <el-button @click="handleReset">重置</el-button>
      <div class="filter-actions">
        <el-button
          v-hasPerm="'monitor:batch:delete'"
          type="danger"
          plain
          :disabled="selectedRows.length === 0"
          @click="handleDelete(selectedRows.map((row) => row.id))"
        >
          删除所选（{{ selectedRows.length }}）
        </el-button>
        <el-button :loading="loading" @click="fetchData">刷新</el-button>
      </div>
    </div>

    <el-table
      ref="tableRef"
      v-loading="loading"
      :data="rows"
      row-key="id"
      stripe
      size="default"
      @selection-change="handleSelectionChange"
    >
      <el-table-column type="selection" width="46" />
      <el-table-column prop="id" label="ID" width="70" />
      <el-table-column label="系统" width="86">
        <template #default="{ row }">
          <el-tag size="small" :type="osTagType(row.os)" effect="plain">
            {{ osLabel(row.os) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="目标目录" min-width="190" show-overflow-tooltip>
        <template #default="{ row }">
          <span class="mono">{{ row.targetDir }}</span>
        </template>
      </el-table-column>
      <el-table-column label="文件" min-width="180" show-overflow-tooltip>
        <template #default="{ row }">
          <span>{{ row.files?.[0] || "-" }}</span>
          <span v-if="row.fileCount > 1" class="dim">等 {{ row.fileCount }} 个</span>
        </template>
      </el-table-column>
      <el-table-column label="机器" width="160">
        <template #default="{ row }">
          <span class="count-ok">{{ row.successCount }}</span>
          <span class="dim">/</span>
          <span class="count-bad">{{ row.failedCount }}</span>
          <span class="dim">/ 共 {{ row.total }} 台</span>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag size="small" :type="taskStatusTagType(row.status)">
            {{ taskStatusLabel(row.status) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="operator" label="操作人" width="100" show-overflow-tooltip />
      <el-table-column label="开始时间" width="166">
        <template #default="{ row }">{{ formatTime(row.startedAt) }}</template>
      </el-table-column>
      <el-table-column label="耗时" width="88">
        <template #default="{ row }">{{ formatDuration(row.durationMs) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="130" fixed="right">
        <template #default="{ row }">
          <el-button type="primary" size="small" link @click="openDetail(row as BatchUploadTask)">
            详情
          </el-button>
          <el-button
            v-hasPerm="'monitor:batch:delete'"
            type="danger"
            size="small"
            link
            @click="handleDelete([row.id])"
          >
            删除
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    <div class="pager">
      <el-pagination
        v-model:current-page="pageNum"
        v-model:page-size="pageSize"
        :total="total"
        :page-sizes="[10, 20, 50, 100]"
        layout="total, sizes, prev, pager, next, jumper"
        @current-change="fetchData"
        @size-change="handleSizeChange"
      />
    </div>

    <!-- 详情弹窗 -->
    <el-dialog
      v-model="detail.visible"
      :title="`上传记录 #${detail.task?.id ?? ''}`"
      width="980px"
      append-to-body
    >
      <div v-loading="detail.loading">
        <template v-if="detail.task">
          <el-descriptions :column="3" border size="small">
            <el-descriptions-item label="系统">
              <el-tag size="small" :type="osTagType(detail.task.os)" effect="plain">
                {{ osLabel(detail.task.os) }}
              </el-tag>
            </el-descriptions-item>
            <el-descriptions-item label="状态">
              <el-tag size="small" :type="taskStatusTagType(detail.task.status)">
                {{ taskStatusLabel(detail.task.status) }}
              </el-tag>
            </el-descriptions-item>
            <el-descriptions-item label="操作人">
              {{ detail.task.operator || "-" }}
            </el-descriptions-item>
            <el-descriptions-item label="目标目录" :span="3">
              <span class="mono">{{ detail.task.targetDir }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="文件" :span="3">
              <el-tag
                v-for="file in detail.task.files"
                :key="file"
                size="small"
                effect="plain"
                class="file-tag"
              >
                {{ file }}
              </el-tag>
              <span class="dim">
                共 {{ detail.task.fileCount }} 个 · {{ formatBytes(detail.task.totalBytes) }}
              </span>
            </el-descriptions-item>
            <el-descriptions-item label="目标机器">{{ detail.task.total }} 台</el-descriptions-item>
            <el-descriptions-item label="成功 / 失败">
              <span class="count-ok">{{ detail.task.successCount }}</span>
              /
              <span class="count-bad">{{ detail.task.failedCount }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="并发数">
              {{ detail.task.concurrency }}
            </el-descriptions-item>
            <el-descriptions-item label="开始时间">
              {{ formatTime(detail.task.startedAt) }}
            </el-descriptions-item>
            <el-descriptions-item label="结束时间">
              {{ formatTime(detail.task.finishedAt) }}
            </el-descriptions-item>
            <el-descriptions-item label="总耗时">
              {{ formatDuration(detail.task.durationMs) }}
            </el-descriptions-item>
          </el-descriptions>

          <el-table :data="detail.task.items ?? []" size="small" stripe class="detail-table">
            <el-table-column label="主机" min-width="170" show-overflow-tooltip>
              <template #default="{ row }">
                <span>{{ row.hostname || row.agentId }}</span>
                <span class="dim">（{{ row.agentId }}）</span>
              </template>
            </el-table-column>
            <el-table-column label="通道" width="96">
              <template #default="{ row }">
                <el-tag size="small" :type="channelTagType(row.channel)" effect="plain">
                  {{ channelLabel(row.channel) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="fileName" label="文件" min-width="130" show-overflow-tooltip />
            <el-table-column label="远端路径" min-width="210" show-overflow-tooltip>
              <template #default="{ row }">
                <span class="mono">{{ row.remotePath }}</span>
              </template>
            </el-table-column>
            <el-table-column label="大小" width="86">
              <template #default="{ row }">{{ formatBytes(row.size) }}</template>
            </el-table-column>
            <el-table-column label="结果" width="76">
              <template #default="{ row }">
                <el-tag size="small" :type="itemStatusTagType(row.status)">
                  {{ itemStatusLabel(row.status) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="失败原因" min-width="200" show-overflow-tooltip>
              <template #default="{ row }">{{ row.error || "-" }}</template>
            </el-table-column>
            <el-table-column label="耗时" width="80">
              <template #default="{ row }">{{ formatDuration(row.durationMs) }}</template>
            </el-table-column>
          </el-table>
        </template>
      </div>
      <template #footer>
        <el-button @click="detail.visible = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import type { TableInstance } from "element-plus";

import BatchAPI, { type BatchUploadTask } from "@/api/batch";
import {
  channelLabel,
  channelTagType,
  formatBytes,
  formatDuration,
  formatTime,
  itemStatusLabel,
  itemStatusTagType,
  osLabel,
  osTagType,
  taskStatusLabel,
  taskStatusTagType,
} from "../utils";

const props = defineProps<{
  active: boolean;
  version: number;
}>();

const statusOptions = [
  { label: "全部成功", value: "success" },
  { label: "部分成功", value: "partial" },
  { label: "全部失败", value: "failed" },
  { label: "执行中", value: "running" },
];

const loading = ref(false);
const rows = ref<BatchUploadTask[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);
const query = reactive({ os: "", status: "", keyword: "" });
const selectedRows = ref<BatchUploadTask[]>([]);
const tableRef = ref<TableInstance>();
const detail = reactive<{ visible: boolean; loading: boolean; task: BatchUploadTask | null }>({
  visible: false,
  loading: false,
  task: null,
});

function handleSelectionChange(selection: BatchUploadTask[]) {
  selectedRows.value = selection;
}

async function fetchData() {
  loading.value = true;
  try {
    const result = await BatchAPI.listUploads({
      pageNum: pageNum.value,
      pageSize: pageSize.value,
      os: query.os || undefined,
      status: query.status || undefined,
      keyword: query.keyword.trim() || undefined,
    });
    rows.value = result.list ?? [];
    total.value = result.total ?? 0;
    if (rows.value.length === 0 && pageNum.value > 1 && total.value > 0) {
      pageNum.value -= 1;
      await fetchData();
    }
  } catch {
    rows.value = [];
  } finally {
    loading.value = false;
  }
}

function handleSearch() {
  pageNum.value = 1;
  void fetchData();
}

function handleReset() {
  query.os = "";
  query.status = "";
  query.keyword = "";
  pageNum.value = 1;
  void fetchData();
}

function handleSizeChange() {
  pageNum.value = 1;
  void fetchData();
}

async function openDetail(row: BatchUploadTask) {
  detail.visible = true;
  detail.loading = true;
  detail.task = null;
  try {
    detail.task = await BatchAPI.getUpload(row.id);
  } catch {
    detail.visible = false;
  } finally {
    detail.loading = false;
  }
}

async function handleDelete(ids: number[]) {
  if (ids.length === 0) return;
  try {
    await ElMessageBox.confirm(
      `确认删除选中的 ${ids.length} 条上传记录？记录及其逐文件明细将一并删除，且不可恢复。`,
      "删除上传记录",
      { type: "warning", confirmButtonText: "删除", cancelButtonText: "取消" }
    );
  } catch {
    return;
  }
  try {
    const result = await BatchAPI.deleteUploads(ids);
    ElMessage.success(`已删除 ${result.removed} 条上传记录`);
    selectedRows.value = [];
    tableRef.value?.clearSelection();
    await fetchData();
  } catch {
    // 全局拦截器已提示错误
  }
}

watch(
  () => props.active,
  (active) => {
    if (active) void fetchData();
  }
);

watch(
  () => props.version,
  () => {
    if (props.active) void fetchData();
  }
);

onMounted(() => {
  if (props.active) void fetchData();
});
</script>

<style scoped>
.filter-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-bottom: 12px;
}
.filter-select {
  width: 130px;
}
.keyword-input {
  width: 230px;
}
.filter-actions {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
.mono {
  font-family: var(--el-font-family-mono, Consolas, Monaco, monospace);
  font-size: 12px;
}
.dim {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.count-ok {
  font-weight: 600;
  color: var(--el-color-success);
}
.count-bad {
  font-weight: 600;
  color: var(--el-color-danger);
}
.detail-table {
  margin-top: 12px;
}
.file-tag {
  margin-right: 6px;
  margin-bottom: 4px;
}
</style>
