<!--
  服务器系统管理（新标签页打开）

  顶部：标题 + 宿主标签 + 右侧视图切换（进程 / 网络 / 端口 / 磁盘 / 用户 / 用户组）。
  数据来源：后端实时命令采集（SSH 优先；无 SSH 配置经 Collector 控制通道在 Agent 本机执行），
  Linux 用 ps/ip/ss/df/getent，Windows 用 PowerShell，因此 Linux 与 Windows 主机均可用。
-->
<template>
  <div class="sys-page">
    <el-card shadow="never">
      <template #header>
        <div class="sys-header">
          <div class="sys-header__left">
            <el-button link type="primary" :icon="Back" @click="goBack">返回列表</el-button>
            <div class="sys-title">
              <h2>系统管理</h2>
              <span class="sys-sub">进程、网络、端口与磁盘管理</span>
            </div>
            <el-tag v-if="agent" size="small" type="info" effect="plain">
              {{ agent.hostname || agent.id }}
              <template v-if="agent.currentIp">（{{ agent.currentIp }}）</template>
            </el-tag>
            <el-tag v-if="agent" size="small" effect="plain">{{ osLabel }}</el-tag>
          </div>
          <div class="sys-header__right">
            <el-radio-group v-model="activeTab" size="small">
              <el-radio-button v-for="tab in TABS" :key="tab.key" :value="tab.key">
                {{ tab.label }}
              </el-radio-button>
            </el-radio-group>
            <el-button size="small" :icon="Refresh" :loading="activeLoading" @click="reloadActive">
              刷新
            </el-button>
          </div>
        </div>
      </template>

      <!-- ============ 进程 ============ -->
      <div v-if="activeTab === 'processes'">
        <div class="toolbar">
          <div class="chips">
            <button
              v-for="chip in processChips"
              :key="chip.key"
              type="button"
              class="chip"
              :class="{ 'is-active': processFilter === chip.key }"
              @click="processFilter = chip.key"
            >
              {{ chip.label }}
              <span class="chip__count">{{ chip.count }}</span>
            </button>
          </div>
          <span class="toolbar__hint">共 {{ filteredProcesses.length }} 条，按内存占用降序</span>
        </div>
        <el-alert
          v-if="procError"
          :title="procError"
          type="error"
          :closable="false"
          class="err-alert"
        />
        <el-table
          v-loading="procLoading"
          :data="filteredProcesses"
          stripe
          max-height="calc(100vh - 240px)"
        >
          <el-table-column prop="pid" label="PID" width="90" />
          <el-table-column label="进程名" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono">{{ row.name || "-" }}</span>
            </template>
          </el-table-column>
          <el-table-column label="类型" width="110">
            <template #default="{ row }">
              <span class="kind-text">{{ row.kind === "system" ? "系统进程" : "应用进程" }}</span>
            </template>
          </el-table-column>
          <el-table-column label="用户" width="130" show-overflow-tooltip>
            <template #default="{ row }">{{ row.user || "-" }}</template>
          </el-table-column>
          <el-table-column label="内存 %" width="110">
            <template #default="{ row }">{{ Number(row.memPercent || 0).toFixed(1) }}%</template>
          </el-table-column>
          <el-table-column label="状态" width="120">
            <template #default="{ row }">
              <span class="proc-status" :class="`is-${processStatus(row.status).tone}`">
                <i class="dot" />
                {{ processStatus(row.status).label }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="90" fixed="right">
            <template #default="{ row }">
              <el-button
                v-if="canKill"
                size="small"
                link
                type="danger"
                @click="killProcess(row as SystemProcess)"
              >
                结束
              </el-button>
              <span v-else class="dim">-</span>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <!-- ============ 网络 ============ -->
      <div v-else-if="activeTab === 'network'">
        <el-alert
          v-if="netError"
          :title="netError"
          type="error"
          :closable="false"
          class="err-alert"
        />
        <div v-loading="netLoading" class="net-wrap">
          <div v-if="network.interfaces.length" class="iface-grid">
            <div v-for="nic in network.interfaces" :key="nic.name" class="iface-card">
              <div class="iface-card__head">
                <strong class="mono">{{ nic.name }}</strong>
                <el-tag size="small" :type="nic.up ? 'success' : 'info'" effect="plain">
                  {{ nic.up ? "已连接" : "未连接" }}
                </el-tag>
              </div>
              <div v-if="nic.description" class="iface-card__desc">{{ nic.description }}</div>
              <div class="iface-row">
                <span class="iface-label">IP 地址</span>
                <span class="iface-value mono">
                  {{ [...nic.ipv4, ...nic.ipv6].join("、") || "-" }}
                </span>
              </div>
              <div class="iface-row">
                <span class="iface-label">MAC 地址</span>
                <span class="iface-value mono">{{ nic.mac || "-" }}</span>
              </div>
              <div class="iface-row">
                <span class="iface-label">接收 / 发送</span>
                <span class="iface-value">
                  {{ formatRate(nic.rxRateBps) }} / {{ formatRate(nic.txRateBps) }}
                </span>
              </div>
              <div class="iface-row">
                <span class="iface-label">状态</span>
                <span class="iface-value">{{ nic.up ? "已连接" : "未连接" }}</span>
              </div>
            </div>
          </div>
          <el-empty
            v-else-if="!netLoading && !netError"
            description="暂无网络接口数据"
            :image-size="60"
          />

          <template v-if="network.routes.length">
            <div class="section-title">路由表</div>
            <el-table :data="network.routes" stripe>
              <el-table-column prop="destination" label="目标网络" min-width="150">
                <template #default="{ row }">
                  <span class="mono">{{ row.destination }}</span>
                </template>
              </el-table-column>
              <el-table-column label="网关" min-width="140">
                <template #default="{ row }">
                  <span class="mono">{{ row.gateway || "-" }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="mask" label="子网掩码" min-width="140">
                <template #default="{ row }">
                  <span class="mono">{{ row.mask || "-" }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="metric" label="跃点" width="90" />
              <el-table-column label="端口" min-width="120">
                <template #default="{ row }">{{ row.iface || "-" }}</template>
              </el-table-column>
            </el-table>
          </template>
        </div>
      </div>

      <!-- ============ 端口 ============ -->
      <div v-else-if="activeTab === 'ports'">
        <div class="toolbar">
          <div class="chips">
            <button
              v-for="chip in portChips"
              :key="chip.key"
              type="button"
              class="chip"
              :class="{ 'is-active': portProto === chip.key }"
              @click="portProto = chip.key"
            >
              {{ chip.label }}
              <span class="chip__count">{{ chip.count }}</span>
            </button>
          </div>
          <span class="toolbar__hint">监听中的端口（TCP / UDP）</span>
        </div>
        <el-alert
          v-if="portsError"
          :title="portsError"
          type="error"
          :closable="false"
          class="err-alert"
        />
        <el-table
          v-loading="portsLoading"
          :data="filteredPorts"
          stripe
          max-height="calc(100vh - 240px)"
        >
          <el-table-column prop="port" label="端口" width="100" />
          <el-table-column label="协议" width="90">
            <template #default="{ row }">
              <span class="mono">{{ String(row.protocol).toUpperCase() }}</span>
            </template>
          </el-table-column>
          <el-table-column label="进程名" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">{{ row.process || "-" }}</template>
          </el-table-column>
          <el-table-column label="PID" width="100">
            <template #default="{ row }">{{ row.pid || "-" }}</template>
          </el-table-column>
          <el-table-column label="地址" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono">{{ row.address || "-" }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <!-- ============ 磁盘 ============ -->
      <div v-else-if="activeTab === 'disks'">
        <el-alert
          v-if="disksError"
          :title="disksError"
          type="error"
          :closable="false"
          class="err-alert"
        />
        <el-table v-loading="disksLoading" :data="disks" stripe>
          <el-table-column label="设备" min-width="160">
            <template #default="{ row }">
              <span class="mono">{{ row.device }}</span>
            </template>
          </el-table-column>
          <el-table-column label="挂载点" min-width="140">
            <template #default="{ row }">
              <span class="mono">{{ row.mountPoint }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="fsType" label="文件系统" width="120" />
          <el-table-column label="容量" width="120">
            <template #default="{ row }">{{ formatBytes(row.totalBytes) }}</template>
          </el-table-column>
          <el-table-column label="已用" width="120">
            <template #default="{ row }">{{ formatBytes(row.usedBytes) }}</template>
          </el-table-column>
          <el-table-column label="使用率" width="100">
            <template #default="{ row }">{{ Number(row.usagePercent || 0).toFixed(0) }}%</template>
          </el-table-column>
          <el-table-column label="使用进度" min-width="180">
            <template #default="{ row }">
              <el-progress
                :percentage="Math.min(100, Number(row.usagePercent || 0))"
                :stroke-width="8"
                :show-text="false"
                :color="diskColor(row.usagePercent)"
              />
            </template>
          </el-table-column>
        </el-table>
      </div>

      <!-- ============ 用户 ============ -->
      <div v-else-if="activeTab === 'users'">
        <el-alert
          v-if="usersError"
          :title="usersError"
          type="error"
          :closable="false"
          class="err-alert"
        />
        <el-table v-loading="usersLoading" :data="users" stripe>
          <el-table-column label="用户名" min-width="160">
            <template #default="{ row }">
              <span class="mono">{{ row.username }}</span>
            </template>
          </el-table-column>
          <el-table-column label="UID / SID" min-width="200" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono">{{ row.uid || "-" }}</span>
            </template>
          </el-table-column>
          <el-table-column label="主目录" min-width="160" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono">{{ row.home || "-" }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Shell" min-width="150" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono">{{ row.shell || "-" }}</span>
            </template>
          </el-table-column>
          <el-table-column label="说明" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">{{ row.description || "-" }}</template>
          </el-table-column>
          <el-table-column label="状态" width="140">
            <template #default="{ row }">
              <el-tag v-if="row.disabled" size="small" type="info">已禁用</el-tag>
              <el-tag v-else-if="row.system" size="small" type="warning" effect="plain">
                系统用户
              </el-tag>
              <el-tag v-else size="small" type="success" effect="plain">普通用户</el-tag>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <!-- ============ 用户组 ============ -->
      <div v-else-if="activeTab === 'groups'">
        <el-alert
          v-if="groupsError"
          :title="groupsError"
          type="error"
          :closable="false"
          class="err-alert"
        />
        <el-table v-loading="groupsLoading" :data="groups" stripe>
          <el-table-column label="组名" min-width="200">
            <template #default="{ row }">
              <span class="mono">{{ row.name }}</span>
            </template>
          </el-table-column>
          <el-table-column label="GID / SID" min-width="220" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono">{{ row.gid || "-" }}</span>
            </template>
          </el-table-column>
          <el-table-column label="成员" min-width="280">
            <template #default="{ row }">
              <template v-if="row.members && row.members.length">
                <el-tag
                  v-for="m in row.members"
                  :key="m"
                  size="small"
                  type="info"
                  class="member-tag"
                >
                  {{ m }}
                </el-tag>
              </template>
              <span v-else class="dim">-</span>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ElMessage, ElMessageBox } from "element-plus";
import { Back, Refresh } from "@element-plus/icons-vue";

import MonitorAPI, {
  type MonitorAgent,
  type SystemDisk,
  type SystemGroup,
  type SystemNetwork,
  type SystemPort,
  type SystemProcess,
  type SystemUser,
} from "@/api/monitor";
import { hasPerm } from "@/utils/auth";

defineOptions({ name: "MonitorAgentSystem" });

const TABS = [
  { key: "processes", label: "进程" },
  { key: "network", label: "网络" },
  { key: "ports", label: "端口" },
  { key: "disks", label: "磁盘" },
  { key: "users", label: "用户" },
  { key: "groups", label: "用户组" },
] as const;

type TabKey = (typeof TABS)[number]["key"];

const route = useRoute();
const router = useRouter();
const activeTab = ref<TabKey>("processes");
const agent = ref<MonitorAgent | null>(null);
const canKill = computed(() => hasPerm("monitor:ssh:process:kill"));

/** agentId 从路由参数读取服务器 ID，缺失或占位值返回空串。 */
const agentId = computed(() => {
  const raw = Array.isArray(route.params.id) ? route.params.id[0] : route.params.id;
  if (!raw || raw === "undefined" || raw === "null") return "";
  return raw;
});

const osLabel = computed(() => {
  const os = (agent.value?.os || "").trim();
  if (!os) return "未知系统";
  return os.charAt(0).toUpperCase() + os.slice(1);
});

// ===== 进程 =====
const procLoading = ref(false);
const procError = ref("");
const processes = ref<SystemProcess[]>([]);
const processFilter = ref<"all" | "system" | "app">("all");
const processChips = computed(() => {
  const systemCount = processes.value.filter((p) => p.kind === "system").length;
  return [
    { key: "all" as const, label: "全部", count: processes.value.length },
    { key: "system" as const, label: "系统进程", count: systemCount },
    { key: "app" as const, label: "应用进程", count: processes.value.length - systemCount },
  ];
});
const filteredProcesses = computed(() => {
  if (processFilter.value === "all") return processes.value;
  return processes.value.filter((p) => p.kind === processFilter.value);
});

/** processStatus 把进程状态码映射为中文标签与色调。 */
function processStatus(status: string): { label: string; tone: string } {
  switch (status) {
    case "running":
      return { label: "运行中", tone: "success" };
    case "sleeping":
      return { label: "睡眠", tone: "info" };
    case "waiting":
      return { label: "等待", tone: "info" };
    case "idle":
      return { label: "空闲", tone: "info" };
    case "zombie":
      return { label: "僵尸", tone: "danger" };
    case "stopped":
      return { label: "已停止", tone: "warning" };
    case "not_responding":
      return { label: "无响应", tone: "danger" };
    default:
      return { label: "未知", tone: "info" };
  }
}

async function loadProcesses(): Promise<void> {
  if (!agentId.value) return;
  procLoading.value = true;
  procError.value = "";
  try {
    const res = await MonitorAPI.getAgentSysProcesses(agentId.value);
    processes.value = res.list ?? [];
  } catch (err) {
    procError.value = err instanceof Error ? err.message : "获取进程列表失败";
    processes.value = [];
  } finally {
    procLoading.value = false;
  }
}

/** killProcess 结束进程（不可逆，二次确认；核心 PID 由服务端硬拦截）。 */
async function killProcess(row: SystemProcess): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确认结束进程【${row.name}】（PID ${row.pid}）？进程未保存的数据会丢失，此操作不可恢复。`,
      "结束进程",
      { type: "warning", confirmButtonText: "结束进程", cancelButtonText: "取消" }
    );
  } catch {
    return;
  }
  try {
    await MonitorAPI.killAgentProcess(agentId.value, row.pid);
    ElMessage.success(`已结束进程 ${row.name}（PID ${row.pid}）`);
    await loadProcesses();
  } catch {
    // 错误提示由请求拦截器统一处理
  }
}

// ===== 网络 =====
const netLoading = ref(false);
const netError = ref("");
const network = reactive<SystemNetwork>({ interfaces: [], routes: [] });

async function loadNetwork(): Promise<void> {
  if (!agentId.value) return;
  netLoading.value = true;
  netError.value = "";
  try {
    const res = await MonitorAPI.getAgentSysNetwork(agentId.value);
    network.interfaces = res.interfaces ?? [];
    network.routes = res.routes ?? [];
  } catch (err) {
    netError.value = err instanceof Error ? err.message : "获取网络信息失败";
    network.interfaces = [];
    network.routes = [];
  } finally {
    netLoading.value = false;
  }
}

// ===== 端口 =====
const portsLoading = ref(false);
const portsError = ref("");
const ports = ref<SystemPort[]>([]);
const portProto = ref<"tcp" | "udp">("tcp");
const portChips = computed(() => [
  {
    key: "tcp" as const,
    label: "TCP",
    count: ports.value.filter((p) => p.protocol === "tcp").length,
  },
  {
    key: "udp" as const,
    label: "UDP",
    count: ports.value.filter((p) => p.protocol === "udp").length,
  },
]);
const filteredPorts = computed(() => ports.value.filter((p) => p.protocol === portProto.value));

async function loadPorts(): Promise<void> {
  if (!agentId.value) return;
  portsLoading.value = true;
  portsError.value = "";
  try {
    const res = await MonitorAPI.getAgentSysPorts(agentId.value);
    ports.value = res.list ?? [];
  } catch (err) {
    portsError.value = err instanceof Error ? err.message : "获取端口列表失败";
    ports.value = [];
  } finally {
    portsLoading.value = false;
  }
}

// ===== 磁盘 =====
const disksLoading = ref(false);
const disksError = ref("");
const disks = ref<SystemDisk[]>([]);

async function loadDisks(): Promise<void> {
  if (!agentId.value) return;
  disksLoading.value = true;
  disksError.value = "";
  try {
    const res = await MonitorAPI.getAgentSysDisks(agentId.value);
    disks.value = res.list ?? [];
  } catch (err) {
    disksError.value = err instanceof Error ? err.message : "获取磁盘信息失败";
    disks.value = [];
  } finally {
    disksLoading.value = false;
  }
}

/** diskColor 使用率进度条颜色：≥90 红、≥75 橙、其余绿。 */
function diskColor(percent: number): string {
  if (percent >= 90) return "#f56c6c";
  if (percent >= 75) return "#e6a23c";
  return "#67c23a";
}

// ===== 用户 =====
const usersLoading = ref(false);
const usersError = ref("");
const users = ref<SystemUser[]>([]);

async function loadUsers(): Promise<void> {
  if (!agentId.value) return;
  usersLoading.value = true;
  usersError.value = "";
  try {
    const res = await MonitorAPI.getAgentSysUsers(agentId.value);
    users.value = res.list ?? [];
  } catch (err) {
    usersError.value = err instanceof Error ? err.message : "获取用户列表失败";
    users.value = [];
  } finally {
    usersLoading.value = false;
  }
}

// ===== 用户组 =====
const groupsLoading = ref(false);
const groupsError = ref("");
const groups = ref<SystemGroup[]>([]);

async function loadGroups(): Promise<void> {
  if (!agentId.value) return;
  groupsLoading.value = true;
  groupsError.value = "";
  try {
    const res = await MonitorAPI.getAgentSysGroups(agentId.value);
    groups.value = res.list ?? [];
  } catch (err) {
    groupsError.value = err instanceof Error ? err.message : "获取用户组列表失败";
    groups.value = [];
  } finally {
    groupsLoading.value = false;
  }
}

// ===== 按需加载与刷新 =====
const loaders: Record<TabKey, () => Promise<void>> = {
  processes: loadProcesses,
  network: loadNetwork,
  ports: loadPorts,
  disks: loadDisks,
  users: loadUsers,
  groups: loadGroups,
};

const loadingMap: Record<TabKey, typeof procLoading> = {
  processes: procLoading,
  network: netLoading,
  ports: portsLoading,
  disks: disksLoading,
  users: usersLoading,
  groups: groupsLoading,
};

/** activeLoading 当前页签是否正在加载（给右上角刷新按钮转圈用）。 */
const activeLoading = computed(() => loadingMap[activeTab.value].value);

/** loadedTabs 已加载过的页签：切回已加载页签不重复建 SSH 连接，点刷新才重取。 */
const loadedTabs = new Set<TabKey>();

async function ensureLoaded(tab: TabKey, force = false): Promise<void> {
  if (!force && loadedTabs.has(tab)) return;
  loadedTabs.add(tab);
  await loaders[tab]();
}

function reloadActive(): void {
  void ensureLoaded(activeTab.value, true);
}

watch(activeTab, (tab) => {
  void ensureLoaded(tab);
});

function goBack(): void {
  router.push("/monitor/agents");
}

/** formatBytes 二进制容量格式化（与磁盘截图口径一致：68.2 GB）。 */
function formatBytes(bytes: number): string {
  const value = Number(bytes || 0);
  if (!Number.isFinite(value) || value <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let v = value;
  let idx = 0;
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024;
    idx++;
  }
  return `${v.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`;
}

/** formatRate 速率格式化（字节/秒 → B/s、KB/s、MB/s）。 */
function formatRate(bps: number): string {
  const value = Number(bps || 0);
  if (!Number.isFinite(value) || value <= 0) return "0 B/s";
  const units = ["B/s", "KB/s", "MB/s", "GB/s"];
  let v = value;
  let idx = 0;
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024;
    idx++;
  }
  return `${v.toFixed(1)} ${units[idx]}`;
}

onMounted(async () => {
  if (!agentId.value) return;
  // 头部宿主信息（静默失败不影响各页签数据加载）
  try {
    const detail = await MonitorAPI.getAgent(agentId.value);
    agent.value = detail.agent;
  } catch {
    agent.value = null;
  }
  await ensureLoaded(activeTab.value);
});
</script>

<style scoped>
.sys-page {
  padding: 16px;
}
.sys-header {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}
.sys-header__left {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
}
.sys-header__right {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}
.sys-title {
  display: flex;
  gap: 10px;
  align-items: baseline;
}
.sys-title h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 700;
  color: var(--el-text-color-primary);
}
.sys-sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}
.toolbar__hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.chip {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  padding: 4px 12px;
  font-size: 12px;
  color: var(--el-text-color-regular);
  cursor: pointer;
  user-select: none;
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color);
  border-radius: 14px;
}
.chip.is-active {
  color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
  border-color: var(--el-color-primary);
}
.chip__count {
  font-size: 11px;
  color: var(--el-text-color-secondary);
}
.err-alert {
  margin-bottom: 10px;
}
.mono {
  font-family: "JetBrains Mono", Consolas, monospace;
  font-size: 12px;
}
.dim {
  color: var(--el-text-color-secondary);
}
.kind-text {
  font-size: 12.5px;
  color: var(--el-text-color-regular);
}
.proc-status {
  display: inline-flex;
  gap: 5px;
  align-items: center;
  font-size: 12.5px;
}
.proc-status .dot {
  width: 6px;
  height: 6px;
  background: var(--el-color-info);
  border-radius: 50%;
}
.proc-status.is-success {
  color: #15803d;
}
.proc-status.is-success .dot {
  background: #15803d;
}
.proc-status.is-danger {
  color: var(--el-color-danger);
}
.proc-status.is-danger .dot {
  background: var(--el-color-danger);
}
.proc-status.is-warning {
  color: var(--el-color-warning);
}
.proc-status.is-warning .dot {
  background: var(--el-color-warning);
}
.proc-status.is-info {
  color: var(--el-text-color-secondary);
}
.iface-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
@media (max-width: 900px) {
  .iface-grid {
    grid-template-columns: 1fr;
  }
}
.iface-card {
  padding: 12px 14px;
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color-light);
  border-radius: 8px;
}
.iface-card__head {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
  font-size: 13px;
}
.iface-card__desc {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.iface-row {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 4px 0;
  font-size: 12.5px;
  border-top: 1px dashed var(--el-border-color-extra-light);
}
.iface-label {
  flex: 0 0 86px;
  color: var(--el-text-color-secondary);
}
.iface-value {
  flex: 1;
  min-width: 0;
  color: var(--el-text-color-primary);
  word-break: break-all;
}
.section-title {
  margin: 18px 0 10px;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.member-tag {
  margin: 2px 4px 2px 0;
}
</style>
