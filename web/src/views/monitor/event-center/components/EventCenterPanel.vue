<template>
  <div class="ec-panel">
    <!-- KPI + 运行状态 -->
    <div class="kpi-row">
      <div class="kpi-card kpi-info" @click="switchTab('incidents')">
        <div class="kpi-label">24h 信号</div>
        <div class="kpi-value">{{ stats?.signals24h ?? 0 }}</div>
      </div>
      <div class="kpi-card kpi-warning" @click="switchTab('incidents')">
        <div class="kpi-label">待处置</div>
        <div class="kpi-value">
          {{ stats?.incidentsUnresolved ?? 0 }}
          <span v-if="(stats?.incidentsUnresolved ?? 0) > 0" class="live-dot" />
        </div>
      </div>
      <div class="kpi-card kpi-primary" @click="switchTab('incidents')">
        <div class="kpi-label">24h 事件</div>
        <div class="kpi-value">{{ stats?.incidents24h ?? 0 }}</div>
      </div>
      <div class="kpi-card kpi-success" @click="switchTab('actions')">
        <div class="kpi-label">24h 动作</div>
        <div class="kpi-value">{{ stats?.actions24h ?? 0 }}</div>
      </div>

      <div class="kpi-side">
        <el-tag v-if="stats?.paused" type="danger" effect="dark" size="small">
          已急停（只读）
        </el-tag>
        <el-tag v-else type="success" size="small">
          <span class="ok-dot" />
          自主运行中
        </el-tag>
        <el-tag v-if="stats?.learning" type="warning" size="small" class="ml4">学习期</el-tag>
        <el-button
          v-if="!readonly"
          v-hasPerm="'monitor:eventcenter:config'"
          size="small"
          :type="stats?.paused ? 'primary' : 'danger'"
          plain
          @click="togglePause"
        >
          {{ stats?.paused ? "恢复自主" : "急停" }}
        </el-button>
      </div>
    </div>

    <!-- 页签 -->
    <el-tabs v-model="tab" class="ec-tabs">
      <el-tab-pane label="事件" name="incidents">
        <IncidentsTab
          ref="incidentsRef"
          :fixed-agent-id="fixedAgentId"
          :agent-id="agentId"
          @changed="loadStats"
        />
      </el-tab-pane>
      <el-tab-pane label="攻击链" name="campaigns" lazy>
        <CampaignsTab
          ref="campaignsRef"
          :fixed-agent-id="fixedAgentId"
          :agent-id="agentId"
          :highlight-id="campaignHighlight"
          @changed="loadStats"
        />
      </el-tab-pane>
      <el-tab-pane label="策略" name="policies" :lazy="!readonly">
        <PoliciesTab ref="policiesRef" :readonly="readonly" />
      </el-tab-pane>
      <el-tab-pane label="动作审计" name="actions" lazy>
        <ActionsTab
          ref="actionsRef"
          :fixed-agent-id="fixedAgentId"
          :agent-id="agentId"
          :agent-names="agentNames"
          @changed="loadStats"
        />
      </el-tab-pane>
      <el-tab-pane label="隔离与封禁" name="safety" lazy>
        <SafetyTab
          ref="safetyRef"
          :fixed-agent-id="fixedAgentId"
          :agent-id="agentId"
          :readonly="readonly"
          :agent-names="agentNames"
          @changed="loadStats"
        />
      </el-tab-pane>
      <el-tab-pane label="信号流" name="signals" lazy>
        <SignalsTab
          ref="signalsRef"
          :fixed-agent-id="fixedAgentId"
          :agent-id="agentId"
          @changed="loadStats"
        />
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from "vue";
import { useRoute } from "vue-router";
import { ElMessage, ElMessageBox } from "element-plus";

import EventCenterAPI from "@/api/eventcenter";
import type { EventCenterStats } from "@/api/eventcenter/types";
import IncidentsTab from "./IncidentsTab.vue";
import CampaignsTab from "./CampaignsTab.vue";
import PoliciesTab from "./PoliciesTab.vue";
import ActionsTab from "./ActionsTab.vue";
import SafetyTab from "./SafetyTab.vue";
import SignalsTab from "./SignalsTab.vue";

const props = defineProps<{
  /** 固定主机过滤（服务器详情页入口）：隐藏主机选择，仅看该机事件。 */
  fixedAgentId?: string;
  /** 由外层主机选择器传入的过滤（事件中心页使用）。 */
  agentId?: string;
  /** 抽屉/只读场景：隐藏急停与配置写操作入口。 */
  readonly?: boolean;
  /** 主机 id → 名称映射（动作审计/隔离封禁列表展示主机名）。 */
  agentNames?: Record<string, string>;
}>();

const route = useRoute();
const tab = ref("incidents");
const campaignHighlight = ref("");
const stats = ref<EventCenterStats | null>(null);

const incidentsRef = ref<InstanceType<typeof IncidentsTab>>();
const campaignsRef = ref<InstanceType<typeof CampaignsTab>>();
const policiesRef = ref<InstanceType<typeof PoliciesTab>>();
const actionsRef = ref<InstanceType<typeof ActionsTab>>();
const safetyRef = ref<InstanceType<typeof SafetyTab>>();
const signalsRef = ref<InstanceType<typeof SignalsTab>>();

async function loadStats(): Promise<void> {
  try {
    stats.value = await EventCenterAPI.getStats(props.fixedAgentId || props.agentId || undefined);
  } catch {
    stats.value = null;
  }
}

function switchTab(name: string): void {
  tab.value = name;
}

async function togglePause(): Promise<void> {
  const next = !(stats.value?.paused ?? false);
  try {
    await ElMessageBox.confirm(
      next ? "急停后所有处置动作（含人工执行）一律拒绝，只保留记录。确认急停？" : "恢复自主处置？",
      next ? "全局急停" : "恢复自主",
      { confirmButtonText: next ? "急停" : "恢复", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    await EventCenterAPI.pause(next);
    ElMessage.success(next ? "已急停（只读）" : "已恢复自主");
    void loadStats();
  } catch {
    // 拦截器已提示
  }
}

/** refresh 刷新当前页签与 KPI。 */
function refresh(): void {
  void loadStats();
  const map: Record<string, { refresh?: () => void } | undefined> = {
    incidents: incidentsRef.value,
    campaigns: campaignsRef.value,
    policies: policiesRef.value,
    actions: actionsRef.value,
    safety: safetyRef.value,
    signals: signalsRef.value,
  };
  map[tab.value]?.refresh?.();
}

defineExpose({ refresh });

onMounted(() => {
  // 从变更页「查看攻击链」跳转：切到攻击链页签并打开指定攻击链。
  if (typeof route.query.tab === "string" && route.query.tab) {
    tab.value = route.query.tab;
  }
  if (typeof route.query.campaignId === "string" && route.query.campaignId) {
    campaignHighlight.value = route.query.campaignId;
    tab.value = "campaigns";
  }
  void loadStats();
});
</script>

<style scoped>
.ec-panel {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.kpi-row {
  display: grid;
  grid-template-columns: repeat(4, 1fr) auto;
  gap: 10px;
  align-items: stretch;
  margin-bottom: 6px;
}
.kpi-card {
  padding: 10px 14px;
  cursor: pointer;
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color-light);
  border-left: 3px solid var(--el-border-color);
  border-radius: 6px;
}
.kpi-card:hover {
  border-color: var(--el-color-primary-light-5);
}
.kpi-info {
  border-left-color: var(--el-color-info);
}
.kpi-warning {
  border-left-color: var(--el-color-warning);
}
.kpi-primary {
  border-left-color: var(--el-color-primary);
}
.kpi-success {
  border-left-color: var(--el-color-success);
}
.kpi-label {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.kpi-value {
  display: flex;
  gap: 6px;
  align-items: center;
  margin-top: 2px;
  font-size: 22px;
  font-weight: 700;
}
.kpi-side {
  display: flex;
  flex-direction: column;
  gap: 6px;
  align-items: flex-end;
  justify-content: center;
}
.ok-dot {
  display: inline-block;
  width: 6px;
  height: 6px;
  margin-right: 4px;
  background: var(--el-color-success);
  border-radius: 50%;
  animation: pulse 2s infinite;
}
.live-dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  background: var(--el-color-warning);
  border-radius: 50%;
  animation: pulse 1.5s infinite;
}
.ml4 {
  margin-left: 4px;
}
@keyframes pulse {
  0% {
    opacity: 1;
  }
  50% {
    opacity: 0.35;
  }
  100% {
    opacity: 1;
  }
}
.ec-tabs :deep(.el-tabs__content) {
  overflow: visible;
}
</style>
