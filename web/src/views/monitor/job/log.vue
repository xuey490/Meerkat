<template>
  <div class="monitor-page">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>任务执行日志</span>
          <div class="card-header__actions">
            <el-button
              v-hasPerm="'monitor:job-log:delete'"
              type="danger"
              size="small"
              plain
              :disabled="!hasSelection"
              @click="handleCleanSelected"
            >
              清理选中
            </el-button>
            <el-button
              v-hasPerm="'monitor:job-log:delete'"
              type="danger"
              size="small"
              @click="handleClean"
            >
              清空日志
            </el-button>
          </div>
        </div>
      </template>

      <el-form :model="searchForm" inline class="search-form">
        <el-form-item label="任务名称">
          <el-input
            v-model="searchForm.jobName"
            placeholder="请输入任务名称筛选"
            clearable
            style="width: 220px"
          />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" @click="fetchData">查询</el-button>
          <el-button @click="resetSearch">重置</el-button>
        </el-form-item>
      </el-form>

      <el-table v-loading="loading" :data="list" stripe @selection-change="handleSelectionChange">
        <el-table-column type="selection" width="42" fixed="left" align="center" />
        <el-table-column prop="id" label="ID" width="70" />
        <el-table-column prop="name" label="任务名称" min-width="160" show-overflow-tooltip />
        <el-table-column prop="group" label="任务组" width="100" />
        <el-table-column
          prop="invokeTarget"
          label="调用目标"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column prop="jobMessage" label="日志信息" min-width="260" show-overflow-tooltip />
        <el-table-column label="执行状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.status === '0' ? 'success' : 'danger'">
              {{ row.status === "0" ? "成功" : "失败" }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="exceptionInfo"
          label="异常信息"
          min-width="200"
          show-overflow-tooltip
        />
        <el-table-column label="执行时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
        </el-table-column>
      </el-table>

      <el-pagination
        v-model:current-page="pageNum"
        v-model:page-size="pageSize"
        :total="total"
        :page-sizes="[10, 20, 50]"
        layout="total, sizes, prev, pager, next, jumper"
        class="pagination"
        @size-change="fetchData"
        @current-change="fetchData"
      />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import MonitorAPI from "@/api/monitor";
import type { JobLog } from "@/api/monitor";
import { useTableSelection } from "@/composables";
import { formatDateTime } from "@/utils/format";

const loading = ref(false);
const list = ref<JobLog[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);

/** 多选：选中的日志 ID 用于批量清理。 */
const { selectedIds, hasSelection, handleSelectionChange, clearSelection } =
  useTableSelection<JobLog>();

const searchForm = reactive({ jobName: "" });

// formatDateTime 已收编至 @/utils/format（P2-3），模板中直接使用导入的实现。

function resetSearch() {
  searchForm.jobName = "";
  pageNum.value = 1;
  fetchData();
}

async function fetchData() {
  loading.value = true;
  try {
    const res = await MonitorAPI.getJobLogs({
      pageNum: pageNum.value,
      pageSize: pageSize.value,
      jobName: searchForm.jobName,
    });
    list.value = res.list;
    total.value = res.total;
  } finally {
    loading.value = false;
  }
}

/**
 * handleCleanSelected 清理选中的任务执行日志。
 *
 * 与「清空日志」（全表）互为补充；若整页都被清掉，回退一页再刷新，避免停在空页上。
 */
async function handleCleanSelected() {
  const ids = selectedIds.value.join(",");
  if (!ids) return;
  try {
    await ElMessageBox.confirm(
      `确认清理选中的 ${selectedIds.value.length} 条任务执行日志吗？删除后不可恢复。`,
      "清理日志",
      { type: "warning", confirmButtonText: "清理", cancelButtonText: "取消" }
    );
  } catch {
    return; // 用户取消
  }
  const result = await MonitorAPI.cleanJobLogsByIds(ids);
  ElMessage.success(`已清理 ${result.removed} 条日志`);
  clearSelection();
  if (pageNum.value > 1 && result.removed >= list.value.length) {
    pageNum.value -= 1;
  }
  await fetchData();
}

async function handleClean() {
  try {
    await ElMessageBox.confirm("确定清空所有任务执行日志吗？", "提示", { type: "warning" });
    await MonitorAPI.cleanJobLogs();
    ElMessage.success("清空成功");
    clearSelection();
    fetchData();
  } catch {
    // 取消或失败
  }
}

onMounted(fetchData);
</script>

<style scoped>
.monitor-page {
  padding: 20px;
}
.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.card-header__actions {
  display: flex;
  gap: 8px;
}
.search-form {
  margin-bottom: 16px;
}
.pagination {
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
