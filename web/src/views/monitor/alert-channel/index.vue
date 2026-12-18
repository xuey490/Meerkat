<template>
  <div class="monitor-page">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>通知渠道</span>
          <span class="header-hint">
            面板通知始终保留（告警中心可见可查）；外部渠道按规则绑定，未绑定外部渠道时只落面板记录。
          </span>
          <div class="header-actions">
            <el-button size="small" @click="openNotifications">发送记录</el-button>
            <el-button
              v-hasPerm="'monitor:alert:channel:update'"
              type="primary"
              size="small"
              @click="openCreate"
            >
              新建渠道
            </el-button>
          </div>
        </div>
      </template>

      <el-table v-loading="loading" :data="channels" stripe>
        <el-table-column prop="name" label="名称" min-width="160" />
        <el-table-column label="类型" width="120">
          <template #default="{ row }">
            <el-tag size="small" :type="typeTag(row.type)">{{ row.typeLabel }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="配置摘要" min-width="320" show-overflow-tooltip>
          <template #default="{ row }">
            <span v-if="!isConfigurable(row.type)" class="dim">无需配置</span>
            <span v-else class="config-text">{{ configSummary(row as AlertChannel) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="启用" width="90">
          <template #default="{ row }">
            <el-switch
              v-hasPerm="'monitor:alert:channel:update'"
              :model-value="row.enabled"
              @update:model-value="(value) => toggleEnabled(row as AlertChannel, Boolean(value))"
            />
          </template>
        </el-table-column>
        <el-table-column label="更新时间" width="170">
          <template #default="{ row }">{{ row.updatedAt || "-" }}</template>
        </el-table-column>
        <el-table-column label="操作" width="230" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="isConfigurable(row.type)"
              v-hasPerm="'monitor:alert:channel:test'"
              link
              type="primary"
              size="small"
              :loading="testingId === row.id"
              @click="handleTest(row as AlertChannel)"
            >
              测试
            </el-button>
            <el-button
              v-hasPerm="'monitor:alert:channel:update'"
              link
              type="primary"
              size="small"
              @click="openEdit(row as AlertChannel)"
            >
              编辑
            </el-button>
            <el-button
              v-if="row.type !== 'panel'"
              v-hasPerm="'monitor:alert:channel:update'"
              link
              type="danger"
              size="small"
              @click="handleDelete(row as AlertChannel)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <!-- 渠道编辑弹窗：表单字段完全由后端下发，新增渠道类型不需要改前端 -->
    <el-dialog
      v-model="dialogVisible"
      :title="editing ? '编辑渠道' : '新建渠道'"
      width="560px"
      destroy-on-close
    >
      <el-form ref="formRef" :model="form" :rules="formRules" label-width="120px">
        <el-form-item label="渠道类型" prop="type">
          <el-select
            v-model="form.type"
            :disabled="editing"
            class="full"
            @change="handleTypeChange"
          >
            <el-option
              v-for="item in typeOptions"
              :key="item.type"
              :label="item.label"
              :value="item.type"
            />
          </el-select>
          <div v-if="currentType" class="field-help">{{ currentType.description }}</div>
        </el-form-item>
        <el-form-item label="渠道名称" prop="name">
          <el-input v-model="form.name" placeholder="如：运维值班群" maxlength="128" />
        </el-form-item>

        <el-form-item
          v-for="field in currentType?.fields ?? []"
          :key="field.key"
          :label="field.label"
          :required="field.required"
        >
          <el-switch v-if="field.type === 'switch'" v-model="form.config[field.key] as boolean" />
          <el-input-number
            v-else-if="field.type === 'number'"
            v-model="form.config[field.key] as number"
            :min="1"
            :max="65535"
            controls-position="right"
          />
          <el-input
            v-else-if="field.type === 'list'"
            :model-value="listText(field.key)"
            :placeholder="field.placeholder"
            @update:model-value="(value) => setList(field.key, String(value))"
          />
          <el-input
            v-else
            v-model="form.config[field.key] as string"
            :type="field.type === 'password' ? 'password' : 'text'"
            :placeholder="field.placeholder"
            :show-password="field.type === 'password'"
          />
          <div v-if="field.help" class="field-help">{{ field.help }}</div>
        </el-form-item>

        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="handleSubmit">保存</el-button>
      </template>
    </el-dialog>

    <!-- 发送记录：排障入口，回答「为什么没收到通知」 -->
    <el-drawer v-model="notifyVisible" title="通知发送记录" size="60%">
      <el-table v-loading="notifyLoading" :data="notifications" stripe>
        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column label="渠道" width="110">
          <template #default="{ row }">{{ channelTypeLabel(row.channelType) }}</template>
        </el-table-column>
        <el-table-column label="事件" width="100">
          <template #default="{ row }">{{ eventLabel(row.event) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="statusTag(row.status)">
              {{ statusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="alertId" label="告警 ID" width="100" />
        <el-table-column
          prop="errorMessage"
          label="失败原因"
          min-width="260"
          show-overflow-tooltip
        />
        <el-table-column label="时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
        </el-table-column>
      </el-table>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from "element-plus";

import MonitorAPI, {
  type AlertChannel,
  type AlertChannelPayload,
  type AlertChannelType,
  type AlertNotification,
} from "@/api/monitor";
import { formatDateTime } from "@/utils/format";

defineOptions({ name: "MonitorAlertChannel" });

const loading = ref(false);
const submitting = ref(false);
const testingId = ref(0);
const channels = ref<AlertChannel[]>([]);
const typeOptions = ref<AlertChannelType[]>([]);

const dialogVisible = ref(false);
const editing = ref(false);
const editingId = ref(0);
const formRef = ref<FormInstance>();

/** form 渠道编辑态；config 用 Record 承载后端下发的动态字段。 */
const form = reactive<AlertChannelPayload>({
  name: "",
  type: "email",
  config: {},
  enabled: true,
});

const formRules: FormRules = {
  type: [{ required: true, message: "请选择渠道类型", trigger: "change" }],
  name: [{ required: true, message: "请填写渠道名称", trigger: "blur" }],
};

/** currentType 当前选中的渠道类型定义（决定表单字段）。 */
const currentType = computed(() => typeOptions.value.find((item) => item.type === form.type));

/** isConfigurable 判断渠道是否需要配置（面板渠道不需要）。 */
function isConfigurable(type: string): boolean {
  return typeOptions.value.find((item) => item.type === type)?.configurable ?? false;
}

/** typeTag 返回渠道类型的标签样式。 */
function typeTag(type: string): "success" | "info" | "warning" | "primary" | "danger" {
  switch (type) {
    case "panel":
      return "info";
    case "email":
      return "primary";
    case "wecom":
      return "success";
    case "dingtalk":
      return "warning";
    case "feishu":
      return "danger";
    default:
      return "info";
  }
}

/** configSummary 生成配置摘要：密码/密钥已由后端脱敏，可安全展示。 */
function configSummary(row: AlertChannel): string {
  const entries = Object.entries(row.config ?? {});
  if (entries.length === 0) return "-";
  return entries
    .map(([key, value]) => {
      const text = Array.isArray(value) ? value.join(", ") : String(value ?? "");
      return `${key}=${text}`;
    })
    .join("  ");
}

/** listText 把数组配置渲染成逗号分隔文本（收件人这类字段）。 */
function listText(key: string): string {
  const value = form.config[key];
  if (Array.isArray(value)) return value.join(",");
  return value === undefined || value === null ? "" : String(value);
}

/** setList 把逗号分隔文本写回数组配置。 */
function setList(key: string, value: string): void {
  form.config[key] = value
    .split(/[,，\n]/)
    .map((item) => item.trim())
    .filter((item) => item !== "");
}

/** loadBase 加载渠道类型定义与渠道列表。 */
async function loadBase(): Promise<void> {
  loading.value = true;
  try {
    const [types, list] = await Promise.all([
      MonitorAPI.getAlertChannelTypes(),
      MonitorAPI.getAlertChannels(),
    ]);
    typeOptions.value = types;
    channels.value = list;
  } finally {
    loading.value = false;
  }
}

/** handleTypeChange 切换类型时按新类型的默认值重置配置，避免上一个类型的字段残留。 */
function handleTypeChange(): void {
  const config: Record<string, unknown> = {};
  for (const field of currentType.value?.fields ?? []) {
    if (field.default !== undefined) config[field.key] = field.default;
    else if (field.type === "switch") config[field.key] = false;
    else if (field.type === "list") config[field.key] = [];
    else config[field.key] = "";
  }
  form.config = config;
}

/** openCreate 打开新建弹窗。 */
function openCreate(): void {
  editing.value = false;
  editingId.value = 0;
  form.name = "";
  form.type = "email";
  form.enabled = true;
  handleTypeChange();
  dialogVisible.value = true;
}

/** openEdit 打开编辑弹窗：配置回填后端脱敏值，密码留空即不修改。 */
function openEdit(row: AlertChannel): void {
  editing.value = true;
  editingId.value = row.id;
  form.name = row.name;
  form.type = row.type;
  form.enabled = row.enabled;
  form.config = { ...(row.config ?? {}) };
  dialogVisible.value = true;
}

/** handleSubmit 保存渠道。 */
async function handleSubmit(): Promise<void> {
  if (!formRef.value) return;
  const valid = await formRef.value.validate().catch(() => false);
  if (!valid) return;
  submitting.value = true;
  try {
    if (editing.value) {
      await MonitorAPI.updateAlertChannel(editingId.value, { ...form });
      ElMessage.success("渠道已更新");
    } else {
      await MonitorAPI.createAlertChannel({ ...form });
      ElMessage.success("渠道已创建");
    }
    dialogVisible.value = false;
    await loadBase();
  } finally {
    submitting.value = false;
  }
}

/** toggleEnabled 直接启停渠道（列表开关）。 */
async function toggleEnabled(row: AlertChannel, enabled: boolean): Promise<void> {
  await MonitorAPI.updateAlertChannel(row.id, {
    name: row.name,
    type: row.type,
    // 只提交 enabled，其余字段不传：config 里的密码是脱敏值，
    // 原样回传会被后端识别为掩码而沿用旧值，但 enabled 单独提交更不容易出错。
    config: row.config,
    enabled,
  });
  row.enabled = enabled;
  ElMessage.success(enabled ? "渠道已启用" : "渠道已停用");
}

/** handleTest 向渠道发送一条测试消息。 */
async function handleTest(row: AlertChannel): Promise<void> {
  testingId.value = row.id;
  try {
    await MonitorAPI.testAlertChannel(row.id);
    ElMessage.success(`测试消息已发送到「${row.name}」，请到对应群/邮箱确认`);
  } finally {
    testingId.value = 0;
  }
}

/** handleDelete 删除渠道。 */
async function handleDelete(row: AlertChannel): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确认删除渠道「${row.name}」吗？绑定到该渠道的规则将回落到只发面板通知。`,
      "删除渠道",
      { type: "warning", confirmButtonText: "删除", cancelButtonText: "取消" }
    );
  } catch {
    return;
  }
  await MonitorAPI.deleteAlertChannel(row.id);
  ElMessage.success("渠道已删除");
  await loadBase();
}

// --- 发送记录 ---

const notifyVisible = ref(false);
const notifyLoading = ref(false);
const notifications = ref<AlertNotification[]>([]);

/** openNotifications 打开发送记录抽屉。 */
async function openNotifications(): Promise<void> {
  notifyVisible.value = true;
  notifyLoading.value = true;
  try {
    notifications.value = await MonitorAPI.getAlertNotifications({ limit: 200 });
  } finally {
    notifyLoading.value = false;
  }
}

/** channelTypeLabel 渠道类型中文名。 */
function channelTypeLabel(type: string): string {
  return typeOptions.value.find((item) => item.type === type)?.label ?? type;
}

/** eventLabel 事件中文名。 */
function eventLabel(event: string): string {
  switch (event) {
    case "fired":
      return "触发";
    case "upgraded":
      return "升级";
    case "recovered":
      return "恢复";
    default:
      return event || "-";
  }
}

/** statusLabel 状态中文名。 */
function statusLabel(status: string): string {
  switch (status) {
    case "sent":
      return "已送达";
    case "failed":
      return "失败";
    case "skipped":
      return "已跳过";
    default:
      return status || "-";
  }
}

/** statusTag 状态标签样式。 */
function statusTag(status: string): "success" | "danger" | "info" {
  switch (status) {
    case "sent":
      return "success";
    case "failed":
      return "danger";
    default:
      return "info";
  }
}

// formatDateTime 已收编至 @/utils/format（P2-3），模板中直接使用导入的实现。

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
.header-actions {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
.config-text {
  font-family: var(--el-font-family-mono, monospace);
  font-size: 12px;
}
.dim {
  color: var(--el-text-color-secondary);
}
.field-help {
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}
.full {
  width: 100%;
}
</style>
