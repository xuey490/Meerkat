<template>
  <div class="exec-panel">
    <el-alert
      v-if="!canExec"
      type="warning"
      :closable="false"
      show-icon
      title="当前账号没有「批量执行」权限（monitor:batch:exec），仅可查看页面。"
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

      <el-form-item label="脚本类型">
        <el-radio-group v-model="scriptType">
          <el-radio-button value="shell">{{ shellLabel }}</el-radio-button>
          <el-radio-button value="python">Python</el-radio-button>
        </el-radio-group>
        <span class="form-hint">{{ scriptHint }}</span>
      </el-form-item>

      <el-form-item label="目标机器" required>
        <AgentPicker ref="pickerRef" v-model="selectedAgents" :os="os" />
      </el-form-item>

      <el-form-item label="脚本内容" required>
        <div class="script-wrap">
          <div class="script-toolbar">
            <el-button size="small" text type="primary" @click="fillSample">填入示例</el-button>
            <span class="dim">
              脚本会先写入目标机临时文件再执行，结束后自动删除；支持多行、中文与引号。
            </span>
          </div>
          <el-input
            v-model="script"
            type="textarea"
            :rows="10"
            resize="vertical"
            :placeholder="samplePlaceholder"
            class="script-input"
          />
        </div>
      </el-form-item>

      <el-form-item label="执行参数">
        <span class="param-label">单机超时</span>
        <el-input-number
          v-model="timeoutSeconds"
          :min="1"
          :max="600"
          :step="10"
          controls-position="right"
        />
        <span class="param-unit">秒</span>
        <span class="param-label">并发机器数</span>
        <el-input-number
          v-model="concurrency"
          :min="1"
          :max="16"
          :step="1"
          controls-position="right"
        />
        <span class="form-hint">同时执行的目标机器数量（1~16）。</span>
      </el-form-item>

      <el-form-item>
        <el-button
          v-hasPerm="'monitor:batch:exec'"
          type="danger"
          :loading="submitting"
          :disabled="!canSubmit"
          @click="handleSubmit"
        >
          {{ submitting ? "正在执行..." : `开始执行（${selectedAgents.length} 台）` }}
        </el-button>
        <span class="form-hint">执行会同时在所选机器上运行脚本，请确认命令安全后再提交。</span>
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
        <el-table-column label="结果" width="80">
          <template #default="{ row }">
            <el-tag size="small" :type="itemStatusTagType(row.status)">
              {{ itemStatusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="退出码" width="84">
          <template #default="{ row }">
            <span :class="row.exitCode === 0 ? 'exit-ok' : 'exit-bad'">{{ row.exitCode }}</span>
          </template>
        </el-table-column>
        <el-table-column label="耗时" width="90">
          <template #default="{ row }">{{ formatDuration(row.durationMs) }}</template>
        </el-table-column>
        <el-table-column prop="error" label="失败原因" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">{{ row.error || "-" }}</template>
        </el-table-column>
        <el-table-column label="输出" min-width="240" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="output-preview">{{ firstLine(row.output) || "-" }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="96" fixed="right">
          <template #default="{ row }">
            <el-button type="primary" size="small" link @click="openOutput(row as BatchExecItem)">
              查看输出
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <OutputDialog
      v-model="outputDialog.visible"
      :title="outputDialog.title"
      :subtitle="outputDialog.subtitle"
      :output="outputDialog.output"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { ElMessage } from "element-plus";

import BatchAPI, {
  type BatchExecItem,
  type BatchExecTask,
  type BatchOS,
  type BatchScriptType,
} from "@/api/batch";
import { hasPerm } from "@/utils/auth";
import AgentPicker from "./AgentPicker.vue";
import OutputDialog from "./OutputDialog.vue";
import {
  channelLabel,
  channelTagType,
  formatDuration,
  itemStatusLabel,
  itemStatusTagType,
  scriptSample,
} from "../utils";

const emit = defineEmits<{
  (e: "completed"): void;
}>();

const os = ref<BatchOS>("linux");
const scriptType = ref<BatchScriptType>("shell");
const selectedAgents = ref<string[]>([]);
const script = ref("");
const timeoutSeconds = ref(60);
const concurrency = ref(4);
const submitting = ref(false);
const result = ref<BatchExecTask | null>(null);
const pickerRef = ref<InstanceType<typeof AgentPicker> | null>(null);
const outputDialog = reactive({
  visible: false,
  title: "",
  subtitle: "",
  output: "",
});

const canExec = computed(() => hasPerm("monitor:batch:exec"));
const canSubmit = computed(
  () =>
    canExec.value &&
    selectedAgents.value.length > 0 &&
    script.value.trim().length > 0 &&
    !submitting.value
);

const shellLabel = computed(() => (os.value === "windows" ? "PowerShell" : "Shell"));
const osHint = computed(() =>
  os.value === "windows"
    ? "Windows：脚本写入 C:\\Users\\Public\\meerkat-batch 临时文件，执行后自动清理。"
    : "Linux：脚本写入 /tmp 临时文件，bash/sh 或 python3/python 执行，结束后自动删除。"
);
const scriptHint = computed(() => {
  if (scriptType.value === "python") {
    return os.value === "windows"
      ? "Python：优先 python，缺失时回退 py，退出码透传。"
      : "Python：优先 python3，缺失时回退 python，退出码透传。";
  }
  return os.value === "windows"
    ? "PowerShell：脚本以 UTF-8 BOM 保存，ErrorActionPreference=Stop，输出 UTF-8。"
    : "Shell：优先 bash，缺失时回退 sh，退出码透传。";
});
const samplePlaceholder = computed(() => scriptSample(os.value, scriptType.value));

function fillSample() {
  script.value = scriptSample(os.value, scriptType.value);
}

function firstLine(text: string): string {
  if (!text) return "";
  const line = text.split(/\r?\n/).find((item) => item.trim().length > 0);
  return (line || "").trim().slice(0, 160);
}

function openOutput(item: BatchExecItem) {
  outputDialog.title = `执行输出 · ${item.hostname || item.agentId}`;
  outputDialog.subtitle = `通道：${channelLabel(item.channel)} · 状态：${itemStatusLabel(item.status)} · 退出码：${item.exitCode} · 耗时：${formatDuration(item.durationMs)}${item.error ? ` · 错误：${item.error}` : ""}`;
  outputDialog.output = item.output || "";
  outputDialog.visible = true;
}

async function handleSubmit() {
  if (!canSubmit.value) return;
  submitting.value = true;
  try {
    const task = await BatchAPI.exec(os.value, {
      agentIds: selectedAgents.value,
      scriptType: scriptType.value,
      script: script.value,
      timeoutSeconds: timeoutSeconds.value,
      concurrency: concurrency.value,
    });
    result.value = task;
    if (task.failedCount === 0) {
      ElMessage.success(`批量执行完成：${task.successCount}/${task.total} 台机器全部成功`);
    } else {
      ElMessage.warning(`批量执行完成：成功 ${task.successCount} 台，失败 ${task.failedCount} 台`);
    }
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
  max-width: 1080px;
}
.form-hint {
  margin-left: 10px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}
.script-wrap {
  width: 100%;
}
.script-toolbar {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 4px;
}
.dim {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.script-input :deep(textarea) {
  font-family: var(--el-font-family-mono, Consolas, Monaco, monospace);
  font-size: 12px;
  line-height: 1.6;
}
.param-label {
  margin-right: 6px;
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.param-label:not(:first-child) {
  margin-left: 16px;
}
.param-unit {
  margin-left: 6px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.result-block {
  padding-top: 12px;
  margin-top: 16px;
  border-top: 1px dashed var(--el-border-color-lighter);
}
.result-table {
  margin-top: 10px;
}
.exit-ok {
  font-weight: 600;
  color: var(--el-color-success);
}
.exit-bad {
  font-weight: 600;
  color: var(--el-color-danger);
}
.output-preview {
  font-family: var(--el-font-family-mono, Consolas, Monaco, monospace);
  font-size: 12px;
}
</style>
