<template>
  <div class="upload-panel">
    <el-alert
      v-if="!canUpload"
      type="warning"
      :closable="false"
      show-icon
      title="当前账号没有「批量上传」权限（monitor:batch:upload），仅可查看页面。"
      class="perm-alert"
    />

    <el-form label-width="96px" class="panel-form">
      <el-form-item label="目标系统">
        <el-radio-group v-model="os">
          <el-radio-button value="linux">Linux</el-radio-button>
          <el-radio-button value="windows">Windows</el-radio-button>
        </el-radio-group>
        <span class="form-hint">{{ osHint }}</span>
      </el-form-item>

      <el-form-item label="目标机器" required>
        <AgentPicker ref="pickerRef" v-model="selectedAgents" :os="os" />
      </el-form-item>

      <el-form-item label="目标目录" required>
        <el-input
          v-model="targetDir"
          :placeholder="`例如：${defaultTargetDir(os)}`"
          clearable
          maxlength="512"
          class="dir-input"
        />
        <el-button text size="small" class="dir-reset" @click="targetDir = defaultTargetDir(os)">
          恢复默认
        </el-button>
        <div class="form-hint block">
          {{
            os === "windows"
              ? "必须是绝对路径（如 C:\\meerkat\\upload 或 \\\\server\\share\\dir），目录不存在时自动创建。"
              : "必须是绝对路径（以 / 开头），目录不存在时通过 mkdir -p 自动创建。"
          }}
        </div>
      </el-form-item>

      <el-form-item label="上传文件" required>
        <el-upload
          v-model:file-list="fileList"
          class="upload-box"
          drag
          multiple
          :auto-upload="false"
          action="#"
        >
          <el-icon class="el-icon--upload"><UploadFilled /></el-icon>
          <div class="el-upload__text">
            将文件拖到此处，或
            <em>点击选择文件</em>
          </div>
          <template #tip>
            <div class="el-upload__tip">
              支持一次选择多个文件；单文件上限 64MB，单次总大小上限
              256MB；同名文件会覆盖目标机已有文件。
            </div>
          </template>
        </el-upload>
      </el-form-item>

      <el-form-item label="并发机器数">
        <el-input-number
          v-model="concurrency"
          :min="1"
          :max="16"
          :step="1"
          controls-position="right"
        />
        <span class="form-hint">同时处理的目标机器数量（1~16），单机内文件按顺序上传。</span>
      </el-form-item>

      <el-form-item>
        <el-button
          v-hasPerm="'monitor:batch:upload'"
          type="primary"
          :loading="submitting"
          :disabled="!canSubmit"
          @click="handleSubmit"
        >
          {{
            submitting
              ? "正在上传..."
              : `开始上传（${selectedAgents.length} 台 · ${files.length} 个文件）`
          }}
        </el-button>
        <span v-if="totalSize > 0" class="form-hint">
          待上传总大小：{{ formatBytes(totalSize) }}
        </span>
      </el-form-item>
    </el-form>

    <!-- 本次执行结果 -->
    <div v-if="result" class="result-block">
      <el-alert
        :type="result.failedCount === 0 ? 'success' : result.successCount > 0 ? 'warning' : 'error'"
        :closable="false"
        show-icon
        :title="`任务 #${result.id} 完成：${result.total} 台机器，成功 ${result.successCount} 台，失败 ${result.failedCount} 台，耗时 ${formatDuration(result.durationMs)}`"
      />
      <el-table :data="result.items ?? []" size="small" stripe class="result-table">
        <el-table-column label="主机" min-width="160" show-overflow-tooltip>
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
        <el-table-column prop="fileName" label="文件" min-width="140" show-overflow-tooltip />
        <el-table-column prop="remotePath" label="远端路径" min-width="220" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="mono">{{ row.remotePath }}</span>
          </template>
        </el-table-column>
        <el-table-column label="大小" width="90">
          <template #default="{ row }">{{ formatBytes(row.size) }}</template>
        </el-table-column>
        <el-table-column label="结果" width="80">
          <template #default="{ row }">
            <el-tag size="small" :type="itemStatusTagType(row.status)">
              {{ itemStatusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="error" label="失败原因" min-width="200" show-overflow-tooltip>
          <template #default="{ row }">{{ row.error || "-" }}</template>
        </el-table-column>
        <el-table-column label="耗时" width="84">
          <template #default="{ row }">{{ formatDuration(row.durationMs) }}</template>
        </el-table-column>
      </el-table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { ElMessage } from "element-plus";
import type { UploadUserFile } from "element-plus";
import { UploadFilled } from "@element-plus/icons-vue";

import BatchAPI, { type BatchOS, type BatchUploadTask } from "@/api/batch";
import { hasPerm } from "@/utils/auth";
import AgentPicker from "./AgentPicker.vue";
import {
  channelLabel,
  channelTagType,
  defaultTargetDir,
  formatBytes,
  formatDuration,
  itemStatusLabel,
  itemStatusTagType,
} from "../utils";

const emit = defineEmits<{
  (e: "completed"): void;
}>();

const os = ref<BatchOS>("linux");
const selectedAgents = ref<string[]>([]);
const targetDir = ref(defaultTargetDir("linux"));
const concurrency = ref(4);
const fileList = ref<UploadUserFile[]>([]);
const submitting = ref(false);
const result = ref<BatchUploadTask | null>(null);
const pickerRef = ref<InstanceType<typeof AgentPicker> | null>(null);

const canUpload = computed(() => hasPerm("monitor:batch:upload"));
const files = computed(() => fileList.value.map((item) => item.raw).filter(Boolean) as File[]);
const totalSize = computed(() => files.value.reduce((sum, file) => sum + file.size, 0));
const canSubmit = computed(
  () =>
    canUpload.value &&
    selectedAgents.value.length > 0 &&
    files.value.length > 0 &&
    targetDir.value.trim().length > 0 &&
    !submitting.value
);

const osHint = computed(() =>
  os.value === "windows"
    ? "Windows：PowerShell 创建目录，文件经 SFTP（/C:/...）或 Agent 文件通道写入。"
    : "Linux：mkdir -p 创建目录，文件经 SFTP 或 Agent 文件通道写入。"
);

watch(os, (value) => {
  const other = value === "linux" ? "windows" : "linux";
  const current = targetDir.value.trim();
  if (!current || current === defaultTargetDir(other)) {
    targetDir.value = defaultTargetDir(value);
  }
});

async function handleSubmit() {
  if (!canSubmit.value) return;
  if (!targetDir.value.trim()) {
    ElMessage.warning("请输入目标目录");
    return;
  }
  const formData = new FormData();
  selectedAgents.value.forEach((id) => formData.append("agentIds", id));
  formData.append("targetDir", targetDir.value.trim());
  formData.append("concurrency", String(concurrency.value));
  files.value.forEach((file) => formData.append("files", file, file.name));

  submitting.value = true;
  try {
    const task = await BatchAPI.upload(os.value, formData);
    result.value = task;
    if (task.failedCount === 0) {
      ElMessage.success(`批量上传完成：${task.successCount}/${task.total} 台机器全部成功`);
    } else {
      ElMessage.warning(`批量上传完成：成功 ${task.successCount} 台，失败 ${task.failedCount} 台`);
    }
    fileList.value = [];
    emit("completed");
  } finally {
    submitting.value = false;
  }
}

defineExpose({ pickerRef });
</script>

<style scoped>
.perm-alert {
  margin-bottom: 12px;
}
.panel-form {
  max-width: 980px;
}
.form-hint {
  margin-left: 10px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}
.form-hint.block {
  display: block;
  width: 100%;
  margin-top: 4px;
  margin-left: 0;
}
.dir-input {
  width: 420px;
}
.dir-reset {
  margin-left: 4px;
}
.upload-box {
  width: 100%;
}
.upload-box :deep(.el-upload-dragger) {
  padding: 20px 10px;
}
.upload-box :deep(.el-icon--upload) {
  margin-bottom: 6px;
  font-size: 40px;
}
.result-block {
  padding-top: 12px;
  margin-top: 16px;
  border-top: 1px dashed var(--el-border-color-lighter);
}
.result-table {
  margin-top: 10px;
}
.mono {
  font-family: var(--el-font-family-mono, Consolas, Monaco, monospace);
  font-size: 12px;
}
.dim {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
</style>
