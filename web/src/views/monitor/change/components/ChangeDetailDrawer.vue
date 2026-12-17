<template>
  <el-drawer v-model="visible" :title="title" size="62%" @open="load">
    <div v-loading="loading" class="change-detail">
      <template v-if="detail">
        <!-- 概要：判定 + 对象 + 时间 -->
        <div class="summary">
          <el-tag :type="verdictTag" effect="dark">{{ verdictLabel }}</el-tag>
          <el-tag size="small" type="info">
            {{ detail.kindLabel || kindLabel(detail.event.kind) }}
          </el-tag>
          <span class="object-key">{{ detail.event.objectKey }}</span>
          <span class="dim">{{ formatDateTime(detail.event.observedAt) }}</span>
        </div>

        <el-descriptions :column="3" border size="small" class="desc">
          <el-descriptions-item label="操作者">
            {{ detail.event.actorUser || "未知" }}
            <el-tag v-if="detail.event.confidence === 'inferred'" size="small" type="warning">
              推断
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="来源">
            {{ detail.event.actorHow || detail.event.source || "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="变化">
            <span v-if="detail.event.added || detail.event.removed">
              <span class="add">+{{ detail.event.added }}</span>
              <span class="del">−{{ detail.event.removed }}</span>
            </span>
            <span v-else class="dim">-</span>
          </el-descriptions-item>
          <el-descriptions-item label="对象类型">
            {{ detail.event.objectType || "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="变更字段" :span="2">
            <el-tag v-for="field in fields" :key="field" size="small" class="field-tag">
              {{ field }}
            </el-tag>
            <span v-if="fields.length === 0" class="dim">-</span>
          </el-descriptions-item>
        </el-descriptions>

        <!-- 复核理由：可解释性是这块的核心，必须逐条列出 -->
        <el-card shadow="never" class="block">
          <template #header>
            <div class="block-header">
              <span>复核理由</span>
              <span class="dim">得分 {{ scoreText }}</span>
              <span v-if="detail.incidentId" class="dim">· {{ analysisStateText }}</span>
              <el-tag v-if="detail.chainStage" size="small" type="danger">
                攻击链阶段：{{ stageLabel(detail.chainStage) }}
              </el-tag>
              <el-tag v-if="detail.campaignId" size="small" type="danger" effect="plain">
                已并入攻击链
              </el-tag>
              <el-button
                v-if="detail.incidentId"
                link
                type="primary"
                size="small"
                class="analysis-btn"
                @click="emit('analysis', detail.incidentId)"
              >
                分析
              </el-button>
            </div>
          </template>
          <ul v-if="reasons.length" class="reason-list">
            <li v-for="(reason, index) in reasons" :key="index">{{ reason }}</li>
          </ul>
          <div v-else class="dim">无复核记录（可能仍在复核队列中）</div>
          <div class="review-hint dim">
            规则复核只看变更的形态（改了什么、谁改的、什么时候、同期发生了什么）。判为可疑的会交给
            Agent 做深度分析——变更本身永远不会被自动修改。
          </div>
        </el-card>

        <!-- 攻击链区块：标题 + 阶段 + 事件数 + 跳转 -->
        <el-card v-if="detail.campaignId" shadow="never" class="block campaign-box">
          <div class="campaign-row">
            <el-tag size="small" type="danger" effect="plain">已并入攻击链</el-tag>
            <span class="campaign-title">{{ detail.campaign?.title || "疑似攻击链" }}</span>
            <el-button
              link
              type="primary"
              size="small"
              class="campaign-jump"
              @click="emit('campaign', detail.campaignId)"
            >
              查看攻击链
            </el-button>
          </div>
          <div class="dim campaign-desc">
            {{ campaignDesc }}
          </div>
          <div class="dim campaign-hint">
            这次变更已被并入一条疑似攻击链（见 事件中心 →
            攻击链）。链路是关联推断：它说明这次变更出现在入侵时间线上，不等于已确认是攻击行为。
          </div>
        </el-card>

        <!-- 哈希链：证明这条记录没被改过 -->
        <el-card shadow="never" class="block">
          <template #header><span>完整性</span></template>
          <div class="chain-row">
            <span class="dim">前序哈希</span>
            <code>{{ detail.event.prevHash || "（链首）" }}</code>
          </div>
          <div class="chain-row">
            <span class="dim">本行哈希</span>
            <code>{{ detail.event.chainHash || "-" }}</code>
          </div>
          <div class="chain-hint dim">
            变更事实采用链式哈希：任何一行被改动，其后所有行的校验都会失败。
          </div>
        </el-card>

        <!-- 差异正文：先脱敏后 diff，敏感值已替换为占位符 -->
        <el-card shadow="never" class="block">
          <template #header>
            <div class="block-header">
              <span>内容差异</span>
              <el-tag v-if="detail.diff.truncated" size="small" type="warning">已截断</el-tag>
            </div>
          </template>
          <pre v-if="diffLines.length" class="diff"><code><span
            v-for="(line, index) in diffLines"
            :key="index"
            :class="diffClass(line)"
          >{{ line }}
</span></code></pre>
          <div v-else class="dim">没有可展示的文本差异（内容变化可能已被脱敏）</div>
        </el-card>

        <!-- 前后窗口对比：把「有没有搞坏东西」变成数字 -->
        <el-card shadow="never" class="block">
          <template #header>
            <div class="block-header">
              <span>影响对比</span>
              <span v-if="windowResult" class="dim">
                前 {{ Math.round(windowResult.beforeSec / 60) }}m / 后
                {{ Math.round(windowResult.afterSec / 60) }}m
              </span>
              <el-button
                link
                type="primary"
                size="small"
                :loading="windowLoading"
                @click="loadWindow"
              >
                重新计算
              </el-button>
            </div>
          </template>
          <el-alert
            v-if="windowResult && windowResult.verdict === 'insufficient'"
            type="info"
            :closable="false"
            show-icon
            title="样本不足，无法给出结论"
            :description="windowResult.reasons.join('；')"
          />
          <template v-else-if="windowResult">
            <div class="window-verdict">
              <el-tag
                :type="windowResult.verdict === 'degraded' ? 'danger' : 'success'"
                effect="plain"
              >
                {{ windowResult.verdict === "degraded" ? "指标劣化" : "未见劣化" }}
              </el-tag>
              <span v-if="windowResult.partial" class="dim">观测窗口仍在填充，结论可能变化</span>
              <span v-if="windowResult.reasons?.length" class="dim">
                · {{ windowResult.reasons.join("；") }}
              </span>
            </div>
            <el-table :data="windowResult.metrics" size="small" border>
              <el-table-column prop="label" label="指标" width="120" />
              <el-table-column label="变更前" width="100">
                <template #default="{ row }">{{ formatMetric(row.before.avg, row.unit) }}</template>
              </el-table-column>
              <el-table-column label="变更后" width="100">
                <template #default="{ row }">{{ formatMetric(row.after.avg, row.unit) }}</template>
              </el-table-column>
              <el-table-column label="变化" width="100">
                <template #default="{ row }">
                  <span :class="row.worsened ? 'del' : 'dim'">
                    {{
                      row.before.n && row.after.n
                        ? `${row.deltaPct > 0 ? "+" : ""}${row.deltaPct.toFixed(0)}%`
                        : "-"
                    }}
                  </span>
                </template>
              </el-table-column>
              <el-table-column prop="note" label="说明" min-width="200" show-overflow-tooltip />
            </el-table>
            <!-- 同期信号：指标之外的第二条腿 -->
            <div v-if="windowResult.signals" class="signal-box">
              <div class="signal-row">
                <span class="dim">同期信号：</span>
                <span>
                  前 {{ windowResult.signals.before }} → 后 {{ windowResult.signals.after }}
                </span>
              </div>
              <div
                v-for="(item, index) in windowResult.signals.items || []"
                :key="`sig-${index}`"
                class="dim signal-item"
              >
                · {{ item }}
              </div>
            </div>
            <div class="dim window-hint">
              以变更时间为分割点，比较前后各一段的指标均值。只说明时间上相关，不等于因果。
            </div>
          </template>
          <div v-else class="dim">尚未计算</div>
        </el-card>

        <!-- 关联变更：同一时间窗内可能相关的其他修改 -->
        <el-card v-if="detail.related && detail.related.length" shadow="never" class="block">
          <template #header><span>关联变更（30 分钟内）</span></template>
          <div v-for="item in detail.related" :key="item.event.id" class="related-row">
            <el-tag size="small" type="info">{{ kindLabel(item.event.kind) }}</el-tag>
            <span class="related-key">{{ item.event.objectKey }}</span>
            <span class="dim">{{ formatDateTime(item.event.observedAt) }}</span>
            <span class="dim">{{ item.reasons.join("；") }}</span>
          </div>
        </el-card>

        <!-- 回滚：危险操作，需要输入 RESTORE -->
        <el-card v-if="detail.restorable" shadow="never" class="block">
          <template #header><span>回滚</span></template>
          <el-alert
            type="warning"
            :closable="false"
            show-icon
            title="回滚会把快照内容写回目标路径，覆盖当前文件"
            description="回滚前系统会先把当前内容另存一份快照，因此回滚本身也可以再回滚。仅支持配置与账号类变更。"
          />
          <div class="restore-row">
            <el-input
              v-model="confirmText"
              placeholder="输入 RESTORE 以确认"
              class="restore-input"
            />
            <el-button
              v-hasPerm="'monitor:change:act'"
              type="danger"
              :disabled="confirmText !== 'RESTORE'"
              :loading="restoring"
              @click="handleRestore"
            >
              执行回滚
            </el-button>
          </div>
        </el-card>
        <el-card v-else-if="detail.snapshotAvailable === false" shadow="never" class="block">
          <template #header><span>回滚</span></template>
          <div class="dim">
            该变更没有可用快照，无法回滚。
            {{
              detail.event.kind === "config" || detail.event.kind === "account"
                ? ""
                : "（该类型不支持回滚）"
            }}
          </div>
        </el-card>
      </template>
      <el-empty v-else-if="!loading" description="未找到变更记录" />
    </div>
    <template #footer>
      <div class="drawer-footer">
        <el-button @click="visible = false">取消</el-button>
        <el-button v-if="detail" v-hasPerm="'monitor:change:config'" @click="handleIgnore">
          忽略此类变更
        </el-button>
      </div>
    </template>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { ElMessage } from "element-plus";

import ChangeAPI from "@/api/change";
import { KIND_LABELS, VERDICT_LABELS } from "@/api/change";
import type { ChangeDetail, WindowResult } from "@/api/change/types";
import { formatDateTime } from "@/utils/format";

defineOptions({ name: "ChangeDetailDrawer" });

const props = defineProps<{
  /** 是否显示 */
  modelValue: boolean;
  /** Agent 标识（事件 ID 只在单个 Agent 内唯一） */
  agentId: string;
  /** 事件标识 */
  changeId: string;
}>();

const emit = defineEmits<{
  (event: "update:modelValue", value: boolean): void;
  (event: "restored"): void;
  /** 打开事件中心的事件详情（分析）。 */
  (event: "analysis", incidentId: string): void;
  /** 忽略此类变更（预填父目录 /*）。 */
  (event: "ignore", pattern: string): void;
  /** 跳转到攻击链。 */
  (event: "campaign", campaignId: string): void;
}>();

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit("update:modelValue", value),
});

const loading = ref(false);
const detail = ref<ChangeDetail | null>(null);
const windowResult = ref<WindowResult | null>(null);
const windowLoading = ref(false);
const restoring = ref(false);
const confirmText = ref("");

/** title 抽屉标题：类型 + 对象名。 */
const title = computed(() => {
  if (!detail.value) return "变更详情";
  return `${kindLabel(detail.value.event.kind)} · ${detail.value.event.objectKey}`;
});

/** verdictLabel 判定中文名。 */
const verdictLabel = computed(() => {
  const verdict = detail.value?.review?.verdict ?? "normal";
  return VERDICT_LABELS[verdict] ?? verdict;
});

/** verdictTag 判定徽标样式。 */
const verdictTag = computed<"success" | "warning" | "danger">(() => {
  const verdict = detail.value?.review?.verdict ?? "normal";
  if (verdict === "suspicious") return "danger";
  if (verdict === "unclear") return "warning";
  return "success";
});

/** reasons 复核理由。 */
const reasons = computed(() => detail.value?.reasons ?? []);

/** scoreText 得分（两位小数）。 */
const scoreText = computed(() => (detail.value?.review?.score ?? 0).toFixed(2));

/** analysisStateText 事件分析状态文案。 */
const analysisStateText = computed(() => {
  const status = detail.value?.incidentState?.status;
  if (!status) return "等待分析";
  if (["triggered", "running", "awaiting_approval"].includes(status)) return "分析中";
  if (["resolved", "failed", "resolved_unverified", "taken_over"].includes(status)) return "已分析";
  if (status === "ignored") return "已忽略";
  return "等待分析";
});

/** campaignDesc 攻击链摘要：阶段列表 + 事件数。 */
const campaignDesc = computed(() => {
  const camp = detail.value?.campaign;
  if (!camp) return "";
  const stages = (camp.stages || []).map((stage) => stageLabel(stage)).join(" → ");
  const parts: string[] = [];
  if (stages) parts.push(`阶段：${stages}`);
  if (camp.incidentCount) parts.push(`${camp.incidentCount} 个事件`);
  if (camp.severity) parts.push(`严重级 ${camp.severity}`);
  return parts.join(" · ");
});

/** stageLabel 攻击链阶段中文名。 */
function stageLabel(stage: string): string {
  const map: Record<string, string> = {
    initial_access: "初始访问",
    execution: "执行落地",
    persistence: "持久化",
    c2: "外联控制",
    impact: "影响",
  };
  return map[stage] || stage;
}

/** handleIgnore 打开忽略规则并预填父目录通配模式。 */
function handleIgnore(): void {
  const key = detail.value?.event.objectKey || "";
  const idx = key.lastIndexOf("/");
  const pattern = idx > 0 ? `${key.slice(0, idx)}/*` : key;
  emit("ignore", pattern);
}

/** fields 变化字段（逗号分隔串转数组）。 */
const fields = computed(() => {
  const raw = detail.value?.event.fields ?? "";
  return raw ? raw.split(",").filter((item) => item !== "") : [];
});

/** diffLines 差异正文按行切分。 */
const diffLines = computed(() => {
  const body = detail.value?.diff?.body ?? "";
  if (!body) return [];
  return body.replace(/\n$/, "").split("\n");
});

/** load 加载详情与窗口对比。 */
async function load(): Promise<void> {
  if (!props.agentId || !props.changeId) return;
  loading.value = true;
  confirmText.value = "";
  windowResult.value = null;
  try {
    detail.value = await ChangeAPI.getChangeDetail(props.agentId, props.changeId);
  } finally {
    loading.value = false;
  }
  await loadWindow();
}

/** loadWindow 计算前后窗口对比（独立加载，失败不影响详情展示）。 */
async function loadWindow(): Promise<void> {
  if (!props.agentId || !props.changeId) return;
  windowLoading.value = true;
  try {
    windowResult.value = await ChangeAPI.getChangeWindow(props.agentId, props.changeId);
  } catch {
    windowResult.value = null;
  } finally {
    windowLoading.value = false;
  }
}

/** handleRestore 执行回滚。 */
async function handleRestore(): Promise<void> {
  if (confirmText.value !== "RESTORE") return;
  restoring.value = true;
  try {
    const result = await ChangeAPI.restoreChange(props.agentId, props.changeId, "RESTORE");
    ElMessage.success(result.message || "回滚完成");
    emit("restored");
    await load();
  } finally {
    restoring.value = false;
  }
}

/** kindLabel 类型中文名。 */
function kindLabel(kind: string): string {
  return KIND_LABELS[kind] ?? kind;
}

/** diffClass 按行首字符着色。 */
function diffClass(line: string): string {
  if (line.startsWith("+")) return "diff-add";
  if (line.startsWith("-")) return "diff-del";
  if (line.startsWith("@@")) return "diff-hunk";
  return "";
}

/** formatMetric 按单位格式化数值。 */
function formatMetric(value: number, unit: string): string {
  if (value === undefined || value === null) return "-";
  const digits = unit === "%" || unit === "°C" || unit === "倍" ? 1 : 0;
  return `${value.toFixed(digits)}${unit}`;
}

// formatDateTime 已收编至 @/utils/format（P2-3），模板中直接使用导入的实现。
</script>

<style scoped>
.change-detail {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.summary {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}
.object-key {
  font-family: var(--el-font-family-mono, monospace);
  font-size: 13px;
  word-break: break-all;
}
.dim {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.add {
  margin-right: 6px;
  color: #15803d;
}
.del {
  color: #b91c1c;
}
.block-header {
  display: flex;
  gap: 10px;
  align-items: center;
}
.analysis-btn {
  margin-left: auto;
}
.reason-list {
  padding-left: 20px;
  margin: 0;
  line-height: 1.9;
}
.chain-row {
  display: flex;
  gap: 10px;
  align-items: baseline;
  margin-bottom: 4px;
}
.chain-row code {
  font-size: 12px;
  word-break: break-all;
}
.chain-hint {
  margin-top: 6px;
}
.diff {
  max-height: 420px;
  padding: 8px 10px;
  margin: 0;
  overflow: auto;
  font-size: 12px;
  line-height: 1.6;
  background: var(--el-fill-color-lighter);
  border-radius: 4px;
}
.diff-add {
  color: #15803d;
}
.diff-del {
  color: #b91c1c;
}
.diff-hunk {
  color: var(--el-text-color-secondary);
}
.window-verdict {
  display: flex;
  gap: 10px;
  align-items: center;
  margin-bottom: 8px;
}
.related-row {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 4px 0;
  border-bottom: 1px dashed var(--el-border-color-lighter);
}
.related-key {
  flex: 1;
  font-family: var(--el-font-family-mono, monospace);
  font-size: 12px;
  word-break: break-all;
}
.restore-row {
  display: flex;
  gap: 10px;
  margin-top: 12px;
}
.restore-input {
  width: 240px;
}
.field-tag {
  margin-right: 4px;
}
.review-hint {
  margin-top: 8px;
  line-height: 1.6;
}
.campaign-box {
  border-color: var(--el-color-danger-light-5);
}
.campaign-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.campaign-title {
  font-size: 13px;
  font-weight: 600;
}
.campaign-jump {
  margin-left: auto;
}
.campaign-desc {
  margin-top: 6px;
}
.campaign-hint {
  margin-top: 6px;
  line-height: 1.6;
}
.signal-box {
  padding-top: 8px;
  margin-top: 10px;
  border-top: 1px dashed var(--el-border-color-lighter);
}
.signal-row {
  display: flex;
  gap: 6px;
  align-items: center;
  font-size: 13px;
}
.signal-item {
  line-height: 1.7;
}
.window-hint {
  margin-top: 6px;
}
.drawer-footer {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}
</style>
