<template>
  <el-dialog
    :model-value="modelValue"
    :title="title"
    width="900px"
    top="6vh"
    :close-on-click-modal="false"
    @update:model-value="(value: boolean) => emit('update:modelValue', value)"
    @open="loadRules"
  >
    <div v-loading="loading" class="dialog-body">
      <el-descriptions :column="2" size="small" border class="meta">
        <el-descriptions-item label="主机">{{ agentId }}</el-descriptions-item>
        <el-descriptions-item label="角色">
          {{ role || "未设置（不参与角色级规则）" }}
        </el-descriptions-item>
      </el-descriptions>

      <el-alert v-if="!hasOverride" type="info" :closable="false" show-icon class="meta">
        <template #title>
          该主机当前全部继承上级配置（来源见每条规则右侧标签）。在此修改并保存后，会为该主机单独生效。
        </template>
      </el-alert>
      <el-alert v-else type="warning" :closable="false" show-icon class="meta">
        <template #title>
          该主机存在单机覆盖配置。点「恢复继承」可清空单机配置，回落到角色/全局规则。
        </template>
      </el-alert>

      <AlertRuleEditor
        v-if="metrics.length > 0"
        v-model="draft"
        :metrics="metrics"
        :sources="sources"
      />
    </div>

    <template #footer>
      <el-button :disabled="loading || submitting" @click="handleReset">
        恢复继承（清空单机配置）
      </el-button>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="submitting" :disabled="loading" @click="handleSubmit">
        保存
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";

import MonitorAPI, {
  type AgentAlertRules,
  type AlertMetricSpec,
  type AlertRule,
  type AlertRulePayload,
} from "@/api/monitor";
import AlertRuleEditor from "@/views/monitor/components/AlertRuleEditor.vue";

defineOptions({ name: "AgentAlertRuleDialog" });

const props = defineProps<{
  /** 弹窗显隐（v-model） */
  modelValue: boolean;
  /** 目标主机 */
  agentId: string;
  /** 主机展示名（标题用） */
  agentLabel?: string;
}>();

const emit = defineEmits<{
  (event: "update:modelValue", value: boolean): void;
  (event: "saved"): void;
}>();

const loading = ref(false);
const submitting = ref(false);
const role = ref("");
const metrics = ref<AlertMetricSpec[]>([]);
const draft = ref<AlertRulePayload[]>([]);
const sources = ref<Record<string, string>>({});
const hasOverride = ref(false);

const title = computed(() => `【${props.agentLabel || props.agentId}】告警设置`);

/** toPayload 把规则转换为可提交的载荷（缺失字段用默认值兜底）。 */
function toPayload(metricKey: string, rule?: Partial<AlertRule>): AlertRulePayload {
  // 兜底值取指标自身的 defaults（而不是写死 85/95）：上下文切换速率、TCP 连接数
  // 这类指标的阈值是几万到几十万，用 85/95 兜底会让新建规则一保存就永久告警。
  const defaults = metrics.value.find((item) => item.key === metricKey)?.defaults;
  return {
    metricKey,
    warningThreshold: rule?.warningThreshold ?? defaults?.warning ?? 85,
    criticalThreshold: rule?.criticalThreshold ?? defaults?.critical ?? 95,
    forSeconds: rule?.forSeconds ?? defaults?.forSeconds ?? 300,
    breachRatio: rule?.breachRatio ?? defaults?.breachRatio ?? 0.9,
    remindIntervalSeconds: rule?.remindIntervalSeconds ?? 1800,
    remindIntervalCriticalSeconds: rule?.remindIntervalCriticalSeconds ?? 600,
    cooldownSeconds: rule?.cooldownSeconds ?? 600,
    notifyWindowSeconds: rule?.notifyWindowSeconds ?? 1800,
    operator: rule?.operator,
    paramsJson: rule?.paramsJson ?? "",
    enabled: rule?.enabled ?? false,
  };
}

/** loadRules 拉取该主机的规则视图（生效值 + 来源 + 覆盖值）。 */
async function loadRules(): Promise<void> {
  if (!props.agentId) return;
  loading.value = true;
  try {
    const view: AgentAlertRules = await MonitorAPI.getAgentAlertRules(props.agentId);
    role.value = view.role;
    metrics.value = view.items.map((item) => item.metric);
    draft.value = view.items.map((item) =>
      toPayload(item.metric.key, item.override ?? item.effective)
    );
    sources.value = Object.fromEntries(
      view.items.map((item) => [item.metric.key, item.override ? "agent" : item.source])
    );
    hasOverride.value = view.items.some((item) => Boolean(item.override));
  } finally {
    loading.value = false;
  }
}

/** handleSubmit 保存单机覆盖配置。 */
async function handleSubmit(): Promise<void> {
  submitting.value = true;
  try {
    // 只提交「启用」的规则；未启用的规则保留继承（避免用关闭态覆盖上级配置）。
    const payload = draft.value.filter((rule) => rule.enabled);
    if (payload.length === 0) {
      await MonitorAPI.saveAgentAlertRules(props.agentId, []);
      ElMessage.success("已清空单机配置，恢复继承角色/全局规则");
    } else {
      await MonitorAPI.saveAgentAlertRules(props.agentId, payload);
      ElMessage.success("告警设置已保存");
    }
    emit("update:modelValue", false);
    emit("saved");
  } finally {
    submitting.value = false;
  }
}

/** handleReset 清空单机覆盖，恢复继承。 */
async function handleReset(): Promise<void> {
  await ElMessageBox.confirm(
    "将清空该主机的单机告警配置，恢复继承角色与全局规则，是否继续？",
    "恢复继承",
    {
      type: "warning",
    }
  );
  submitting.value = true;
  try {
    await MonitorAPI.saveAgentAlertRules(props.agentId, []);
    ElMessage.success("已恢复继承");
    emit("update:modelValue", false);
    emit("saved");
  } finally {
    submitting.value = false;
  }
}
</script>

<style scoped>
.dialog-body {
  max-height: 68vh;
  padding-right: 4px;
  overflow-y: auto;
}
.meta {
  margin-bottom: 12px;
}
</style>
