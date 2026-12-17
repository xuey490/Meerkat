<template>
  <el-dialog
    v-model="visible"
    :title="`编辑文件 - ${fileInfo?.name ?? ''}`"
    width="900px"
    :close-on-click-modal="false"
    destroy-on-close
    class="code-editor-dialog"
    @opened="onOpened"
  >
    <div class="editor-container">
      <CodeEditor v-model="content" :language="language" />
    </div>
    <template #footer>
      <div class="dialog-footer">
        <el-button size="small" @click="visible = false">取消</el-button>
        <el-button type="primary" size="small" :loading="saving" @click="handleSave">
          保存
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { ElMessage } from "element-plus";
import CodeEditor from "@/components/CodeEditor.vue";
import MonitorAPI from "@/api/monitor";
import type { SftpFileInfo } from "@/api/monitor";

const props = defineProps<{
  visible: boolean;
  agentId: string;
  fileInfo?: SftpFileInfo;
  content: string;
}>();

const emit = defineEmits<{
  (_e: "update:visible", _val: boolean): void;
  (_e: "update:content", _val: string): void;
  (_e: "saved"): void;
}>();

const visible = computed({
  get: () => props.visible,
  set: (val) => emit("update:visible", val),
});

const content = computed({
  get: () => props.content,
  set: (val) => emit("update:content", val),
});

const saving = ref(false);

const language = computed(() => {
  if (!props.fileInfo) return undefined;
  const name = props.fileInfo.name.toLowerCase();
  const ext = name.split(".").pop() || "";
  if (["js", "jsx", "ts", "tsx", "vue"].includes(ext)) return "javascript";
  if (["json"].includes(ext)) return "json";
  if (["yaml", "yml"].includes(ext)) return "yaml";
  if (["py"].includes(ext)) return "python";
  if (["go"].includes(ext)) return "go";
  if (["sql"].includes(ext)) return "sql";
  if (["xml", "html", "htm"].includes(ext)) return "xml";
  return undefined;
});

function onOpened() {
  // Dialog 打开后编辑器需要刷新布局
}

async function handleSave() {
  if (!props.fileInfo) return;
  saving.value = true;
  try {
    await MonitorAPI.sftpWrite(props.agentId, props.fileInfo.path, content.value);
    ElMessage.success("保存成功");
    visible.value = false;
    emit("saved");
  } catch (err: any) {
    ElMessage.error(err?.message || "保存失败");
  } finally {
    saving.value = false;
  }
}
</script>

<style scoped>
.editor-container {
  height: 520px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
  overflow: hidden;
}
.dialog-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
