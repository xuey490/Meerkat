<template>
  <div class="flex flex-col gap-4 p-5">
    <!-- 对外 MCP 端点 -->
    <el-card shadow="never" class="mcp-card">
      <template #header>
        <div class="flex items-center justify-between">
          <span>对外 MCP 端点</span>
          <el-switch
            :model-value="config.enabled"
            :loading="saving"
            :disabled="!hasPerm('ai:mcp:manage')"
            @change="
              (val: string | number | boolean) => saveConfig(val === true, config.allowHighRisk)
            "
          />
        </div>
      </template>

      <el-form label-width="140px" class="endpoint-form">
        <el-form-item label="端点地址">
          <span class="font-mono">{{ config.endpoint || "/mcp" }}</span>
          <div class="form-tip w-full">
            外部客户端以 Streamable HTTP 方式接入，令牌通过 Authorization 头携带。
          </div>
        </el-form-item>
        <el-form-item label="访问令牌">
          <div class="flex w-full flex-y-center gap-2">
            <el-input
              :model-value="config.token"
              readonly
              show-password
              class="token-input"
              placeholder="暂无令牌"
            />
            <el-button :disabled="!config.token" @click="copyToken">复制</el-button>
            <el-button
              v-hasPerm="'ai:mcp:manage'"
              type="warning"
              plain
              :loading="saving"
              @click="regenerateToken"
            >
              重置令牌
            </el-button>
          </div>
          <div class="form-tip w-full">重置后旧令牌立即失效，需要更新所有外部客户端的配置。</div>
        </el-form-item>
        <el-form-item label="允许高危工具">
          <el-switch
            :model-value="config.allowHighRisk"
            :disabled="!hasPerm('ai:mcp:manage')"
            @change="(val: string | number | boolean) => saveConfig(config.enabled, val === true)"
          />
          <el-alert
            class="ml-3 flex-1"
            type="warning"
            :closable="false"
            show-icon
            title="外部客户端无法弹审批框，开启后非只读工具将不经确认执行"
          />
        </el-form-item>
        <el-form-item label="客户端配置示例">
          <el-input
            :model-value="curlExample"
            type="textarea"
            :rows="8"
            readonly
            class="font-mono"
          />
          <div class="form-tip w-full">
            把 JSON 粘贴到外部 MCP 客户端（如 Claude Desktop / Cursor）的 mcpServers 配置里。
          </div>
        </el-form-item>
      </el-form>
    </el-card>

    <!-- 外部 MCP 服务 -->
    <el-card shadow="never" class="mcp-card">
      <template #header>
        <div class="flex items-center justify-between">
          <span>外部 MCP 服务</span>
          <div class="flex gap-2">
            <el-button size="small" :loading="statusLoading" @click="showStatus">状态</el-button>
            <el-button
              v-hasPerm="'ai:mcp:manage'"
              type="primary"
              size="small"
              @click="openDialog()"
            >
              新增服务
            </el-button>
          </div>
        </div>
      </template>

      <div v-if="!servers.length" class="py-6 text-center text-[var(--el-text-color-secondary)]">
        还没有外部 MCP 服务，添加后它的工具会以 mcp__服务名__工具名 注册进助手。
      </div>

      <el-table v-else v-loading="loading" :data="servers" stripe>
        <el-table-column prop="name" label="名称" min-width="140" show-overflow-tooltip />
        <el-table-column prop="url" label="端点 URL" min-width="240" show-overflow-tooltip />
        <el-table-column label="启用" width="90">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" size="small">
              {{ row.enabled ? "启用" : "停用" }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="timeoutSeconds" label="超时（秒）" width="100" />
        <el-table-column label="请求头" width="90">
          <template #default="{ row }">
            <span v-if="(row as McpServer).hasHeaders">已配置</span>
            <span v-else class="text-[var(--el-text-color-secondary)]">—</span>
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="备注" min-width="160" show-overflow-tooltip />
        <el-table-column label="操作" fixed="right" width="140">
          <template #default="{ row }">
            <el-button
              v-hasPerm="'ai:mcp:manage'"
              type="primary"
              size="small"
              link
              @click="openDialog(row as McpServer)"
            >
              编辑
            </el-button>
            <el-button
              v-hasPerm="'ai:mcp:manage'"
              type="danger"
              size="small"
              link
              @click="handleDelete(row as McpServer)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <!-- 连接状态 -->
    <el-dialog v-model="statusVisible" title="外部 MCP 连接状态" width="720px">
      <el-table v-if="statuses.length" :data="statuses" stripe size="small">
        <el-table-column prop="name" label="名称" min-width="120" show-overflow-tooltip />
        <el-table-column label="连接" width="90">
          <template #default="{ row }">
            <el-tag :type="row.connected ? 'success' : 'danger'" size="small">
              {{ row.connected ? "已连接" : "失败" }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="toolCount" label="工具数" width="80" />
        <el-table-column label="工具列表" min-width="200">
          <template #default="{ row }">
            <el-tooltip
              v-if="row.tools.length"
              :content="row.tools.join('、')"
              placement="top"
              :show-after="200"
            >
              <span class="truncate">{{ row.tools.join("、") }}</span>
            </el-tooltip>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="错误" min-width="160">
          <template #default="{ row }">
            <span v-if="row.error" class="text-[var(--el-color-danger)]">{{ row.error }}</span>
            <span v-else>—</span>
          </template>
        </el-table-column>
      </el-table>
      <div v-else v-loading="statusLoading" class="h-24" />
    </el-dialog>

    <!-- 新增/编辑服务 -->
    <el-dialog
      v-model="dialogVisible"
      :title="isEdit ? '编辑外部 MCP 服务' : '新增外部 MCP 服务'"
      width="620px"
      destroy-on-close
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="110px">
        <el-form-item label="名称" prop="name">
          <el-input v-model="form.name" placeholder="服务显示名，工具将注册为 mcp__名称__工具" />
        </el-form-item>
        <el-form-item label="端点 URL" prop="url">
          <el-input v-model="form.url" placeholder="https://example.com/mcp" />
        </el-form-item>
        <el-form-item label="自定义请求头" prop="headersJson">
          <el-input
            v-model="form.headersJson"
            type="textarea"
            :rows="3"
            :placeholder="headersPlaceholder"
          />
          <div class="form-tip w-full">
            需要鉴权时在此携带请求头；服务端加密落库，明文不再回显。
          </div>
        </el-form-item>
        <el-form-item label="超时（秒）" prop="timeoutSeconds">
          <el-input-number
            v-model="form.timeoutSeconds"
            :min="1"
            :max="300"
            controls-position="right"
          />
          <div class="form-tip w-full">单次工具调用超时，0 或留空按 30 秒处理。</div>
        </el-form-item>
        <el-form-item label="启用" prop="enabled">
          <el-switch v-model="form.enabled" />
        </el-form-item>
        <el-form-item label="备注" prop="remark">
          <el-input v-model="form.remark" type="textarea" :rows="2" placeholder="选填" />
        </el-form-item>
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
import AiAPI from "@/api/ai";
import type { McpConnStatus, McpServer, McpServerConfig } from "@/api/ai";
import { hasPerm } from "@/utils/auth";

defineOptions({ name: "AiMcp" });

const loading = ref(false);
const servers = ref<McpServer[]>([]);
const saving = ref(false);
const submitting = ref(false);

// ---------------- 对外端点 ----------------
const config = reactive<McpServerConfig>({
  enabled: false,
  token: "",
  allowHighRisk: false,
  endpoint: "/mcp",
});

/** curlExample 客户端接入配置示例（含当前域名与令牌）。 */
const curlExample = computed(() => {
  const origin = window.location.origin;
  return JSON.stringify(
    {
      mcpServers: {
        meerkat: {
          type: "http",
          url: `${origin}${config.endpoint || "/mcp"}`,
          headers: { Authorization: `Bearer ${config.token || "<令牌>"}` },
        },
      },
    },
    null,
    2
  );
});

async function loadConfig() {
  const cfg = await AiAPI.getMcpServerConfig();
  config.enabled = cfg.enabled;
  config.token = cfg.token;
  config.allowHighRisk = cfg.allowHighRisk;
  config.endpoint = cfg.endpoint || "/mcp";
}

async function saveConfig(enabled: boolean, allowHighRisk: boolean) {
  saving.value = true;
  try {
    const cfg = await AiAPI.updateMcpServerConfig({
      enabled,
      allowHighRisk,
      regenerateToken: false,
    });
    config.enabled = cfg.enabled;
    config.token = cfg.token;
    config.allowHighRisk = cfg.allowHighRisk;
    ElMessage.success("已保存");
  } finally {
    saving.value = false;
  }
}

async function copyToken() {
  try {
    await navigator.clipboard.writeText(config.token);
    ElMessage.success("令牌已复制");
  } catch {
    ElMessage.error("复制失败，请手动选择复制");
  }
}

async function regenerateToken() {
  await ElMessageBox.confirm(
    "重置后旧令牌立即失效，所有外部客户端都需要更新配置，确定重置？",
    "重置令牌",
    {
      confirmButtonText: "重置",
      cancelButtonText: "取消",
      type: "warning",
    }
  );
  saving.value = true;
  try {
    const cfg = await AiAPI.updateMcpServerConfig({
      enabled: config.enabled,
      allowHighRisk: config.allowHighRisk,
      regenerateToken: true,
    });
    config.token = cfg.token;
    ElMessage.success("已重置令牌");
  } finally {
    saving.value = false;
  }
}

// ---------------- 外部服务列表 ----------------
async function fetchServers() {
  loading.value = true;
  try {
    const { list } = await AiAPI.listMcpServers();
    servers.value = list ?? [];
  } finally {
    loading.value = false;
  }
}

const statusVisible = ref(false);
const statusLoading = ref(false);
const statuses = ref<McpConnStatus[]>([]);

async function showStatus() {
  statusVisible.value = true;
  statusLoading.value = true;
  try {
    const { list } = await AiAPI.getMcpStatuses();
    statuses.value = list ?? [];
  } finally {
    statusLoading.value = false;
  }
}

// ---------------- 新增/编辑弹窗 ----------------
const dialogVisible = ref(false);
const isEdit = ref(false);
const editingId = ref<number>();
const formRef = ref<FormInstance>();

const form = reactive({
  name: "",
  url: "",
  headersJson: "",
  timeoutSeconds: 30,
  enabled: true,
  remark: "",
});

/** editingHasHeaders 编辑中的服务是否已配置请求头（决定占位文案；明文不回显）。 */
const editingHasHeaders = ref(false);

/** headersPlaceholder 请求头输入框的占位文案（按是否已配置区分）。 */
const headersPlaceholder = computed(() =>
  editingHasHeaders.value
    ? "已配置（加密保存）。留空保持不变，输入新值则整体替换"
    : `可选，JSON 数组，如 [{"name":"Authorization","value":"Bearer x"}]`
);

const rules: FormRules = {
  name: [{ required: true, message: "请输入名称", trigger: "blur" }],
  url: [
    { required: true, message: "请输入端点 URL", trigger: "blur" },
    {
      validator: (_rule, value: string, callback) => {
        if (value && !/^https?:\/\//.test(value.trim())) {
          callback(new Error("URL 需以 http(s):// 开头"));
          return;
        }
        callback();
      },
      trigger: "blur",
    },
  ],
  headersJson: [
    {
      validator: (_rule, value: string, callback) => {
        const text = (value ?? "").trim();
        if (!text) {
          callback();
          return;
        }
        try {
          JSON.parse(text);
          callback();
        } catch {
          callback(new Error("必须是合法的 JSON"));
        }
      },
      trigger: "blur",
    },
  ],
};

function openDialog(row?: McpServer) {
  isEdit.value = !!row;
  editingId.value = row?.id;
  editingHasHeaders.value = !!row?.hasHeaders;
  form.name = row?.name ?? "";
  form.url = row?.url ?? "";
  // 请求头密文不回显：编辑时留空表示保持不变，输入新值才整体替换。
  form.headersJson = "";
  form.timeoutSeconds = row?.timeoutSeconds ?? 30;
  form.enabled = row?.enabled ?? true;
  form.remark = row?.remark ?? "";
  dialogVisible.value = true;
}

async function submitForm() {
  await formRef.value?.validate();
  submitting.value = true;
  try {
    const headersJson = form.headersJson.trim();
    const payload: McpServer = {
      name: form.name.trim(),
      url: form.url.trim(),
      // 编辑时留空表示保持现有请求头；新增时空串表示不配置。
      headersJson: form.headersJson.trim(),
      timeoutSeconds: form.timeoutSeconds,
      enabled: form.enabled,
      remark: form.remark.trim(),
    };
    if (isEdit.value && editingId.value) {
      await AiAPI.updateMcpServer(editingId.value, payload);
      ElMessage.success("已保存");
    } else {
      await AiAPI.createMcpServer(payload);
      ElMessage.success("已添加，正在连接该服务");
    }
    dialogVisible.value = false;
    await fetchServers();
  } finally {
    submitting.value = false;
  }
}

async function handleDelete(row: McpServer) {
  await ElMessageBox.confirm(
    `删除「${row.name}」后其注册的远程工具将一并下线，确定？`,
    "删除服务",
    {
      confirmButtonText: "删除",
      cancelButtonText: "取消",
      type: "warning",
    }
  );
  await AiAPI.deleteMcpServer(row.id as number);
  ElMessage.success("已删除");
  await fetchServers();
}

onMounted(async () => {
  await Promise.all([loadConfig(), fetchServers()]);
});
</script>

<style scoped>
.mcp-card :deep(.el-card__body) {
  padding-top: 16px;
}

.endpoint-form .form-tip {
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.token-input {
  max-width: 460px;
  font-family: monospace;
}
</style>
