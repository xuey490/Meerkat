<template>
  <el-dialog
    :model-value="modelValue"
    :title="title"
    width="760px"
    append-to-body
    destroy-on-close
    @update:model-value="(value: boolean) => emit('update:modelValue', value)"
  >
    <div v-if="subtitle" class="output-subtitle">{{ subtitle }}</div>
    <pre class="output-pre">{{ output || "（无输出）" }}</pre>
    <template #footer>
      <el-button :disabled="!output" @click="handleCopy">复制输出</el-button>
      <el-button type="primary" @click="emit('update:modelValue', false)">关闭</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ElMessage } from "element-plus";

const props = defineProps<{
  modelValue: boolean;
  title: string;
  subtitle?: string;
  output: string;
}>();

const emit = defineEmits<{
  (e: "update:modelValue", value: boolean): void;
}>();

async function handleCopy() {
  try {
    await navigator.clipboard.writeText(props.output || "");
    ElMessage.success("已复制到剪贴板");
  } catch {
    ElMessage.warning("复制失败，请手动选择文本复制");
  }
}
</script>

<style scoped>
.output-subtitle {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.output-pre {
  margin: 0;
  padding: 12px;
  max-height: 60vh;
  overflow: auto;
  border-radius: 6px;
  background: var(--el-fill-color-light);
  color: var(--el-text-color-primary);
  font-family: var(--el-font-family-mono, Consolas, Monaco, monospace);
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
