<template>
  <div class="monitor-page">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <div class="header-title">
            <span>事件中心</span>
            <span class="header-desc">
              采集器在这里汇总主机信号，按策略决定是否处置；每次处置都可审计、可回滚。
            </span>
          </div>
          <div class="header-actions">
            <el-select
              v-model="agentId"
              placeholder="全部主机"
              clearable
              filterable
              style="width: 220px"
              @change="onAgentChange"
            >
              <el-option
                v-for="a in agents"
                :key="a.id"
                :value="a.id"
                :label="`${a.hostname || a.id}（${a.currentIp || '-'}）`"
              />
            </el-select>
            <el-button size="small" @click="refreshPanel">刷新</el-button>
          </div>
        </div>
      </template>

      <EventCenterPanel ref="panelRef" :agent-id="agentId" :agent-names="agentNames" />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";

import EventCenterAPI from "@/api/eventcenter";
import type { EventAgentOption } from "@/api/eventcenter/types";
import EventCenterPanel from "./components/EventCenterPanel.vue";

defineOptions({ name: "MonitorEventCenter" });

const agentId = ref("");
const agents = ref<EventAgentOption[]>([]);
const panelRef = ref<InstanceType<typeof EventCenterPanel>>();

/** agentNames 主机 id → 名称（动作审计等列表展示用）。 */
const agentNames = computed<Record<string, string>>(() => {
  const map: Record<string, string> = {};
  for (const a of agents.value) {
    map[a.id] = a.hostname || a.id;
  }
  return map;
});

function onAgentChange(): void {
  panelRef.value?.refresh();
}

function refreshPanel(): void {
  panelRef.value?.refresh();
}

onMounted(async () => {
  try {
    const res = await EventCenterAPI.getAgents();
    agents.value = res.list || [];
  } catch {
    agents.value = [];
  }
});
</script>

<style scoped>
.monitor-page {
  padding: 16px;
}
.card-header {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}
.header-title {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: baseline;
}
.header-title > span:first-child {
  font-size: 15px;
  font-weight: 600;
}
.header-desc {
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}
.header-actions {
  display: flex;
  gap: 8px;
  align-items: center;
}
</style>
