<template>
  <div class="monitor-page batch-page">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>批量管理</span>
          <el-tag size="small" type="info">
            Linux / Windows 分系统处理 · SSH 或 Agent 本机通道
          </el-tag>
          <span class="header-tip">
            批量上传文件到指定目录、批量执行 Shell / Python 脚本，自动保留上传与执行记录。
          </span>
        </div>
      </template>

      <el-tabs v-model="activeTab" class="batch-tabs">
        <el-tab-pane label="文件上传" name="upload">
          <UploadPanel @completed="handleCompleted" />
        </el-tab-pane>
        <el-tab-pane label="命令执行" name="exec">
          <ExecPanel @completed="handleCompleted" />
        </el-tab-pane>
        <el-tab-pane label="上传记录" name="upload-records" lazy>
          <UploadRecords :active="activeTab === 'upload-records'" :version="version" />
        </el-tab-pane>
        <el-tab-pane label="执行记录" name="exec-records" lazy>
          <ExecRecords :active="activeTab === 'exec-records'" :version="version" />
        </el-tab-pane>
      </el-tabs>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref } from "vue";

import UploadPanel from "./components/UploadPanel.vue";
import ExecPanel from "./components/ExecPanel.vue";
import UploadRecords from "./components/UploadRecords.vue";
import ExecRecords from "./components/ExecRecords.vue";

defineOptions({ name: "MonitorBatch" });

const activeTab = ref("upload");
const version = ref(0);

function handleCompleted() {
  version.value += 1;
}
</script>

<style scoped>
.monitor-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
}
.card-header {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}
.header-tip {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.batch-tabs :deep(.el-tabs__header) {
  margin-bottom: 16px;
}
</style>
