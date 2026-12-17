<template>
  <div class="alert-rule-editor">
    <el-alert type="info" :closable="false" show-icon class="editor-hint">
      <template #title>
        判定采用「持续超标」口径：窗口内最后一个采样点超标，且超标点占比达到设定值才算触发，
        只超一两次的抖动不会告警；日志与告警只在状态变化（正常→警告、警告→严重、恢复）时产生，
        同级持续按重申间隔补简报。严重级可单独设更短的间隔，点「确认」后不再重复提醒。
      </template>
    </el-alert>

    <el-collapse v-model="expandedGroups" class="group-collapse">
      <el-collapse-item v-for="group in groups" :key="group.key" :name="group.key">
        <template #title>
          <span class="group-title">{{ group.label }}</span>
          <el-tag size="small" type="info" class="group-count">
            {{ group.items.filter((item) => ruleOf(item.key).enabled).length }}/{{
              group.items.length
            }}
            启用
          </el-tag>
          <span class="group-hint">{{ group.hint }}</span>
        </template>

        <div
          v-for="item in group.items"
          :key="item.key"
          class="rule-row"
          :class="{ disabled: !ruleOf(item.key).enabled }"
        >
          <div class="rule-head">
            <span class="rule-name">{{ item.name }}</span>
            <el-tag size="small" type="info">{{ item.unit }}</el-tag>
            <el-tag size="small" :type="sourceTagType(item.source)">
              {{ sourceText(item.source) }}
            </el-tag>
            <el-tag v-if="isPlatformLimited(item)" size="small" type="warning">
              {{ platformText(item) }}不可采集
            </el-tag>
            <span class="rule-explain">{{ item.explain }}</span>
            <el-tag
              v-if="sourceLabel(item.key)"
              size="small"
              :type="sourceTagTypeOfLayer(item.key)"
            >
              {{ sourceLabel(item.key) }}
            </el-tag>
            <el-switch
              class="rule-switch"
              :model-value="ruleOf(item.key).enabled"
              @update:model-value="(value) => patch(item.key, { enabled: Boolean(value) })"
            />
          </div>

          <el-form inline size="small" label-width="86px" class="rule-form">
            <el-form-item :label="operatorLabel(item)">
              <el-select
                :model-value="operatorOf(item)"
                :disabled="!ruleOf(item.key).enabled"
                class="operator-select"
                @update:model-value="
                  (value) => patch(item.key, { operator: value as AlertOperator })
                "
              >
                <el-option label="≥ 大于等于" value=">=" />
                <el-option label="> 大于" value=">" />
                <el-option label="≤ 小于等于" value="<=" />
                <el-option label="< 小于" value="<" />
              </el-select>
            </el-form-item>
            <el-form-item label="警告阈值">
              <el-input-number
                :model-value="ruleOf(item.key).warningThreshold"
                :step="stepOf(item)"
                :min="0"
                :max="maxOf(item)"
                :precision="precisionOf(item)"
                :disabled="!ruleOf(item.key).enabled"
                controls-position="right"
                @update:model-value="
                  (value) => patch(item.key, { warningThreshold: Number(value) })
                "
              />
            </el-form-item>
            <el-form-item label="严重阈值">
              <el-input-number
                :model-value="ruleOf(item.key).criticalThreshold"
                :step="stepOf(item)"
                :min="0"
                :max="maxOf(item)"
                :precision="precisionOf(item)"
                :disabled="!ruleOf(item.key).enabled"
                controls-position="right"
                @update:model-value="
                  (value) => patch(item.key, { criticalThreshold: Number(value) })
                "
              />
            </el-form-item>
            <el-form-item label="判定期">
              <el-input-number
                :model-value="minutesOf(ruleOf(item.key).forSeconds)"
                :step="1"
                :min="0"
                :max="1440"
                :disabled="!ruleOf(item.key).enabled"
                controls-position="right"
                @update:model-value="
                  (value) => patch(item.key, { forSeconds: Math.round(Number(value) * 60) })
                "
              />
              <span class="unit-hint">分钟</span>
            </el-form-item>
            <el-form-item label="超标占比">
              <el-input-number
                :model-value="percentOf(ruleOf(item.key).breachRatio)"
                :step="5"
                :min="50"
                :max="100"
                :disabled="!ruleOf(item.key).enabled"
                controls-position="right"
                @update:model-value="
                  (value) => patch(item.key, { breachRatio: Number(value) / 100 })
                "
              />
              <span class="unit-hint">%</span>
            </el-form-item>
            <el-form-item label="重申间隔">
              <el-input-number
                :model-value="minutesOf(ruleOf(item.key).remindIntervalSeconds)"
                :step="10"
                :min="0"
                :max="1440"
                :disabled="!ruleOf(item.key).enabled"
                controls-position="right"
                @update:model-value="
                  (value) =>
                    patch(item.key, { remindIntervalSeconds: Math.round(Number(value) * 60) })
                "
              />
              <span class="unit-hint">分钟（0 表示不重申）</span>
            </el-form-item>
            <el-form-item label="严重重申">
              <el-input-number
                :model-value="minutesOf(ruleOf(item.key).remindIntervalCriticalSeconds)"
                :step="5"
                :min="0"
                :max="1440"
                :disabled="!ruleOf(item.key).enabled"
                controls-position="right"
                @update:model-value="
                  (value) =>
                    patch(item.key, {
                      remindIntervalCriticalSeconds: Math.round(Number(value) * 60),
                    })
                "
              />
              <span class="unit-hint">分钟（严重级用，0 表示不重申）</span>
            </el-form-item>
            <el-form-item label="恢复冷却">
              <el-input-number
                :model-value="minutesOf(ruleOf(item.key).cooldownSeconds)"
                :step="5"
                :min="0"
                :max="1440"
                :disabled="!ruleOf(item.key).enabled"
                controls-position="right"
                @update:model-value="
                  (value) => patch(item.key, { cooldownSeconds: Math.round(Number(value) * 60) })
                "
              />
              <span class="unit-hint">分钟</span>
            </el-form-item>
            <el-form-item label="通知抑制">
              <el-input-number
                :model-value="minutesOf(ruleOf(item.key).notifyWindowSeconds ?? 0)"
                :step="10"
                :min="0"
                :max="1440"
                :disabled="!ruleOf(item.key).enabled"
                controls-position="right"
                @update:model-value="
                  (value) =>
                    patch(item.key, { notifyWindowSeconds: Math.round(Number(value) * 60) })
                "
              />
              <span class="unit-hint">分钟（窗口内同一告警只推送一次，0 表示每次都推）</span>
            </el-form-item>
            <el-form-item v-if="item.perMount" label="忽略文件系统" class="full-row">
              <el-input
                :model-value="ignoreFSTypesOf(item.key)"
                :disabled="!ruleOf(item.key).enabled"
                placeholder="tmpfs,devtmpfs,overlay,squashfs"
                @update:model-value="(value) => patchIgnoreFS(item.key, String(value))"
              />
            </el-form-item>
          </el-form>
        </div>
      </el-collapse-item>
    </el-collapse>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";

import type {
  AlertMetricCategory,
  AlertMetricSource,
  AlertMetricSpec,
  AlertOperator,
  AlertRulePayload,
} from "@/api/monitor";

defineOptions({ name: "AlertRuleEditor" });

const props = defineProps<{
  /** 指标口径定义（顺序即展示顺序） */
  metrics: AlertMetricSpec[];
  /** 编辑中的规则集（每个指标一条） */
  modelValue: AlertRulePayload[];
  /** 生效来源：metricKey → global / role / agent，用于展示继承关系 */
  sources?: Record<string, string>;
}>();

const emit = defineEmits<{ (event: "update:modelValue", value: AlertRulePayload[]): void }>();

/** 分类的中文名与说明：23 个指标平铺一屏无法定位，必须分组。 */
const categoryMeta: Record<AlertMetricCategory, { label: string; hint: string }> = {
  system: { label: "系统", hint: "CPU / 内存 / 负载 / 进程 / 上下文切换 / 温度 / 运行时长" },
  disk: { label: "磁盘", hint: "使用率 / inode / IO 利用率，按挂载点分别判定" },
  net: { label: "网络", hint: "网卡错误速率 / TCP 连接数" },
  container: { label: "容器", hint: "Docker 守护进程与容器异常退出（无 Docker 的主机自动跳过）" },
  event: { label: "事件", hint: "OOM / 文件系统错误 / 只读挂载 / 硬件错误 / 时间偏移 / 任务失败" },
};

const categoryOrder: AlertMetricCategory[] = ["system", "disk", "net", "container", "event"];

/** 默认展开全部分组：规则页的主要动作就是「看全量」，默认折叠会多一次点击。 */
const expandedGroups = ref<string[]>(categoryOrder);

/** groups 按分类把指标分组（保持后端定义的顺序）。 */
const groups = computed(() =>
  categoryOrder
    .map((key) => ({
      key,
      label: categoryMeta[key].label,
      hint: categoryMeta[key].hint,
      items: props.metrics.filter((item) => item.category === key),
    }))
    .filter((group) => group.items.length > 0)
);

/** ruleOf 返回某个指标的编辑态。 */
function ruleOf(metricKey: string): AlertRulePayload {
  return props.modelValue.find((rule) => rule.metricKey === metricKey) ?? fallbackRule(metricKey);
}

/** specOf 返回指标定义；缺失时给出最小可渲染的兜底。 */
function specOf(metricKey: string): AlertMetricSpec | undefined {
  return props.metrics.find((item) => item.key === metricKey);
}

/** fallbackRule 在规则缺失时用指标的默认值兜底，避免渲染报错。
 *
 * 兜底值取指标自身的 defaults，而不是全局写死的 85/95：
 * 上下文切换速率、TCP 连接数这类指标的阈值是几万到几十万，
 * 用 85/95 兜底会让新建规则一保存就永久告警。
 */
function fallbackRule(metricKey: string): AlertRulePayload {
  const spec = specOf(metricKey);
  const defaults = spec?.defaults;
  return {
    metricKey,
    warningThreshold: defaults?.warning ?? 85,
    criticalThreshold: defaults?.critical ?? 95,
    forSeconds: defaults?.forSeconds ?? 300,
    breachRatio: defaults?.breachRatio ?? 0.9,
    remindIntervalSeconds: 1800,
    remindIntervalCriticalSeconds: 600,
    cooldownSeconds: 600,
    notifyWindowSeconds: 1800,
    operator: spec?.operator,
    paramsJson: "",
    enabled: false,
  };
}

/** patch 局部更新某个指标的规则并回传。 */
function patch(metricKey: string, changes: Partial<AlertRulePayload>): void {
  const next = props.metrics.map((item) => ({
    ...ruleOf(item.key),
    ...(item.key === metricKey ? changes : {}),
  }));
  emit("update:modelValue", next);
}

/** stepOf 返回阈值步进：负载是「核数倍数」，温度与偏移需要小数。 */
function stepOf(item: AlertMetricSpec): number {
  if (item.unit === "倍" || item.unit === "°C" || item.unit === "秒") return 0.1;
  return 1;
}

/** precisionOf 返回小数位：只对需要小数的单位生效。 */
function precisionOf(item: AlertMetricSpec): number {
  return item.unit === "倍" || item.unit === "°C" || item.unit === "秒" ? 1 : 0;
}

/** maxOf 返回阈值上限。
 *
 * maxValue=0 表示「不限制」——上下文切换速率、TCP 连接数、运行时长都远超 100，
 * 统一封顶 100 会让这些规则根本无法保存。
 */
function maxOf(item: AlertMetricSpec): number {
  return item.maxValue > 0 ? item.maxValue : Number.MAX_SAFE_INTEGER;
}

/** operatorOf 返回当前比较方向，未设置时用指标默认方向。 */
function operatorOf(item: AlertMetricSpec): AlertOperator {
  return ruleOf(item.key).operator ?? item.operator ?? ">=";
}

/** operatorLabel 返回比较方向的标签：运行时长是「越小越坏」，标签需说明方向语义。 */
function operatorLabel(item: AlertMetricSpec): string {
  return item.operator === "<" || item.operator === "<=" ? "比较（越小越坏）" : "比较";
}

/** minutesOf 把秒换算为分钟（展示用）。 */
function minutesOf(seconds: number): number {
  return Math.round((seconds || 0) / 60);
}

/** percentOf 把占比换算为百分比（展示用）。 */
function percentOf(ratio: number): number {
  return Math.round((ratio || 0) * 100);
}

/** sourceText 返回取值来源的中文名。 */
function sourceText(source: AlertMetricSource): string {
  switch (source) {
    case "influx":
      return "时序库";
    case "agent":
      return "Agent";
    case "business":
      return "中心业务";
    default:
      return "未知来源";
  }
}

/** sourceTagType 返回取值来源标签的样式。 */
function sourceTagType(source: AlertMetricSource): "info" | "success" | "warning" {
  switch (source) {
    case "influx":
      return "info";
    case "agent":
      return "success";
    default:
      return "warning";
  }
}

/** isPlatformLimited 判断该指标是否只在单一平台可用（用于提示混合集群的影响）。 */
function isPlatformLimited(item: AlertMetricSpec): boolean {
  return (item.platforms ?? []).length === 1;
}

/** platformText 返回平台中文名。 */
function platformText(item: AlertMetricSpec): string {
  const platform = (item.platforms ?? [])[0] ?? "";
  return platform === "linux"
    ? "仅 Linux 可采集，"
    : platform === "windows"
      ? "仅 Windows 可采集，"
      : "";
}

/** sourceLabel 返回生效来源的中文说明。 */
function sourceLabel(metricKey: string): string {
  switch (props.sources?.[metricKey]) {
    case "agent":
      return "单机覆盖";
    case "role":
      return "继承角色";
    case "global":
      return "继承全局";
    default:
      return "";
  }
}

/** sourceTagTypeOfLayer 返回继承来源标签的样式：单机覆盖用主色，其余为信息色。 */
function sourceTagTypeOfLayer(metricKey: string): "primary" | "info" {
  return props.sources?.[metricKey] === "agent" ? "primary" : "info";
}

/** ignoreFSTypesOf 从 paramsJson 中解析忽略的文件系统列表。 */
function ignoreFSTypesOf(metricKey: string): string {
  const raw = ruleOf(metricKey).paramsJson;
  if (!raw) return "";
  try {
    const parsed = JSON.parse(raw) as { ignoreFstypes?: string[] };
    return (parsed.ignoreFstypes ?? []).join(",");
  } catch {
    return "";
  }
}

/** patchIgnoreFS 把忽略文件系统的输入写回 paramsJson。 */
function patchIgnoreFS(metricKey: string, value: string): void {
  const list = value
    .split(",")
    .map((item) => item.trim())
    .filter((item) => item !== "");
  patch(metricKey, { paramsJson: list.length > 0 ? JSON.stringify({ ignoreFstypes: list }) : "" });
}
</script>

<style scoped>
.alert-rule-editor {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.editor-hint {
  margin-bottom: 4px;
}
.group-collapse {
  border-top: none;
}
.group-title {
  margin-right: 8px;
  font-weight: 600;
}
.group-count {
  margin-right: 8px;
}
.group-hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.rule-row {
  padding: 12px 14px 0;
  margin-bottom: 10px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
}
.rule-row.disabled {
  background: var(--el-fill-color-lighter);
}
.rule-head {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-bottom: 6px;
}
.rule-name {
  font-weight: 600;
}
.rule-explain {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.rule-switch {
  margin-left: auto;
}
.rule-form {
  margin-top: 4px;
}
.rule-form :deep(.el-form-item) {
  margin-bottom: 10px;
}
.operator-select {
  width: 130px;
}
.unit-hint {
  margin-left: 6px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.full-row {
  width: 100%;
}
.full-row :deep(.el-input) {
  width: 420px;
}
</style>
