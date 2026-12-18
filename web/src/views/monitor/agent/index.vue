<template>
  <div class="monitor-page">
    <el-card shadow="never">
      <template #header>服务器列表</template>
      <el-table v-loading="loading" :data="page.list" stripe>
        <el-table-column label="主机名" min-width="170">
          <template #default="{ row }">
            <el-link type="primary" @click="openDetail(row.id)">
              {{ row.hostname || row.id }}
            </el-link>
          </template>
        </el-table-column>
        <el-table-column prop="currentIp" label="IP" />
        <el-table-column prop="osVersion" label="操作系统" />
        <el-table-column prop="agentVersion" label="Agent" />
        <el-table-column prop="telegrafVersion" label="Telegraf" />
        <el-table-column prop="processCount" label="进程数" />
        <el-table-column prop="listeningPortCount" label="端口数" />
        <el-table-column label="状态">
          <template #default="{ row }">
            <el-tag :type="row.onlineState === 'online' ? 'success' : 'danger'">
              {{ row.onlineState }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" fixed="right" width="120">
          <template #default="{ row }">
            <el-dropdown trigger="click">
              <el-button type="primary" size="small" link>
                更多
                <el-icon class="el-icon--right"><arrow-down /></el-icon>
              </el-button>
              <template #dropdown>
                <el-dropdown-menu>
                  <!-- ElDropdownItem 是多根节点组件，v-hasPerm 绑不上，改 v-if -->
                  <el-dropdown-item
                    v-if="hasPerm('monitor:access:manage')"
                    @click="openEndpointDialog(row as MonitorAgent)"
                  >
                    连接信息
                  </el-dropdown-item>
                  <el-dropdown-item
                    v-if="!isWindows(row) && hasPerm('monitor:ssh:connect')"
                    @click="openSsh(row as MonitorAgent)"
                  >
                    SSH
                  </el-dropdown-item>
                  <el-dropdown-item
                    v-if="isWindows(row) && hasPerm('monitor:rdp:connect')"
                    @click="openRemoteDesktop(row as MonitorAgent, 'rdp')"
                  >
                    RDP 远程桌面
                  </el-dropdown-item>
                  <el-dropdown-item
                    v-if="!isWindows(row) && hasPerm('monitor:rdp:connect')"
                    @click="openRemoteDesktop(row as MonitorAgent, 'vnc')"
                  >
                    VNC 远程桌面
                  </el-dropdown-item>
                  <el-dropdown-item
                    v-if="hasPerm('monitor:alert:rule:update')"
                    @click="openAlertRule(row as MonitorAgent)"
                  >
                    告警设置
                  </el-dropdown-item>
                  <el-dropdown-item
                    v-if="hasPerm('monitor:agent:system')"
                    @click="openSystemManage(row as MonitorAgent)"
                  >
                    系统管理
                  </el-dropdown-item>
                  <!-- 破坏性操作放在最后几项，避免与上面的常规入口挨太近被误点 -->
                  <el-dropdown-item
                    v-if="hasPerm('monitor:metrics:clean')"
                    divided
                    @click="handleCleanMetrics(row as MonitorAgent)"
                  >
                    清理数据
                  </el-dropdown-item>
                  <el-dropdown-item
                    v-if="hasPerm('monitor:agent:delete')"
                    style="color: var(--el-color-danger)"
                    @click="handleDeleteAgent(row as MonitorAgent)"
                  >
                    删除服务器
                  </el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="pageNum"
          v-model:page-size="pageSize"
          :total="page.total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          @current-change="reloadAgents"
          @size-change="onSizeChange"
        />
      </div>
    </el-card>

    <!-- 单机资源告警设置：阈值、判定期、归因开关（未覆盖时继承角色/全局） -->
    <AlertRuleDialog
      v-model="alertRule.visible"
      :agent-id="alertRule.agentId"
      :agent-label="alertRule.hostname"
      @saved="reloadAgents"
    />

    <!-- 连接信息编辑 -->
    <el-drawer
      v-model="dialog.visible"
      :title="'【' + dialog.hostname + '】连接信息'"
      size="520px"
      append-to-body
      @closed="resetForm"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
        <el-form-item label="协议" prop="protocol">
          <el-radio-group v-model="form.protocol" @change="onProtocolChange">
            <el-radio-button v-for="p in protocolOptions" :key="p" :value="p">
              {{ p.toUpperCase() }}
            </el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="连接地址" prop="host">
          <el-input v-model="form.host" placeholder="IP 或域名" />
        </el-form-item>
        <el-form-item label="端口" prop="port">
          <el-input-number v-model="form.port" :min="1" :max="65535" />
        </el-form-item>
        <el-form-item
          :label="form.protocol === 'vnc' ? '用户名（可选）' : '用户名'"
          prop="username"
        >
          <el-input v-model="form.username" placeholder="登录用户名" />
        </el-form-item>
        <el-form-item v-if="form.protocol === 'ssh'" label="认证方式" prop="authType">
          <el-radio-group v-model="form.authType" @change="onAuthTypeChange">
            <el-radio-button value="password">密码</el-radio-button>
            <el-radio-button value="key">私钥</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="form.protocol === 'ssh' && form.authType === 'key' ? '私钥' : '密码'">
          <el-input
            v-model="form.secret"
            :type="form.authType === 'key' ? 'textarea' : 'password'"
            :rows="6"
            :placeholder="secretPlaceholder"
            show-password
          />
        </el-form-item>
        <el-form-item v-if="form.protocol === 'ssh' && form.authType === 'key'" label="私钥口令">
          <el-input
            v-model="form.passphrase"
            type="password"
            placeholder="私钥加密口令（可空）"
            show-password
          />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.remark" placeholder="备注" />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <div class="dialog-footer">
          <el-button v-if="dialog.hasEndpoint" type="danger" plain @click="handleDelete">
            删除配置
          </el-button>
          <el-button type="primary" :loading="submitting" @click="handleSubmit">保存</el-button>
          <el-button @click="dialog.visible = false">取消</el-button>
        </div>
      </template>
    </el-drawer>

    <!-- SSH 终端 / 远程桌面（RDP / VNC）统一弹窗宿主：替代原先「新开标签页」的入口 -->
    <RemoteAccessHost ref="accessHost" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { useRouter } from "vue-router";
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from "element-plus";
import MonitorAPI, {
  type MonitorAgent,
  type PageResult,
  type RemoteEndpointForm,
} from "@/api/monitor";
import AlertRuleDialog from "./components/AlertRuleDialog.vue";
import { hasPerm } from "@/utils/auth";
import RemoteAccessHost from "../components/RemoteAccessHost.vue";

defineOptions({ name: "MonitorAgents" });

/**
 * accessHost 弹窗宿主的公开方法。
 *
 * 显式声明接口而不用 InstanceType<typeof RemoteAccessHost>：后者依赖 defineExpose
 * 的类型推导，在这种跨目录的组件引用上容易推断成 any，丢掉参数校验。
 */
interface RemoteAccessHostExpose {
  openSsh(agentId: string, ticket: string): void;
  openRemoteDesktop(agentId: string, protocol: "rdp" | "vnc"): void;
}
const accessHost = ref<RemoteAccessHostExpose>();

const loading = ref(false);
const submitting = ref(false);
const router = useRouter();
const page = ref<PageResult<MonitorAgent>>({ list: [], total: 0 });
/** 分页：统一每页 10 条。 */
const pageNum = ref(1);
const pageSize = ref(10);

/** 单机资源告警设置弹窗状态 */
const alertRule = reactive({
  visible: false,
  agentId: "",
  hostname: "",
});

/**
 * openSystemManage 在当前布局内新开一个内置标签页打开该服务器的系统管理页。
 *
 * 不用 window.open 新开浏览器标签：新页面会重新加载整个 SPA，登录态/动态路由都要重来，
 * 容易落到登录页；router.push 走站内路由，由 LayoutTagsView 自动登记成一个内置 tab
 * （query.title 用于给标签页起一个带主机名的标题），并保留服务器列表的筛选与分页状态。
 */
function openSystemManage(row: MonitorAgent): void {
  router.push({
    path: `/monitor/agents/${encodeURIComponent(row.id)}/system`,
    query: { title: `系统管理 · ${row.hostname || row.id}` },
  });
}

/** openAlertRule 打开该主机的告警设置弹窗。 */
function openAlertRule(row: MonitorAgent): void {
  alertRule.agentId = row.id;
  alertRule.hostname = row.hostname || row.id;
  alertRule.visible = true;
}

/**
 * handleCleanMetrics 清理该服务器的采集数据。
 *
 * 删除时序库里该主机的全部历史指标 + PostgreSQL 里该主机的采集回执（metric_receipts）。
 * 不可逆，因此确认文案里写清「删什么、不删什么」：服务器记录与告警记录都保留，
 * 主机会在下一个采集周期后重新产生数据。
 */
async function handleCleanMetrics(row: MonitorAgent): Promise<void> {
  const label = row.hostname || row.id;
  try {
    await ElMessageBox.confirm(
      `确认清理【${label}】的采集数据吗？` +
        "将删除该主机在时序库（InfluxDB）中的全部历史指标，以及数据库中的采集回执；" +
        "删除后不可恢复。服务器记录与告警记录不受影响。",
      "清理数据",
      { type: "warning", confirmButtonText: "清理", cancelButtonText: "取消" }
    );
  } catch {
    return; // 用户取消
  }
  const result = await MonitorAPI.cleanAgentMetrics(row.id);
  ElMessage.success(
    `已清理采集数据：采集回执 ${result.receiptsDeleted} 条${result.influxCleared ? "，时序库数据已清空" : ""}`
  );
}

/**
 * handleDeleteAgent 删除该服务器及其全部关联数据。
 *
 * 不可逆，确认文案逐项列出会清理的内容（告警、事件中心、变更、安全、AI 会话、
 * 远程运维记录、时序库指标与服务器记录本身），并提示在线 Agent 重连后会重新注册。
 */
async function handleDeleteAgent(row: MonitorAgent): Promise<void> {
  const label = row.hostname || row.id;
  try {
    await ElMessageBox.confirm(
      `确认删除服务器【${label}】及其全部关联数据吗？` +
        "将永久清理：服务器记录、告警记录与单机告警规则、事件中心的事件/信号/处置记录、" +
        "变更记录、主机安全扫描结果、AI 会话记录、远程运维记录，以及时序库中的全部历史指标。" +
        "此操作不可恢复；若该主机 Agent 仍在线，重连后会重新注册为一台新服务器。",
      "删除服务器",
      { type: "error", confirmButtonText: "删除", cancelButtonText: "取消" }
    );
  } catch {
    return; // 用户取消
  }
  try {
    const result = await MonitorAPI.purgeAgent(row.id);
    ElMessage.success(
      `已删除服务器【${label}】，共清理 ${result.total} 条关联记录${result.influxCleared ? "，时序库指标已清空" : ""}`
    );
    // 整页被删空时回退一页，避免停在空页
    if (pageNum.value > 1 && page.value.list.length === 1) {
      pageNum.value -= 1;
    }
    await reloadAgents();
  } catch {
    // 拦截器已提示
  }
}

const formRef = ref<FormInstance>();
const dialog = reactive({
  visible: false,
  agentId: "",
  hostname: "",
  hasEndpoint: false,
  /** 该主机是否为 Windows：决定连接信息弹窗里可选的协议集 */
  isWindows: false,
});

/**
 * 连接信息弹窗可选的协议：Windows 没有 SSH 服务，只给 RDP / VNC；
 * Linux 没有 RDP 服务，只给 SSH / VNC。与操作栏菜单的可见逻辑保持一致。
 */
const protocolOptions = computed(() => (dialog.isWindows ? ["rdp", "vnc"] : ["ssh", "vnc"]));

/**
 * 各协议的默认端口。
 *
 * VNC 必须是 5900 而不是 3389：不填端口时若落到 RDP 端口，连接一定失败，
 * 而且报错只会说「连接被拒绝」，看不出是端口填错了。
 */
const DEFAULT_PORTS: Record<string, number> = { ssh: 22, rdp: 3389, vnc: 5900 };

const emptyForm = (): RemoteEndpointForm => ({
  protocol: "ssh",
  host: "",
  port: DEFAULT_PORTS.ssh,
  username: "",
  authType: "password",
  secret: "",
  passphrase: "",
  enabled: true,
  remark: "",
});
const form = reactive<RemoteEndpointForm>(emptyForm());

const rules = computed<FormRules<RemoteEndpointForm>>(() => ({
  protocol: [{ required: true, message: "请选择协议", trigger: "change" }],
  host: [{ required: true, message: "请输入连接地址", trigger: "blur" }],
  // VNC 认证只有密码，服务端不会向 guacd 注入用户名，因此不强制填写。
  username:
    form.protocol === "vnc" ? [] : [{ required: true, message: "请输入用户名", trigger: "blur" }],
}));

const secretPlaceholder = computed(() =>
  dialog.hasEndpoint
    ? "已设置，留空表示不修改"
    : form.authType === "key"
      ? "粘贴 SSH 私钥（PEM 或 OpenSSH 格式）"
      : "登录密码"
);

function isWindows(row: unknown): boolean {
  const agent = row as Partial<MonitorAgent>;
  return /windows/i.test(agent.os || "");
}

function openDetail(id: string) {
  if (!id || id === "undefined" || id === "null") return;
  router.push(`/monitor/agents/${encodeURIComponent(id)}`);
}

/** 打开连接信息编辑抽屉，回显已有配置 */
async function openEndpointDialog(row: MonitorAgent): Promise<void> {
  dialog.agentId = row.id;
  dialog.hostname = row.hostname || row.id;
  dialog.hasEndpoint = false;
  // 按操作系统限定协议选项并预填协议与端口，与操作栏菜单的可见逻辑一致
  dialog.isWindows = isWindows(row);
  dialog.visible = true;
  Object.assign(form, emptyForm());
  form.protocol = dialog.isWindows ? "rdp" : "ssh";
  form.port = DEFAULT_PORTS[form.protocol];
  form.host = row.currentIp || "";
  await loadEndpointForProtocol(row.id, form.protocol);
}

/**
 * loadEndpointForProtocol 拉取指定协议下的连接配置并回显到表单。
 *
 * 一台服务器可以分别配置 SSH / RDP / VNC，所以切换协议时必须重新查询，
 * 否则会把上一条协议的数据当成当前协议的数据保存进去。
 *
 * @param agentId 资产主键
 * @param protocol 协议：ssh / rdp / vnc
 */
async function loadEndpointForProtocol(agentId: string, protocol: string): Promise<void> {
  dialog.hasEndpoint = false;
  try {
    const data = await MonitorAPI.getEndpoint(agentId, protocol);
    if (!data.configured || !data.endpoint) return;
    const ep = data.endpoint;
    dialog.hasEndpoint = true;
    form.host = ep.host;
    form.port = ep.port;
    form.username = ep.username;
    form.authType = ep.authType === "key" ? "key" : "password";
    form.enabled = ep.enabled;
    form.remark = ep.remark;
    // 凭据不发明文，留空即表示「不修改」。
    form.secret = "";
    form.passphrase = "";
  } catch {
    /* 查询失败时保留当前表单值，用户可重新填写 */
  }
}

function onProtocolChange(value: unknown): void {
  const protocol = String(value);
  form.port = DEFAULT_PORTS[protocol] ?? form.port;
  // 私钥认证只适用于 SSH。
  if (protocol !== "ssh") form.authType = "password";
  // 切换协议后重新拉取该协议的配置：同机各协议的配置互相独立。
  if (dialog.agentId) void loadEndpointForProtocol(dialog.agentId, protocol);
}

function onAuthTypeChange() {
  form.secret = "";
  form.passphrase = "";
}

async function handleSubmit(): Promise<void> {
  const valid = await formRef.value?.validate().catch(() => false);
  if (!valid) return;
  submitting.value = true;
  try {
    await MonitorAPI.saveEndpoint(dialog.agentId, form);
    ElMessage.success("连接信息保存成功");
    dialog.visible = false;
  } finally {
    submitting.value = false;
  }
}

async function handleDelete(): Promise<void> {
  const label = form.protocol.toUpperCase();
  const confirmed = await ElMessageBox.confirm(
    `确认删除该服务器的 ${label} 连接信息？同机其它协议的配置不受影响。`,
    "提示",
    {
      type: "warning",
    }
  )
    .then(() => true)
    .catch(() => false);
  if (!confirmed) return;
  await MonitorAPI.deleteEndpoint(dialog.agentId, form.protocol);
  ElMessage.success(`已删除 ${label} 连接信息`);
  dialog.visible = false;
}

function resetForm(): void {
  formRef.value?.resetFields();
  Object.assign(form, emptyForm());
  dialog.agentId = "";
  dialog.hostname = "";
  dialog.hasEndpoint = false;
  dialog.isWindows = false;
}

/**
 * 发起 SSH 终端连接。
 *
 * 改为打开最大化弹窗（原先 router.push 会新开一个标签页）。
 * 仍然先换票：确认后端已启用、该资产配置合法，否则就地报错，
 * 而不是打开一个必然会失败的窗口。
 */
async function openSsh(row: MonitorAgent): Promise<void> {
  try {
    const { ticket } = await MonitorAPI.getSshTicket(row.id);
    accessHost.value?.openSsh(row.id, ticket);
  } catch {
    /* 错误提示由 request 拦截器统一处理 */
  }
}

/**
 * 发起远程桌面连接。
 *
 * protocol 由调用入口显式给出（Windows 菜单给 rdp，其它给 vnc）：同一台机器可能两种
 * 协议都配了，交给服务端探测会出现「点 VNC 却进了 RDP」，与操作意图不符。
 *
 * 不传递任何连接参数：查看器用一次性票据建立 WS，地址、账号与密码全部由服务端
 * 在握手期从数据库读取并注入，浏览器全程拿不到凭据。
 * 这里先取票据有两个作用：确认后端已启用且该资产在该协议下配置合法（否则就地报错
 * 而不是跳过去再失败），并让查看器直接复用（30 秒内有效，取用即焚）。
 */
async function openRemoteDesktop(row: MonitorAgent, protocol: "rdp" | "vnc"): Promise<void> {
  try {
    // 仍然先换票：确认后端已启用、该资产在该协议下配置合法，否则就地报错，
    // 而不是打开一个必然会失败的弹窗。协议按入口显式传下去，避免「点 VNC 却进了 RDP」。
    await MonitorAPI.getRemoteDesktopTicket(row.id, protocol);
    accessHost.value?.openRemoteDesktop(row.id, protocol);
  } catch {
    /* 错误提示由 request 拦截器统一处理 */
  }
}

/** reloadAgents 拉取服务器列表（初始化、翻页与告警设置保存后都会调用）。 */
async function reloadAgents(): Promise<void> {
  loading.value = true;
  try {
    page.value = await MonitorAPI.getAgents({ pageNum: pageNum.value, pageSize: pageSize.value });
  } finally {
    loading.value = false;
  }
}

/** onSizeChange 每页条数变化时回到第一页。 */
function onSizeChange(): void {
  pageNum.value = 1;
  void reloadAgents();
}

onMounted(reloadAgents);
</script>

<style scoped>
.monitor-page {
  padding: 16px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}
</style>
