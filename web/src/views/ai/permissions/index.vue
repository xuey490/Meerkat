<template>
  <div class="flex flex-col gap-4 p-5">
    <!-- 上帝模式提示：跳过一切人工确认，仅保留禁用工具与硬拦截 -->
    <el-alert
      v-if="godMode"
      type="error"
      :closable="false"
      show-icon
      title="上帝模式已开启"
      description="除「禁用」工具与安全护栏硬拦截（含极高危 Critical 命令）外，所有工具调用将自动执行，不再弹出审批确认。可在「AI 中心 → 助手行为 → 无需确认直接执行」中关闭。"
    />

    <!-- 工具权限 -->
    <el-card shadow="never">
      <template #header>
        <div class="flex items-center justify-between">
          <span>工具权限</span>
          <span class="text-xs text-[var(--el-text-color-secondary)]">
            未覆盖的工具按风险等级决定是否需要确认；覆盖后立即生效。
          </span>
        </div>
      </template>

      <el-table v-loading="loading" :data="view.tools" stripe row-key="name">
        <el-table-column prop="name" label="工具" min-width="220" show-overflow-tooltip />
        <el-table-column label="风险" width="100">
          <template #default="{ row }">
            <el-tag :type="riskTagType(row as ToolPolicyEntry)" size="small">
              {{ riskLabel(row as ToolPolicyEntry) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="覆盖策略" width="150">
          <template #default="{ row }">
            <el-select
              :model-value="row.override"
              size="small"
              :disabled="!canManage"
              @change="(val: string) => changeOverride(row as ToolPolicyEntry, val)"
            >
              <el-option label="默认（按风险）" value="" />
              <el-option label="auto 免确认" value="auto" />
              <el-option label="confirm 需确认" value="confirm" />
              <el-option label="deny 禁用" value="deny" />
            </el-select>
          </template>
        </el-table-column>
        <el-table-column label="生效动作" width="110">
          <template #default="{ row }">
            <el-tag :type="actionTagType(row as ToolPolicyEntry)" size="small" effect="plain">
              {{ actionLabel(row as ToolPolicyEntry) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="来源" width="110">
          <template #default="{ row }">
            <span>{{ sourceLabel(row as ToolPolicyEntry) }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="kind" label="类别" width="110" show-overflow-tooltip />
      </el-table>

      <div class="mt-3 text-xs leading-5 text-[var(--el-text-color-secondary)]">
        说明：交互式 AI 助手中，未显式覆盖的非只读工具还会按「AI 中心 → 助手行为 →
        无需确认直接执行」的风险上限与具体命令分级判定：
        不超过上限的命令自动执行，超过上限的弹出审批卡片；极高危（Critical）命令始终拦截。
        人工覆盖为 confirm 的工具与未放行的外部 MCP 工具仍需确认（开启上帝模式时除外）。
      </div>
    </el-card>

    <!-- 审批留痕 -->
    <el-card shadow="never">
      <template #header>
        <span>审批留痕</span>
      </template>

      <el-table v-loading="approvalLoading" :data="approvals" stripe>
        <el-table-column prop="tool" label="工具" min-width="160" show-overflow-tooltip />
        <el-table-column prop="level" label="级别" width="90" />
        <el-table-column prop="command" label="命令" min-width="220" show-overflow-tooltip>
          <template #default="{ row }">
            <span>{{ (row as AiApproval).command || "—" }}</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="approvalTagType(row as AiApproval)" size="small">
              {{ approvalLabel(row as AiApproval) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作人" width="110">
          <template #default="{ row }">
            <span>{{ (row as AiApproval).operator || "—" }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="createdAt" label="发起时间" min-width="160">
          <template #default="{ row }">
            <span>{{ formatTime((row as AiApproval).createdAt) }}</span>
          </template>
        </el-table-column>
      </el-table>

      <el-pagination
        v-model:current-page="pageNum"
        v-model:page-size="pageSize"
        :total="total"
        :page-sizes="[10, 20, 50]"
        layout="total, sizes, prev, pager, next"
        class="mt-4 justify-end"
        @size-change="fetchApprovals"
        @current-change="fetchApprovals"
      />
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ElMessage } from "element-plus";
import AiAPI from "@/api/ai";
import type { AiApproval, ToolPolicyEntry, ToolPermissionsView, ToolRisk } from "@/api/ai";
import { hasPerm } from "@/utils/auth";

defineOptions({ name: "AiPermissions" });

/** ElTag 的可用 type 集合。 */
type TagType = "success" | "warning" | "danger" | "info" | "primary";

const loading = ref(false);
const view = ref<ToolPermissionsView>({ tools: [], mcpServers: [], overrides: {} });
/** 是否开启上帝模式（ai.auto_up_to = god）。 */
const godMode = ref(false);

const canManage = computed(() => hasPerm("ai:settings:update"));

const RISK_TAG: Record<ToolRisk, TagType> = {
  readonly: "success",
  low_write: "warning",
  high_write: "danger",
};
const RISK_LABEL: Record<ToolRisk, string> = {
  readonly: "只读",
  low_write: "低危写",
  high_write: "高危写",
};
const riskTagType = (row: ToolPolicyEntry): TagType => RISK_TAG[row.risk] ?? "info";
const riskLabel = (row: ToolPolicyEntry): string => RISK_LABEL[row.risk] ?? row.risk;

const ACTION_TAG: Record<ToolPolicyEntry["action"], TagType> = {
  auto: "success",
  confirm: "warning",
  deny: "danger",
};
const ACTION_LABEL: Record<ToolPolicyEntry["action"], string> = {
  auto: "免确认",
  confirm: "需确认",
  deny: "禁用",
};
/** effectiveAction 返回当前生效动作：上帝模式下除「禁用」外一律按免确认展示。 */
function effectiveAction(row: ToolPolicyEntry): ToolPolicyEntry["action"] {
  if (godMode.value && row.action !== "deny") return "auto";
  return row.action;
}

const actionTagType = (row: ToolPolicyEntry): TagType => ACTION_TAG[effectiveAction(row)] ?? "info";
const actionLabel = (row: ToolPolicyEntry): string =>
  ACTION_LABEL[effectiveAction(row)] ?? row.action;

/** SOURCE_LABEL 是生效决策来源的展示文案。 */
const SOURCE_LABEL: Record<ToolPolicyEntry["source"], string> = {
  override: "人工覆盖",
  risk: "按风险",
  external: "外部默认",
};
/** sourceLabel 返回生效决策来源文案；上帝模式下非禁用工具标注为「上帝模式」。 */
function sourceLabel(row: ToolPolicyEntry): string {
  if (godMode.value && row.action !== "deny") return "上帝模式";
  return SOURCE_LABEL[row.source] ?? row.source;
}

/** changeOverride 行内切换覆盖策略：合并既有覆盖表后全量提交（选「默认」即移除该条覆盖）。 */
async function changeOverride(row: ToolPolicyEntry, value: string) {
  const overrides: Record<string, string> = { ...view.value.overrides };
  if (value) {
    overrides[row.name] = value;
  } else {
    delete overrides[row.name];
  }
  const fresh = await AiAPI.updateToolPolicy(overrides);
  view.value = fresh;
  ElMessage.success("策略已保存");
}

async function fetchTools() {
  loading.value = true;
  try {
    view.value = await AiAPI.getToolPermissions();
  } finally {
    loading.value = false;
  }
}

// ---------------- 审批留痕 ----------------
const approvalLoading = ref(false);
const approvals = ref<AiApproval[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);

const APPROVAL_TAG: Record<AiApproval["status"], TagType> = {
  pending: "warning",
  approved: "success",
  rejected: "danger",
  expired: "info",
};
const APPROVAL_LABEL: Record<AiApproval["status"], string> = {
  pending: "待审批",
  approved: "已批准",
  rejected: "已拒绝",
  expired: "已过期",
};
const approvalTagType = (row: AiApproval): TagType => APPROVAL_TAG[row.status] ?? "info";
const approvalLabel = (row: AiApproval): string => APPROVAL_LABEL[row.status] ?? row.status;

/** formatTime 把 RFC3339 时间渲染为本地短格式。 */
function formatTime(value: string): string {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString("zh-CN", { hour12: false });
}

async function fetchApprovals() {
  approvalLoading.value = true;
  try {
    const res = await AiAPI.listApprovals(pageNum.value, pageSize.value);
    approvals.value = res.list ?? [];
    total.value = res.total ?? 0;
  } finally {
    approvalLoading.value = false;
  }
}

/** fetchSettings 读取助手设置，判断是否开启上帝模式。 */
async function fetchSettings() {
  try {
    const values = await AiAPI.getSettings();
    godMode.value = values["ai.auto_up_to"] === "god";
  } catch {
    godMode.value = false;
  }
}

onMounted(async () => {
  await Promise.all([fetchTools(), fetchApprovals(), fetchSettings()]);
});
</script>
