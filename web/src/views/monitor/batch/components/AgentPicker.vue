<template>
  <div class="agent-picker">
    <div class="picker-toolbar">
      <el-input
        v-model="keyword"
        placeholder="按主机名 / ID / IP 过滤"
        clearable
        size="small"
        class="picker-search"
      />
      <el-button size="small" :disabled="filteredAgents.length === 0" @click="selectAll">
        全选当前（{{ filteredAgents.length }}）
      </el-button>
      <el-button size="small" :disabled="selected.length === 0" @click="clearAll">清空</el-button>
      <span class="picker-count">已选 <b>{{ selected.length }}</b> / 共 {{ agents.length }} 台</span>
      <el-button size="small" text :loading="loading" @click="load">刷新列表</el-button>
    </div>
    <div v-loading="loading" class="picker-body">
      <el-empty
        v-if="!loading && agents.length === 0"
        :description="`暂无 ${osLabel(os)} 服务器`"
        :image-size="56"
      />
      <el-checkbox-group v-else v-model="selected" class="picker-grid">
        <el-checkbox
          v-for="agent in filteredAgents"
          :key="agent.id"
          :value="agent.id"
          class="picker-item"
          border
        >
          <div class="agent-line">
            <span class="agent-name">{{ agent.hostname || agent.id }}</span>
            <el-tag
              size="small"
              :type="agent.onlineState === 'online' ? 'success' : 'info'"
              effect="plain"
            >
              {{ agent.onlineState === "online" ? "在线" : agent.onlineState || "未知" }}
            </el-tag>
          </div>
          <div class="agent-meta">
            <span>{{ agent.id }}</span>
            <span v-if="agent.currentIp"> · {{ agent.currentIp }}</span>
          </div>
        </el-checkbox>
      </el-checkbox-group>
      <div v-if="!loading && agents.length > 0 && filteredAgents.length === 0" class="picker-empty">
        没有匹配「{{ keyword }}」的服务器
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";

import BatchAPI, { type BatchAgent, type BatchOS } from "@/api/batch";
import { osLabel } from "../utils";

const props = defineProps<{
  os: BatchOS;
  modelValue: string[];
}>();

const emit = defineEmits<{
  (e: "update:modelValue", value: string[]): void;
}>();

const loading = ref(false);
const keyword = ref("");
const agents = ref<BatchAgent[]>([]);

const selected = computed({
  get: () => props.modelValue,
  set: (value: string[]) => emit("update:modelValue", value),
});

const filteredAgents = computed(() => {
  const kw = keyword.value.trim().toLowerCase();
  if (!kw) return agents.value;
  return agents.value.filter((agent) =>
    [agent.hostname, agent.id, agent.currentIp].some((field) => (field || "").toLowerCase().includes(kw))
  );
});

async function load() {
  loading.value = true;
  try {
    const result = await BatchAPI.listAgents(props.os);
    agents.value = result.list ?? [];
    // 只保留仍然存在的机器，避免系统切换或机器下线后残留无效 ID。
    const valid = new Set(agents.value.map((agent) => agent.id));
    const kept = props.modelValue.filter((id) => valid.has(id));
    if (kept.length !== props.modelValue.length) {
      emit("update:modelValue", kept);
    }
  } catch {
    agents.value = [];
  } finally {
    loading.value = false;
  }
}

function selectAll() {
  const merged = new Set(props.modelValue);
  filteredAgents.value.forEach((agent) => merged.add(agent.id));
  emit("update:modelValue", Array.from(merged));
}

function clearAll() {
  emit("update:modelValue", []);
}

watch(
  () => props.os,
  () => {
    keyword.value = "";
    emit("update:modelValue", []);
    void load();
  },
  { immediate: true }
);

defineExpose({ reload: load });
</script>

<style scoped>
.agent-picker {
  width: 100%;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  background: var(--el-fill-color-blank);
}
.picker-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 8px 10px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.picker-search {
  width: 220px;
}
.picker-count {
  margin-left: auto;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.picker-count b {
  color: var(--el-color-primary);
}
.picker-body {
  max-height: 220px;
  min-height: 72px;
  overflow-y: auto;
  padding: 8px 10px;
}
.picker-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  gap: 8px;
  width: 100%;
}
.picker-item {
  height: auto;
  margin-right: 0;
  padding: 8px 10px;
  align-items: flex-start;
}
.picker-item :deep(.el-checkbox__label) {
  flex: 1;
  min-width: 0;
  line-height: 1.4;
  white-space: normal;
}
.agent-line {
  display: flex;
  align-items: center;
  gap: 6px;
}
.agent-name {
  font-weight: 600;
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.agent-meta {
  margin-top: 2px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  word-break: break-all;
}
.picker-empty {
  padding: 12px 0;
  text-align: center;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
</style>
