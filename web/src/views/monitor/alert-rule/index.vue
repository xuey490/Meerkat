<template>
  <div class="monitor-page">
    <el-card v-loading="loading" shadow="never">
      <template #header>
        <div class="card-header">
          <span>告警规则</span>
          <span class="header-hint">
            生效优先级：单机覆盖 &gt; 角色规则 &gt; 全局默认。单机覆盖在「服务器列表 → 更多 →
            告警设置」里配置。
          </span>
        </div>
      </template>

      <el-tabs v-model="activeTab" @tab-change="handleTabChange">
        <el-tab-pane label="全局默认" name="global">
          <AlertRuleEditor v-if="metrics.length > 0" v-model="globalDraft" :metrics="metrics" />
          <div class="actions">
            <el-button type="primary" :loading="submitting" @click="saveGlobal">
              保存全局规则
            </el-button>
          </div>
        </el-tab-pane>

        <el-tab-pane label="按角色" name="role">
          <div class="role-bar">
            <el-select
              v-model="roleTarget"
              placeholder="选择角色"
              class="role-select"
              @change="loadRoleRules"
            >
              <el-option v-for="item in roles" :key="item" :label="item" :value="item" />
            </el-select>
            <el-button :disabled="!roleTarget || submitting" @click="clearRole">
              清空该角色规则（回落全局）
            </el-button>
            <span class="header-hint">
              角色来自 Agent 上报的 role 标签（服务器列表的「角色」列）。
            </span>
          </div>
          <el-empty v-if="!roleTarget" description="请选择要配置的角色" />
          <template v-else>
            <AlertRuleEditor v-if="metrics.length > 0" v-model="roleDraft" :metrics="metrics" />
            <div class="actions">
              <el-button type="primary" :loading="submitting" @click="saveRole">
                保存角色规则
              </el-button>
            </div>
          </template>
        </el-tab-pane>
      </el-tabs>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from "vue";
import { ElMessage } from "element-plus";

import MonitorAPI, {
  type AlertMetricSpec,
  type AlertRule,
  type AlertRulePayload,
} from "@/api/monitor";
import AlertRuleEditor from "@/views/monitor/components/AlertRuleEditor.vue";

defineOptions({ name: "MonitorAlertRule" });

const loading = ref(false);
const submitting = ref(false);
const activeTab = ref("global");
const metrics = ref<AlertMetricSpec[]>([]);
const globalDraft = ref<AlertRulePayload[]>([]);
const roleDraft = ref<AlertRulePayload[]>([]);
const roleTarget = ref("");
const roles = ref<string[]>([]);

/** buildDraft 按指标顺序把规则列表整理成编辑态；缺失的指标用基线值兜底并标记为未启用。 */
function buildDraft(rules: AlertRule[], baseline: AlertRule[] = []): AlertRulePayload[] {
  return metrics.value.map((spec) => {
    const rule = rules.find((item) => item.metricKey === spec.key);
    const fallback = baseline.find((item) => item.metricKey === spec.key);
    const source = rule ?? fallback;
    // 兜底值取指标自身的 defaults：上下文切换速率、TCP 连接数的阈值是几万到几十万，
    // 用 85/95 兜底会让新建规则一保存就永久告警。
    const defaults = spec.defaults;
    return {
      metricKey: spec.key,
      warningThreshold: source?.warningThreshold ?? defaults.warning,
      criticalThreshold: source?.criticalThreshold ?? defaults.critical,
      forSeconds: source?.forSeconds ?? defaults.forSeconds,
      breachRatio: source?.breachRatio ?? defaults.breachRatio,
      remindIntervalSeconds: source?.remindIntervalSeconds ?? 1800,
      remindIntervalCriticalSeconds: source?.remindIntervalCriticalSeconds ?? 600,
      cooldownSeconds: source?.cooldownSeconds ?? 600,
      notifyWindowSeconds: source?.notifyWindowSeconds ?? 1800,
      operator: source?.operator ?? spec.operator,
      paramsJson: source?.paramsJson ?? "",
      // 角色层没有该指标的规则时，展示为「未覆盖」而不是「继承值也一并提交」。
      enabled: Boolean(rule?.enabled),
    };
  });
}

/** loadBase 加载指标口径、全局规则与可选角色列表。 */
async function loadBase(): Promise<void> {
  loading.value = true;
  try {
    const [specs, globalRules, agents] = await Promise.all([
      MonitorAPI.getAlertMetrics(),
      MonitorAPI.getAlertRules({ scope: "global" }),
      MonitorAPI.getAgents({ pageNum: 1, pageSize: 500 }),
    ]);
    metrics.value = specs;
    globalDraft.value = buildDraft(globalRules);
    roles.value = Array.from(
      new Set((agents.list ?? []).map((item) => item.role).filter((role) => role !== ""))
    ).sort();
  } finally {
    loading.value = false;
  }
}

/** loadRoleRules 加载所选角色的规则（以全局规则值作为展示基线）。 */
async function loadRoleRules(): Promise<void> {
  if (!roleTarget.value) return;
  loading.value = true;
  try {
    const [roleRules, globalRules] = await Promise.all([
      MonitorAPI.getAlertRules({ scope: "role", target: roleTarget.value }),
      MonitorAPI.getAlertRules({ scope: "global" }),
    ]);
    roleDraft.value = buildDraft(roleRules, globalRules);
  } finally {
    loading.value = false;
  }
}

/** handleTabChange 切到角色页时重置选择，避免看到上一个角色的残留数据。 */
function handleTabChange(name: string | number): void {
  if (name === "role") {
    roleTarget.value = "";
    roleDraft.value = [];
  }
}

/** saveGlobal 保存全局规则（只提交启用项）。 */
async function saveGlobal(): Promise<void> {
  await save("global", "", globalDraft.value);
  await loadBase();
}

/** saveRole 保存角色规则（只提交启用项）。 */
async function saveRole(): Promise<void> {
  if (!roleTarget.value) return;
  await save("role", roleTarget.value, roleDraft.value);
  await loadRoleRules();
}

/** clearRole 清空该角色的规则，回落到全局。 */
async function clearRole(): Promise<void> {
  if (!roleTarget.value) return;
  await save("role", roleTarget.value, []);
  await loadRoleRules();
}

/** save 调用后端覆盖式保存。 */
async function save(scope: string, target: string, draft: AlertRulePayload[]): Promise<void> {
  submitting.value = true;
  try {
    // 只提交启用的规则：未启用的视为「该层级不覆盖」，否则关闭态会把上级配置一并覆盖掉。
    const rules = draft.filter((rule) => rule.enabled);
    await MonitorAPI.saveAlertRules({ scope, target, rules });
    ElMessage.success(rules.length === 0 ? "已清空该层级规则，回落到上一级" : "规则已保存");
  } finally {
    submitting.value = false;
  }
}

onMounted(loadBase);
</script>

<style scoped>
.monitor-page {
  padding: 16px;
}
.card-header {
  display: flex;
  gap: 12px;
  align-items: baseline;
}
.header-hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.role-bar {
  display: flex;
  gap: 12px;
  align-items: center;
  margin-bottom: 12px;
}
.role-select {
  width: 220px;
}
.actions {
  margin-top: 16px;
}
</style>
