<template>
  <div class="ai-page">
    <!-- 服务商 -->
    <el-card shadow="never" class="ai-card">
      <template #header>
        <div class="card-header">
          <span>服务商</span>
          <el-button
            v-hasPerm="'ai:provider:create'"
            type="primary"
            size="small"
            @click="openDialog()"
          >
            添加服务商
          </el-button>
        </div>
      </template>

      <div v-if="!providers.length" class="empty-tip">还没有服务商，添加一个即可使用助手。</div>

      <el-table
        v-else
        v-loading="loading"
        :data="providers"
        stripe
        row-key="id"
        :expand-row-keys="expandedKeys"
        @expand-change="onExpandChange"
      >
        <el-table-column type="expand">
          <template #default="{ row }">
            <div class="model-block">
              <div class="model-toolbar">
                <div class="model-meta">
                  <span class="model-title">模型（{{ row.name }}）</span>
                  <span class="model-summary">
                    共 {{ (modelsByProvider[row.id] ?? []).length }} 个模型
                    <template v-if="row.modelsRefreshedAt">
                      ，上次刷新于 {{ formatTime(row.modelsRefreshedAt) }}
                    </template>
                    <template v-else-if="row.hasKey">，尚未刷新</template>
                  </span>
                </div>
                <template v-if="row.hasKey">
                  <el-input
                    v-model="modelSearch"
                    size="small"
                    placeholder="搜索模型"
                    clearable
                    style="width: 180px"
                  />
                  <el-button
                    v-hasPerm="'ai:provider:test'"
                    size="small"
                    :loading="refreshingId === row.id"
                    @click="refreshModels(row as AiProvider)"
                  >
                    刷新模型
                  </el-button>
                  <el-input
                    v-model="manualModelName"
                    size="small"
                    placeholder="手动添加模型 ID"
                    style="width: 200px"
                    @keyup.enter="addManualModel(row as AiProvider)"
                  />
                  <el-button
                    v-hasPerm="'ai:provider:update'"
                    size="small"
                    @click="addManualModel(row as AiProvider)"
                  >
                    添加
                  </el-button>
                </template>
                <span v-else class="model-tip">配置 API Key 后即可自动读取该服务商的模型。</span>
              </div>
              <div v-if="row.hasKey && refreshingId === row.id" class="model-tip fetching-tip">
                正在从服务商读取模型列表…
              </div>
              <el-table
                v-if="filteredModels(row.id).length"
                :data="filteredModels(row.id)"
                size="small"
                stripe
              >
                <el-table-column
                  prop="name"
                  label="模型 ID"
                  min-width="240"
                  show-overflow-tooltip
                />
                <el-table-column
                  prop="displayName"
                  label="展示名"
                  min-width="160"
                  show-overflow-tooltip
                />
                <el-table-column label="启用" width="80">
                  <template #default="{ row: model }">
                    <el-switch
                      :model-value="model.enabled"
                      :disabled="!hasPerm('ai:provider:update')"
                      @change="
                        (val: string | number | boolean) =>
                          toggleModel(row as AiProvider, model as AiModel, val === true)
                      "
                    />
                  </template>
                </el-table-column>
                <el-table-column label="默认" width="110">
                  <template #default="{ row: model }">
                    <el-tag v-if="isDefaultModel(row.id, model.name)" size="small" type="success">
                      默认模型
                    </el-tag>
                    <el-button
                      v-else
                      size="small"
                      link
                      type="primary"
                      @click="setDefault(row as AiProvider, model as AiModel)"
                    >
                      设为默认
                    </el-button>
                  </template>
                </el-table-column>
                <el-table-column label="来源" width="80">
                  <template #default="{ row: model }">
                    <el-tag v-if="model.manual" size="small" type="info">手动</el-tag>
                    <span v-else>目录</span>
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="90">
                  <template #default="{ row: model }">
                    <el-button
                      v-if="model.manual"
                      v-hasPerm="'ai:provider:update'"
                      size="small"
                      link
                      type="danger"
                      @click="deleteModel(row as AiProvider, model as AiModel)"
                    >
                      删除
                    </el-button>
                  </template>
                </el-table-column>
              </el-table>
              <div v-else-if="row.hasKey && modelSearch.trim()" class="model-tip">
                没有匹配「{{ modelSearch.trim() }}」的模型。
              </div>
              <div v-else-if="row.hasKey" class="model-tip">
                还没有模型：点「刷新模型」从服务商拉取目录（保存密钥后也会自动读取），或手动添加模型
                ID。
              </div>
              <div v-else class="model-tip">配置 API Key 后即可自动读取该服务商的模型。</div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="服务商" min-width="200">
          <template #default="{ row }">
            <div class="provider-name">
              <span class="brand-badge" :style="{ backgroundColor: presetColorOf(row) }">
                {{ row.name.slice(0, 1).toUpperCase() }}
              </span>
              <span>{{ row.name }}</span>
              <el-tag size="small" :type="row.kind === 'anthropic' ? 'warning' : 'primary'">
                {{ row.kind === "anthropic" ? "Anthropic" : "OpenAI 兼容" }}
              </el-tag>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="baseUrl" label="Base URL" min-width="260" show-overflow-tooltip />
        <el-table-column label="API Key" width="110">
          <template #default="{ row }">
            <el-tag v-if="row.hasKey" size="small" type="success">已配置</el-tag>
            <el-tag v-else size="small" type="danger">未配置</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="模型" width="90">
          <template #default="{ row }">
            {{ modelsByProvider[row.id]?.length ?? 0 }}
          </template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-switch
              :model-value="row.enabled"
              :disabled="!hasPerm('ai:provider:update')"
              @change="
                (val: string | number | boolean) => toggleProvider(row as AiProvider, val === true)
              "
            />
          </template>
        </el-table-column>
        <el-table-column label="操作" fixed="right" width="190">
          <template #default="{ row }">
            <el-button
              v-hasPerm="'ai:provider:test'"
              type="primary"
              size="small"
              link
              :loading="testingId === row.id"
              @click="testProvider(row as AiProvider)"
            >
              测试
            </el-button>
            <el-button
              v-hasPerm="'ai:provider:update'"
              type="primary"
              size="small"
              link
              @click="openDialog(row as AiProvider)"
            >
              编辑
            </el-button>
            <el-button
              v-hasPerm="'ai:provider:delete'"
              type="danger"
              size="small"
              link
              @click="handleDelete(row as AiProvider)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <!-- 助手行为 -->
    <el-card shadow="never" class="ai-card">
      <template #header>
        <div class="card-header">
          <span>助手行为</span>
          <el-button
            v-hasPerm="'ai:settings:update'"
            type="primary"
            size="small"
            :loading="savingSettings"
            @click="saveSettings"
          >
            保存设置
          </el-button>
        </div>
      </template>

      <el-form label-width="180px" class="settings-form">
        <el-form-item label="默认服务商 / 模型">
          <div class="default-picker">
            <el-select
              v-model="settingsForm.defaultProvider"
              placeholder="选择服务商"
              style="width: 220px"
              @change="onDefaultProviderChange"
            >
              <el-option
                v-for="p in enabledProviders"
                :key="p.id"
                :label="p.name"
                :value="String(p.id)"
              />
            </el-select>
            <el-select
              v-model="settingsForm.defaultModel"
              placeholder="选择模型"
              style="width: 260px"
            >
              <el-option
                v-for="m in defaultProviderModels"
                :key="m.name"
                :label="m.displayName || m.name"
                :value="m.name"
              />
            </el-select>
          </div>
          <div v-if="!enabledProviders.length" class="model-tip">
            还没有启用的服务商：先添加并启用一个服务商。
          </div>
        </el-form-item>
        <el-form-item label="无需确认直接执行">
          <el-radio-group v-model="settingsForm.autoUpTo" @change="onAutoUpToChange">
            <el-radio-button value="low">低</el-radio-button>
            <el-radio-button value="medium">中</el-radio-button>
            <el-radio-button value="high">高</el-radio-button>
            <el-radio-button value="god">上帝模式</el-radio-button>
          </el-radio-group>
          <div v-if="settingsForm.autoUpTo === 'god'" class="form-tip form-tip--danger">
            上帝模式：AI 助手执行命令不再弹出人工确认（含人工设为「需确认」的工具与外部 MCP 工具）；
            极高危（Critical）命令、L3 安全护栏与平台高危命令拦截仍然生效，禁用的工具仍不可用。
            仅对交互式 AI 助手生效，定时巡检仍按无人值守策略拒绝需确认操作。
          </div>
          <div v-else class="form-tip">
            不超过此风险等级的命令自动执行；更高风险会弹出审批确认，极高危（Critical）命令始终拦截。
          </div>
        </el-form-item>
        <el-form-item label="最大步数">
          <el-input-number
            v-model="maxStepsNumber"
            :min="1"
            :max="100"
            controls-position="right"
            style="width: 120px"
          />
          <div class="form-tip">回答一个问题时代理最多可调用工具的次数（1-100）。</div>
        </el-form-item>
        <el-form-item label="终端上下文">
          <el-radio-group v-model="settingsForm.contextLines">
            <el-radio-button v-for="opt in [0, 30, 60, 120]" :key="opt" :value="String(opt)">
              {{ opt === 0 ? "关闭" : opt }}
            </el-radio-button>
          </el-radio-group>
          <div class="form-tip">在问答模式下，随问题发送的终端可见行数。</div>
        </el-form-item>
        <el-form-item label="隐藏敏感信息">
          <el-switch v-model="redactOn" />
          <div class="form-tip">发送给模型前，遮蔽密码、密钥和令牌。</div>
        </el-form-item>
        <el-form-item label="保存历史">
          <el-switch v-model="keepHistoryOn" />
          <div class="form-tip">对话保存在平台数据库。</div>
        </el-form-item>
        <el-form-item label="清除历史">
          <el-button v-hasPerm="'ai:settings:update'" type="danger" plain @click="clearHistory">
            清除历史
          </el-button>
          <div class="form-tip">删除所有已保存的助手对话。</div>
        </el-form-item>
      </el-form>
    </el-card>

    <!-- 添加/编辑服务商 -->
    <el-dialog
      v-model="dialogVisible"
      :title="isEdit ? '编辑服务商' : '添加服务商'"
      width="640px"
      destroy-on-close
    >
      <div class="dialog-tip">密钥保存在平台数据库（AES-256-GCM 加密），不随前端下发。</div>
      <el-form ref="formRef" :model="form" :rules="rules" label-width="110px">
        <el-form-item label="服务商" prop="presetLabel">
          <el-select
            v-model="form.presetLabel"
            placeholder="选择服务商"
            style="width: 100%"
            @change="onPresetChange"
          >
            <el-option
              v-for="preset in AI_PRESETS"
              :key="preset.label"
              :label="preset.label"
              :value="preset.label"
            >
              <div class="preset-option">
                <span
                  class="brand-badge brand-badge--sm"
                  :style="{ backgroundColor: preset.color }"
                >
                  {{ preset.label.slice(0, 1).toUpperCase() }}
                </span>
                <span>{{ preset.label }}</span>
              </div>
            </el-option>
          </el-select>
        </el-form-item>
        <el-form-item label="名称" prop="name">
          <el-input v-model="form.name" placeholder="服务商显示名" />
        </el-form-item>
        <el-form-item label="Base URL" prop="baseUrl">
          <el-input v-model="form.baseUrl" placeholder="https://api.example.com/v1" />
        </el-form-item>
        <el-form-item label="API Key" prop="apiKey">
          <el-input
            v-model="form.apiKey"
            type="password"
            show-password
            :placeholder="isEdit && editingHasKey ? '已配置，留空保持不变' : 'sk-...'"
            autocomplete="new-password"
          />
        </el-form-item>
        <el-collapse v-model="advancedOpen" class="advanced-collapse">
          <el-collapse-item title="高级设置" name="advanced">
            <el-form-item v-if="form.kind === 'anthropic'" label="鉴权头">
              <el-radio-group v-model="form.authStyle">
                <el-radio value="">x-api-key（默认）</el-radio>
                <el-radio value="bearer">Authorization: Bearer</el-radio>
              </el-radio-group>
            </el-form-item>
            <el-form-item v-if="form.kind === 'openai'" label="请求协议">
              <el-radio-group v-model="form.apiFormat">
                <el-radio value="">Chat Completions（默认）</el-radio>
                <el-radio value="responses">Responses</el-radio>
              </el-radio-group>
            </el-form-item>
            <el-form-item label="模型列表地址">
              <el-input v-model="form.modelsUrl" placeholder="留空按 Base URL 推导" />
            </el-form-item>
            <el-form-item label="出站代理">
              <el-input
                v-model="form.proxyUrl"
                placeholder="http(s):// 或 socks5://，留空走环境默认"
              />
            </el-form-item>
          </el-collapse-item>
        </el-collapse>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitForm">确定</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import type { FormInstance, FormRules } from "element-plus";
import { useI18n } from "vue-i18n";
import AiAPI from "@/api/ai";
import type { AiModel, AiProvider, AiProviderForm, AiRiskLevel } from "@/api/ai";
import { AI_PRESETS, presetUrl } from "@/constants/ai-presets";
import { hasPerm } from "@/utils/auth";

defineOptions({ name: "AiProvider" });

const { locale } = useI18n();

const loading = ref(false);
const providers = ref<AiProvider[]>([]);
const modelsByProvider = ref<Record<number, AiModel[]>>({});
const testingId = ref<number>();
const refreshingId = ref<number>();
const manualModelName = ref("");
const submitting = ref(false);
/* 展开行控制：保存新服务商后自动展开并轮询模型目录。 */
const expandedKeys = ref<string[]>([]);
const modelSearch = ref("");

/** filteredModels 按搜索词过滤模型目录。 */
function filteredModels(providerId: number): AiModel[] {
  const list = modelsByProvider.value[providerId] ?? [];
  const query = modelSearch.value.trim().toLowerCase();
  if (!query) return list;
  return list.filter(
    (m) =>
      m.name.toLowerCase().includes(query) || (m.displayName ?? "").toLowerCase().includes(query)
  );
}

/** formatTime 把刷新时间渲染为本地短格式。 */
function formatTime(value: string): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString("zh-CN", { hour12: false });
}

/** onExpandChange 记录展开状态（保存新服务商后自动展开用）。 */
function onExpandChange(row: AiProvider, expanded: AiProvider[] | boolean) {
  if (Array.isArray(expanded)) {
    expandedKeys.value = expanded.map((r) => String(r.id));
  } else if (expanded) {
    if (!expandedKeys.value.includes(String(row.id))) expandedKeys.value.push(String(row.id));
  } else {
    expandedKeys.value = expandedKeys.value.filter((k) => k !== String(row.id));
  }
}

// ---------------- 助手设置 ----------------
const settingsForm = reactive({
  defaultProvider: "",
  defaultModel: "",
  autoUpTo: "low" as AiRiskLevel,
  contextLines: "60",
});
const maxStepsNumber = ref(30);
const redactOn = ref(true);
const keepHistoryOn = ref(true);
const savingSettings = ref(false);
/** 上次已确认的风险上限（切换上帝模式时取消确认则回退到该值）。 */
const lastAutoUpTo = ref<AiRiskLevel>("low");

const enabledProviders = computed(() => providers.value.filter((p) => p.enabled));
const defaultProviderModels = computed(() => {
  const id = Number(settingsForm.defaultProvider);
  return (modelsByProvider.value[id] ?? []).filter((m) => m.enabled);
});

function isDefaultModel(providerId: number, modelName: string) {
  return (
    String(providerId) === settingsForm.defaultProvider && modelName === settingsForm.defaultModel
  );
}

async function loadSettings() {
  const values = await AiAPI.getSettings();
  settingsForm.defaultProvider = values["ai.default_provider"] ?? "";
  settingsForm.defaultModel = values["ai.default_model"] ?? "";
  settingsForm.autoUpTo = (values["ai.auto_up_to"] as AiRiskLevel) ?? "low";
  lastAutoUpTo.value = settingsForm.autoUpTo;
  settingsForm.contextLines = values["ai.context_lines"] ?? "60";
  maxStepsNumber.value = Number(values["ai.max_steps"] ?? 30) || 30;
  redactOn.value = values["ai.redact"] !== "off";
  keepHistoryOn.value = values["ai.keep_history"] !== "off";
}

/** onAutoUpToChange 切换到上帝模式前二次确认，取消则回退到上一次取值。 */
async function onAutoUpToChange(value: string | number | boolean | undefined) {
  if (value !== "god") {
    lastAutoUpTo.value = settingsForm.autoUpTo;
    return;
  }
  try {
    await ElMessageBox.confirm(
      "上帝模式会跳过一切人工确认：AI 助手执行命令不再弹出审批卡片（含人工设为「需确认」的工具与外部 MCP 工具）。" +
        "极高危（Critical）命令、L3 安全护栏与平台高危命令拦截仍然生效。确定开启？",
      "开启上帝模式",
      { confirmButtonText: "开启上帝模式", cancelButtonText: "取消", type: "warning" }
    );
    lastAutoUpTo.value = "god";
  } catch {
    settingsForm.autoUpTo = lastAutoUpTo.value;
  }
}

function onDefaultProviderChange() {
  settingsForm.defaultModel = "";
}

async function saveSettings() {
  savingSettings.value = true;
  try {
    await AiAPI.updateSettings({
      "ai.default_provider": settingsForm.defaultProvider,
      "ai.default_model": settingsForm.defaultModel,
      "ai.auto_up_to": settingsForm.autoUpTo,
      "ai.max_steps": String(maxStepsNumber.value),
      "ai.context_lines": settingsForm.contextLines,
      "ai.redact": redactOn.value ? "on" : "off",
      "ai.keep_history": keepHistoryOn.value ? "on" : "off",
    });
    lastAutoUpTo.value = settingsForm.autoUpTo;
    ElMessage.success("设置已保存");
  } finally {
    savingSettings.value = false;
  }
}

async function clearHistory() {
  await ElMessageBox.confirm("将删除所有已保存的助手对话，确定清除？", "清除历史", {
    confirmButtonText: "清除",
    cancelButtonText: "取消",
    type: "warning",
  });
  const { removed } = await AiAPI.clearHistory();
  ElMessage.success(`已清除 ${removed} 条历史`);
}

// ---------------- 服务商列表 ----------------
async function fetchProviders() {
  loading.value = true;
  try {
    const { list } = await AiAPI.listProviders();
    providers.value = list ?? [];
    await Promise.all(providers.value.map((p) => fetchModels(p.id)));
  } finally {
    loading.value = false;
  }
}

async function fetchModels(providerId: number) {
  const { list } = await AiAPI.listModels(providerId);
  modelsByProvider.value = { ...modelsByProvider.value, [providerId]: list ?? [] };
}

async function toggleProvider(row: AiProvider, enabled: boolean) {
  await AiAPI.toggleProvider(row.id, enabled);
  row.enabled = enabled;
  ElMessage.success(enabled ? "已启用" : "已停用");
}

async function testProvider(row: AiProvider) {
  testingId.value = row.id;
  try {
    const result = await AiAPI.testProvider(row.id);
    if (result.ok) {
      ElMessage.success(`连通正常，列到 ${result.models} 个模型（${result.latencyMs}ms）`);
    } else {
      ElMessage.error(`连通失败：${result.error ?? "未知错误"}`);
    }
  } finally {
    testingId.value = undefined;
  }
}

async function handleDelete(row: AiProvider) {
  await ElMessageBox.confirm(
    `删除服务商「${row.name}」将同时删除其模型目录，确定？`,
    "删除服务商",
    {
      confirmButtonText: "删除",
      cancelButtonText: "取消",
      type: "warning",
    }
  );
  await AiAPI.deleteProvider(row.id);
  if (String(row.id) === settingsForm.defaultProvider) {
    settingsForm.defaultProvider = "";
    settingsForm.defaultModel = "";
  }
  ElMessage.success("已删除");
  await fetchProviders();
}

// ---------------- 模型目录 ----------------
async function refreshModels(row: AiProvider) {
  refreshingId.value = row.id;
  try {
    const { count } = await AiAPI.refreshModels(row.id);
    ElMessage.success(`已刷新，共 ${count} 个模型`);
    await fetchModels(row.id);
  } finally {
    refreshingId.value = undefined;
  }
}

/** pollCatalogAfterSave 保存密钥后轮询后台自动拉取的模型目录（拉取是异步的）。 */
function pollCatalogAfterSave(providerId: number) {
  const delays = [1500, 3500, 6000];
  delays.forEach((delay) => {
    window.setTimeout(async () => {
      const provider = providers.value.find((p) => p.id === providerId);
      if (!provider || (modelsByProvider.value[providerId]?.length ?? 0) > 0) return;
      await fetchProviders();
    }, delay);
  });
}

async function addManualModel(row: AiProvider) {
  const name = manualModelName.value.trim();
  if (!name) {
    ElMessage.warning("请输入模型 ID");
    return;
  }
  await AiAPI.addModel(row.id, name);
  manualModelName.value = "";
  ElMessage.success("已添加");
  await fetchModels(row.id);
}

async function toggleModel(row: AiProvider, model: AiModel, enabled: boolean) {
  await AiAPI.updateModel(row.id, model.name, { enabled });
  model.enabled = enabled;
}

async function setDefault(row: AiProvider, model: AiModel) {
  await AiAPI.updateSettings({
    "ai.default_provider": String(row.id),
    "ai.default_model": model.name,
  });
  settingsForm.defaultProvider = String(row.id);
  settingsForm.defaultModel = model.name;
  ElMessage.success(`已设为默认：${row.name} / ${model.name}`);
}

async function deleteModel(row: AiProvider, model: AiModel) {
  await ElMessageBox.confirm(`删除手动模型「${model.name}」？`, "删除模型", { type: "warning" });
  await AiAPI.deleteModel(row.id, model.name);
  if (isDefaultModel(row.id, model.name)) {
    settingsForm.defaultModel = "";
  }
  await fetchModels(row.id);
}

// ---------------- 添加/编辑弹窗 ----------------
const dialogVisible = ref(false);
const isEdit = ref(false);
const editingId = ref<number>();
const editingHasKey = ref(false);
const advancedOpen = ref<string[]>([]);
const formRef = ref<FormInstance>();

const form = reactive({
  presetLabel: "",
  name: "",
  kind: "openai" as AiProviderForm["kind"],
  baseUrl: "",
  modelsUrl: "",
  proxyUrl: "",
  authStyle: "" as AiProviderForm["authStyle"],
  apiFormat: "" as AiProviderForm["apiFormat"],
  apiKey: "",
});

const rules: FormRules = {
  presetLabel: [{ required: true, message: "请选择服务商", trigger: "change" }],
  name: [{ required: true, message: "请输入名称", trigger: "blur" }],
  baseUrl: [
    { required: true, message: "请输入 Base URL", trigger: "blur" },
    {
      validator: (_rule, value: string, callback) => {
        if (value && !/^https?:\/\//.test(value.trim())) {
          callback(new Error("Base URL 需以 http(s):// 开头"));
          return;
        }
        callback();
      },
      trigger: "blur",
    },
  ],
};

function onPresetChange(label: string) {
  const preset = AI_PRESETS.find((p) => p.label === label);
  if (!preset) return;
  form.kind = preset.kind;
  form.baseUrl = presetUrl(preset, locale.value);
  form.authStyle = preset.authStyle ?? "";
  form.apiFormat = preset.apiFormat ?? "";
}

function presetColorOf(row: AiProvider | Record<string, unknown>): string {
  const name = typeof row?.name === "string" ? row.name : "";
  const preset = AI_PRESETS.find((p) => p.label === name);
  return preset?.color ?? "#909399";
}

function openDialog(row?: AiProvider) {
  isEdit.value = !!row;
  editingId.value = row?.id;
  editingHasKey.value = row?.hasKey ?? false;
  advancedOpen.value = [];
  form.presetLabel = "";
  form.name = row?.name ?? "";
  form.kind = row?.kind ?? "openai";
  form.baseUrl = row?.baseUrl ?? "";
  form.modelsUrl = row?.modelsUrl ?? "";
  form.proxyUrl = row?.proxyUrl ?? "";
  form.authStyle = row?.authStyle ?? "";
  form.apiFormat = row?.apiFormat ?? "";
  form.apiKey = "";
  dialogVisible.value = true;
}

async function submitForm() {
  await formRef.value?.validate();
  submitting.value = true;
  try {
    const payload: AiProviderForm = {
      name: form.name.trim(),
      kind: form.kind,
      baseUrl: form.baseUrl.trim(),
      modelsUrl: form.modelsUrl.trim(),
      proxyUrl: form.proxyUrl.trim(),
      authStyle: form.authStyle,
      apiFormat: form.apiFormat,
      enabled: true,
    };
    if (form.apiKey.trim()) {
      payload.apiKey = form.apiKey.trim();
    }
    if (isEdit.value && editingId.value) {
      await AiAPI.updateProvider(editingId.value, payload);
      ElMessage.success("已保存");
      if (form.apiKey.trim()) {
        expandedKeys.value = [String(editingId.value)];
        pollCatalogAfterSave(editingId.value);
      }
    } else {
      const created = await AiAPI.createProvider(payload);
      ElMessage.success("已添加");
      // 新服务商未设默认时自动设为默认，减少一步配置。
      if (created?.id && !settingsForm.defaultProvider) {
        await AiAPI.updateSettings({ "ai.default_provider": String(created.id) });
      }
      if (created?.id) {
        // 保存密钥后服务端会自动拉取模型目录：展开新服务商并轮询结果。
        expandedKeys.value = [String(created.id)];
        pollCatalogAfterSave(created.id);
      }
    }
    dialogVisible.value = false;
    await fetchProviders();
  } finally {
    submitting.value = false;
  }
}

onMounted(async () => {
  await Promise.all([fetchProviders(), loadSettings()]);
});
</script>

<style scoped>
.ai-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 20px;
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
}

.empty-tip {
  padding: 24px 0;
  color: var(--el-text-color-secondary);
  text-align: center;
}

.provider-name {
  display: flex;
  gap: 8px;
  align-items: center;
}

.brand-badge {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  font-size: 13px;
  font-weight: 700;
  color: #fff;
  border-radius: 6px;
}

.brand-badge--sm {
  width: 20px;
  height: 20px;
  font-size: 11px;
}

.preset-option {
  display: flex;
  gap: 8px;
  align-items: center;
}

.model-block {
  padding: 8px 16px 12px 48px;
}

.model-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-bottom: 8px;
}

.model-meta {
  display: flex;
  flex-direction: column;
  min-width: 0;
  margin-right: auto;
}

.model-title {
  font-weight: 600;
}

.model-summary {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.fetching-tip {
  margin-bottom: 8px;
}

.model-tip {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.dialog-tip {
  padding: 8px 12px;
  margin-bottom: 12px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  background: var(--el-fill-color-light);
  border-radius: 6px;
}

.advanced-collapse {
  margin-left: 24px;
  border-top: none;
}

.settings-form .form-tip {
  width: 100%;
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.settings-form .form-tip--danger {
  color: var(--el-color-danger);
}

.default-picker {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
