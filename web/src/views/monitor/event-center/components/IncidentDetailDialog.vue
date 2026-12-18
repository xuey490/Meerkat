<template>
  <el-dialog
    v-model="visible"
    :title="detail?.incident?.title || '事件详情'"
    width="920px"
    top="6vh"
    destroy-on-close
    append-to-body
  >
    <div v-loading="loading" class="incident-detail">
      <template v-if="detail">
        <!-- 概要：标签行 + 摘要 -->
        <div class="meta-row">
          <el-tag size="small" type="info">{{ familyText(detail.incident.family) }}</el-tag>
          <el-tag size="small" :type="severityTagType(detail.incident.severity)">
            {{ detail.incident.severity }}
          </el-tag>
          <el-tag size="small" :type="statusTagType(detail.incident.status)">
            {{ statusText(detail.incident.status) }}
          </el-tag>
          <el-tag
            v-if="detail.incident.mode"
            size="small"
            :type="modeTagType(detail.incident.mode)"
          >
            {{ modeText(detail.incident.mode) }}
          </el-tag>
          <el-tag v-if="detail.incident.campaignId" size="small" type="danger">攻击链</el-tag>
          <span class="meta-text">
            {{ formatTime(detail.incident.firstSeen) }} →
            {{ formatTime(detail.incident.lastSeen) }} · 共 {{ detail.incident.count }} 次信号
          </span>
        </div>
        <el-descriptions :column="3" size="small" border class="desc">
          <el-descriptions-item label="主机">
            {{ detail.incident.agentName || detail.incident.agentId || "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="对象">
            <span class="mono">{{ detail.incident.subject || "-" }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="策略">
            {{ detail.incident.policyName || "-" }}
          </el-descriptions-item>
        </el-descriptions>
        <el-alert
          v-if="detail.incident.summary"
          :title="'结论 / 摘要'"
          type="info"
          :closable="false"
          class="summary-alert"
        >
          <div class="prewrap">{{ detail.incident.summary }}</div>
        </el-alert>

        <!-- 攻击链上下文 -->
        <el-alert
          v-if="detail.campaign"
          :title="detail.campaign.title"
          type="error"
          :closable="false"
          class="summary-alert"
        >
          <div class="prewrap">{{ detail.campaign.narrative }}</div>
        </el-alert>

        <!-- 人工判定 -->
        <div class="verdict-row">
          <span class="verdict-label">判定：</span>
          <el-button
            v-hasPerm="'monitor:eventcenter:act'"
            size="small"
            type="success"
            plain
            :disabled="!incidentActive"
            @click="onFeedback('true_positive')"
          >
            判断正确
          </el-button>
          <el-button
            v-hasPerm="'monitor:eventcenter:act'"
            size="small"
            type="warning"
            plain
            :disabled="!incidentActive"
            @click="onFeedback('false_positive')"
          >
            误报
          </el-button>
          <el-button
            v-hasPerm="'monitor:eventcenter:act'"
            size="small"
            type="danger"
            plain
            :disabled="!incidentActive"
            @click="onTakeover"
          >
            我来接管
          </el-button>
          <el-button
            v-hasPerm="'monitor:eventcenter:act'"
            size="small"
            type="primary"
            plain
            :disabled="!incidentActive"
            @click="onIgnore"
          >
            忽略
          </el-button>
          <el-button
            v-hasPerm="'monitor:eventcenter:act'"
            size="small"
            type="primary"
            :disabled="!incidentActive"
            @click="onResolve"
          >
            标记已处置
          </el-button>
        </div>

        <!-- 处置动作（隔离 / 封禁 / 冻结） -->
        <div class="section-block">
          <div class="section-title">
            处置动作（经 SSH / Agent 控制通道在目标主机执行，全部留痕）
          </div>
          <div class="action-row">
            <el-button
              v-hasPerm="'monitor:eventcenter:quarantine'"
              size="small"
              :disabled="!incidentActive"
              @click="quarantineVisible = true"
            >
              隔离文件
            </el-button>
            <el-button
              v-hasPerm="'monitor:eventcenter:block'"
              size="small"
              :disabled="!incidentActive"
              @click="blockVisible = true"
            >
              封禁 IP
            </el-button>
            <el-button
              v-hasPerm="'monitor:eventcenter:freeze'"
              size="small"
              :disabled="!incidentActive"
              @click="freezeVisible = true"
            >
              冻结进程
            </el-button>
          </div>
        </div>

        <!-- 关联信号 -->
        <div class="section-block">
          <div class="section-title">关联信号（{{ detail.signals.length }}）</div>
          <el-table :data="detail.signals" size="small" stripe max-height="220">
            <el-table-column label="时间" width="160">
              <template #default="{ row }">{{ formatTime(row.observedAt) }}</template>
            </el-table-column>
            <el-table-column label="类型" width="90">
              <template #default="{ row }">
                <el-tag size="small" :type="severityTagType(row.severity)">{{ row.kind }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="subject" label="对象" min-width="180" show-overflow-tooltip />
            <el-table-column prop="message" label="内容" min-width="260" show-overflow-tooltip />
          </el-table>
        </div>

        <!-- 处置链 / 动作 -->
        <div class="section-block">
          <div class="section-title">动作链（{{ detail.actions.length }}）</div>
          <el-table :data="detail.actions" size="small" stripe max-height="220">
            <el-table-column label="时间" width="160">
              <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column prop="tool" label="工具" width="150">
              <template #default="{ row }">
                <span class="mono">{{ row.tool }}</span>
              </template>
            </el-table-column>
            <el-table-column label="裁决" width="90">
              <template #default="{ row }">
                <el-tag size="small" :type="verdictTagType(row.verdict)">
                  {{ verdictText(row.verdict) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="operator" label="操作人" width="110" />
            <el-table-column prop="result" label="结果" min-width="220" show-overflow-tooltip />
          </el-table>
        </div>

        <!-- 运行记录 -->
        <div class="section-block">
          <div class="section-title">运行记录（{{ detail.runs.length }}）</div>
          <el-table :data="detail.runs" size="small" stripe max-height="200">
            <el-table-column label="时间" width="160">
              <template #default="{ row }">{{ formatTime(row.startedAt) }}</template>
            </el-table-column>
            <el-table-column label="状态" width="90">
              <template #default="{ row }">
                <el-tag size="small" :type="runStatusTag(row.status)">
                  {{ runStatusText(row.status) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="policyName" label="策略" width="140" show-overflow-tooltip />
            <el-table-column label="步骤/工具/写" width="110">
              <template #default="{ row }">
                {{ row.steps }}/{{ row.tools }}/{{ row.writes }}
              </template>
            </el-table-column>
            <el-table-column prop="summary" label="摘要" min-width="240" show-overflow-tooltip />
          </el-table>
        </div>

        <!-- 隔离与封禁（该事件产生的） -->
        <div v-if="detail.quarantine.length || detail.blocks.length" class="section-block">
          <div class="section-title">本事件的隔离与封禁</div>
          <el-table v-if="detail.quarantine.length" :data="detail.quarantine" size="small" stripe>
            <el-table-column
              prop="originalPath"
              label="隔离文件"
              min-width="280"
              show-overflow-tooltip
            />
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag size="small" :type="row.restoredAt ? 'success' : 'warning'">
                  {{ row.restoredAt ? "已还原" : "隔离中" }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="100">
              <template #default="{ row }">
                <el-button
                  v-if="!row.restoredAt"
                  v-hasPerm="'monitor:eventcenter:quarantine'"
                  size="small"
                  link
                  type="primary"
                  @click="emitRestore(row as QuarantineItem)"
                >
                  还原
                </el-button>
              </template>
            </el-table-column>
          </el-table>
          <el-table v-if="detail.blocks.length" :data="detail.blocks" size="small" stripe>
            <el-table-column prop="ip" label="封禁 IP" width="160" />
            <el-table-column label="状态" width="120">
              <template #default="{ row }">
                <el-tag size="small" :type="blockActive(row as BlockedIP) ? 'danger' : 'info'">
                  {{ blockActive(row as BlockedIP) ? "生效中" : "已解封" }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="reason" label="原因" min-width="200" show-overflow-tooltip />
            <el-table-column label="操作" width="100">
              <template #default="{ row }">
                <el-button
                  v-if="blockActive(row as BlockedIP)"
                  v-hasPerm="'monitor:eventcenter:block'"
                  size="small"
                  link
                  type="primary"
                  @click="emitUnblock(row as BlockedIP)"
                >
                  解封
                </el-button>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </template>
    </div>

    <!-- 隔离文件 -->
    <el-dialog v-model="quarantineVisible" title="隔离文件（可还原）" width="520px" append-to-body>
      <el-form label-width="90px">
        <el-form-item label="文件路径" required>
          <el-input v-model="quarantineForm.path" placeholder="/var/www/shell.php" />
        </el-form-item>
        <el-form-item label="原因">
          <el-input v-model="quarantineForm.reason" placeholder="疑似 WebShell" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="quarantineVisible = false">取消</el-button>
        <el-button type="warning" :loading="actionLoading" @click="submitQuarantine">
          确认隔离
        </el-button>
      </template>
    </el-dialog>

    <!-- 封禁 IP -->
    <el-dialog
      v-model="blockVisible"
      title="临时封禁 IP（到期自动解封）"
      width="520px"
      append-to-body
    >
      <el-form label-width="90px">
        <el-form-item label="IP 地址" required>
          <el-input v-model="blockForm.ip" placeholder="192.168.1.100" />
        </el-form-item>
        <el-form-item label="时长（分）">
          <el-input-number v-model="blockForm.ttlMinutes" :min="5" :max="1440" :step="15" />
        </el-form-item>
        <el-form-item label="原因">
          <el-input v-model="blockForm.reason" placeholder="SSH 爆破来源" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="blockVisible = false">取消</el-button>
        <el-button type="danger" :loading="actionLoading" @click="submitBlock">确认封禁</el-button>
      </template>
    </el-dialog>

    <!-- 冻结进程 -->
    <el-dialog
      v-model="freezeVisible"
      title="冻结进程（SIGSTOP，可恢复）"
      width="520px"
      append-to-body
    >
      <el-form label-width="90px">
        <el-form-item label="匹配串" required>
          <el-input v-model="freezeForm.pattern" placeholder="进程名或命令行关键字，如 minerd" />
        </el-form-item>
        <el-form-item>
          <el-button size="small" :loading="actionLoading" @click="submitFreeze">冻结</el-button>
          <el-button size="small" :loading="actionLoading" @click="submitResume">恢复</el-button>
        </el-form-item>
      </el-form>
    </el-dialog>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";

import ChangeAPI from "@/api/change";
import type { ScoredChange } from "@/api/change/types";
import EventCenterAPI from "@/api/eventcenter";
import type { BlockedIP, IncidentDetail, QuarantineItem } from "@/api/eventcenter/types";
import {
  familyText,
  formatTime,
  modeTagType,
  modeText,
  severityTagType,
  statusTagType,
  statusText,
  verdictTagType,
  verdictText,
} from "./display";

const props = defineProps<{
  /** v-model 控制显隐。 */
  modelValue: boolean;
  /** 事件 ID；为空表示关闭。 */
  incidentId: string;
}>();

const emit = defineEmits<{
  (e: "update:modelValue", value: boolean): void;
  (e: "changed"): void;
  (e: "restore", item: QuarantineItem): void;
  (e: "unblock", item: BlockedIP): void;
}>();

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit("update:modelValue", value),
});

const loading = ref(false);
const detail = ref<IncidentDetail | null>(null);
const relatedChanges = ref<ScoredChange[]>([]);
const actionLoading = ref(false);

const quarantineVisible = ref(false);
const quarantineForm = ref({ path: "", reason: "" });
const blockVisible = ref(false);
const blockForm = ref({ ip: "", ttlMinutes: 60, reason: "" });
const freezeVisible = ref(false);
const freezeForm = ref({ pattern: "" });

/** incidentActive 事件是否仍可处置（本地计算属性，供模板禁用按钮）。 */
const incidentActive = computed(() =>
  detail.value
    ? ["open", "triggered", "running", "awaiting_approval"].includes(detail.value.incident.status)
    : false
);

watch(
  () => [props.modelValue, props.incidentId] as const,
  ([open]) => {
    if (open && props.incidentId) {
      void load();
    }
    if (!open) {
      detail.value = null;
      relatedChanges.value = [];
    }
  }
);

/** load 拉取事件详情。 */
async function load(): Promise<void> {
  loading.value = true;
  try {
    detail.value = await EventCenterAPI.getIncident(props.incidentId);
  } finally {
    loading.value = false;
  }
  // 相关变更独立加载：失败不影响事件详情本身。
  try {
    const result = await ChangeAPI.getRelatedByIncident(props.incidentId);
    relatedChanges.value = result.list || [];
  } catch {
    relatedChanges.value = [];
  }
}

function runStatusText(status: string): string {
  const map: Record<string, string> = {
    running: "运行中",
    success: "成功",
    failed: "失败",
    skipped: "已跳过",
    suspended: "待确认",
  };
  return map[status] || status;
}

function runStatusTag(status: string): "success" | "warning" | "danger" | "info" | "primary" {
  switch (status) {
    case "success":
      return "success";
    case "failed":
      return "danger";
    case "running":
      return "primary";
    case "suspended":
      return "warning";
    default:
      return "info";
  }
}

function blockActive(row: BlockedIP): boolean {
  return !row.releasedAt && new Date(row.expiresAt).getTime() > Date.now();
}

/** changed 通知父组件刷新列表。 */
function changed(): void {
  emit("changed");
  void load();
}

async function onFeedback(verdict: "true_positive" | "false_positive"): Promise<void> {
  const label = verdict === "true_positive" ? "判断正确" : "误报";
  try {
    await ElMessageBox.confirm(
      `确认将该事件判定为「${label}」？判定结果用于后续阈值调优。`,
      "人工判定",
      {
        confirmButtonText: "确认",
        cancelButtonText: "取消",
        type: "info",
      }
    );
  } catch {
    return;
  }
  try {
    await EventCenterAPI.feedbackIncident(props.incidentId, verdict);
    ElMessage.success("已记录判定");
    changed();
  } catch {
    // 拦截器已提示
  }
}

async function onTakeover(): Promise<void> {
  try {
    await ElMessageBox.confirm("接管后自动处置不再对该事件动作，确认接管？", "我来接管", {
      confirmButtonText: "接管",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  try {
    await EventCenterAPI.takeoverIncident(props.incidentId);
    ElMessage.success("已接管");
    changed();
  } catch {
    // 拦截器已提示
  }
}

async function onIgnore(): Promise<void> {
  let note: string;
  try {
    const result = await ElMessageBox.prompt(
      "备注（可空）：同类事件 7 天内被忽略 2 次将不再自动处置",
      "忽略事件",
      {
        confirmButtonText: "忽略",
        cancelButtonText: "取消",
        inputPlaceholder: "忽略原因",
      }
    );
    note = result.value || "";
  } catch {
    return;
  }
  try {
    await EventCenterAPI.ignoreIncident(props.incidentId, note);
    ElMessage.success("已忽略");
    changed();
  } catch {
    // 拦截器已提示
  }
}

async function onResolve(): Promise<void> {
  let summary: string;
  try {
    const result = await ElMessageBox.prompt("处置说明（可空）：做了什么、结果如何", "标记已处置", {
      confirmButtonText: "确认",
      cancelButtonText: "取消",
      inputPlaceholder: "处置说明",
    });
    summary = result.value || "";
  } catch {
    return;
  }
  try {
    await EventCenterAPI.resolveIncident(props.incidentId, summary);
    ElMessage.success("已标记为已处置");
    changed();
  } catch {
    // 拦截器已提示
  }
}

async function submitQuarantine(): Promise<void> {
  if (!quarantineForm.value.path.trim()) {
    ElMessage.warning("请填写文件路径");
    return;
  }
  actionLoading.value = true;
  try {
    const item = await EventCenterAPI.quarantineFile(
      props.incidentId,
      quarantineForm.value.path.trim(),
      quarantineForm.value.reason
    );
    ElMessage.success(`已隔离：${item.storedPath || item.originalPath}`);
    quarantineVisible.value = false;
    quarantineForm.value = { path: "", reason: "" };
    changed();
  } catch {
    // 拦截器已提示
  } finally {
    actionLoading.value = false;
  }
}

async function submitBlock(): Promise<void> {
  if (!blockForm.value.ip.trim()) {
    ElMessage.warning("请填写 IP 地址");
    return;
  }
  actionLoading.value = true;
  try {
    const rec = await EventCenterAPI.blockIP(
      props.incidentId,
      blockForm.value.ip.trim(),
      blockForm.value.ttlMinutes,
      blockForm.value.reason
    );
    ElMessage.success(`已封禁 ${rec.ip}，到期自动解封`);
    blockVisible.value = false;
    blockForm.value = { ip: "", ttlMinutes: 60, reason: "" };
    changed();
  } catch {
    // 拦截器已提示
  } finally {
    actionLoading.value = false;
  }
}

async function submitFreeze(): Promise<void> {
  if (!freezeForm.value.pattern.trim()) {
    ElMessage.warning("请填写进程匹配串");
    return;
  }
  actionLoading.value = true;
  try {
    const res = await EventCenterAPI.freezeProcess(
      props.incidentId,
      freezeForm.value.pattern.trim()
    );
    ElMessage.success(res.output || "已冻结");
    changed();
  } catch {
    // 拦截器已提示
  } finally {
    actionLoading.value = false;
  }
}

async function submitResume(): Promise<void> {
  if (!freezeForm.value.pattern.trim()) {
    ElMessage.warning("请填写进程匹配串");
    return;
  }
  actionLoading.value = true;
  try {
    const res = await EventCenterAPI.resumeProcess(
      props.incidentId,
      freezeForm.value.pattern.trim()
    );
    ElMessage.success(res.output || "已恢复");
    changed();
  } catch {
    // 拦截器已提示
  } finally {
    actionLoading.value = false;
  }
}

function emitRestore(item: QuarantineItem): void {
  emit("restore", item);
}

function emitUnblock(item: BlockedIP): void {
  emit("unblock", item);
}

defineExpose({ load });
</script>

<style scoped>
.related-hint {
  margin-top: 6px;
  font-size: 11.5px;
}
.incident-detail {
  min-height: 200px;
}
.meta-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-bottom: 12px;
}
.meta-text {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.desc {
  margin-bottom: 12px;
}
.summary-alert {
  margin-bottom: 12px;
}
.prewrap {
  line-height: 1.6;
  word-break: break-word;
  white-space: pre-wrap;
}
.verdict-row {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  align-items: center;
  margin: 4px 0 14px;
}
.verdict-label {
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.section-block {
  margin-top: 14px;
}
.section-title {
  margin-bottom: 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.action-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.mono {
  font-family: "JetBrains Mono", Consolas, monospace;
  font-size: 12px;
}
</style>
