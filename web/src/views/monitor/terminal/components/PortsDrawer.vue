<template>
  <el-drawer
    :model-value="visible"
    :title="`系统端口 - ${agentLabel || agentId}`"
    size="860px"
    @update:model-value="(value: boolean) => emit('update:visible', value)"
    @open="load"
  >
    <div class="ports-toolbar">
      <el-input
        v-model="keyword"
        size="small"
        placeholder="搜索端口或进程..."
        clearable
        class="filter-input"
      />
      <el-button size="small" :icon="Refresh" :loading="loading" @click="load">刷新</el-button>
    </div>

    <div v-if="errorText" class="ports-error">{{ errorText }}</div>

    <el-table v-loading="loading" :data="filtered" height="calc(100vh - 210px)" size="small" stripe>
      <el-table-column prop="protocol" label="协议" width="90" sortable />
      <el-table-column
        prop="local"
        label="本地地址"
        min-width="200"
        sortable
        show-overflow-tooltip
      />
      <el-table-column prop="process" label="进程" min-width="240" sortable show-overflow-tooltip>
        <template #default="{ row }">{{ row.process || "-" }}</template>
      </el-table-column>
    </el-table>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { Refresh } from "@element-plus/icons-vue";

import MonitorAPI, { type MonitorListeningPort } from "@/api/monitor";

defineOptions({ name: "MonitorPortsDrawer" });

const props = defineProps<{
  /** visible 抽屉显隐。 */
  visible: boolean;
  /** agentId 主机标识。 */
  agentId: string;
  /** agentLabel 展示用的主机名（为空时退回 agentId）。 */
  agentLabel?: string;
}>();

const emit = defineEmits<{
  "update:visible": [value: boolean];
}>();

const loading = ref(false);
const keyword = ref("");
const ports = ref<MonitorListeningPort[]>([]);
/** errorText 查询失败的原因，直接展示在抽屉里。 */
const errorText = ref("");

/** filtered 按关键字过滤：端口地址与进程名都能搜。 */
const filtered = computed(() => {
  const text = keyword.value.trim().toLowerCase();
  if (!text) return ports.value;
  return ports.value.filter((item) =>
    [item.local, item.process, item.protocol].some((field) =>
      (field || "").toLowerCase().includes(text)
    )
  );
});

/**
 * load 拉取监听端口列表。
 *
 * 不做轮询：后端每次查询都会新建 SSH 连接，按需刷新更合适（与进程抽屉同一取舍）。
 * 失败时不额外弹提示——请求拦截器已经弹过，这里只把原因留在抽屉里，便于看清
 * 「该主机不支持」这类需要读完整句子的情况。
 */
async function load(): Promise<void> {
  if (!props.agentId) return;
  loading.value = true;
  errorText.value = "";
  try {
    ports.value = await MonitorAPI.getAgentPorts(props.agentId);
  } catch (error) {
    ports.value = [];
    errorText.value = error instanceof Error ? error.message : "获取端口列表失败";
  } finally {
    loading.value = false;
  }
}
</script>

<style scoped>
.ports-toolbar {
  display: flex;
  gap: 8px;
  margin-bottom: 10px;
}
.filter-input {
  flex: 1;
}
.ports-error {
  padding: 8px 10px;
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--el-color-danger);
  background: var(--el-color-danger-light-9);
  border-radius: 4px;
}
</style>
