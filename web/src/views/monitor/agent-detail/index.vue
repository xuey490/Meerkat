<!--
  服务器详情

  顶部：服务器图标 + 主机名 / 状态 / IP · 系统 · 核心数；右侧「事件中心 / 远程连接 / 更多」。
  下方：标签页导航（监控概览 / 详细图表 / 告警事件 / 告警规则 / Docker 状态）。
  默认「监控概览」为参考设计稿的布局（OverviewPanel）；「告警规则」以弹窗形式配置该机阈值。
-->
<template>
  <div class="agent-detail">
    <header class="detail-header">
      <div class="detail-header__top">
        <div class="detail-header__identity">
          <span class="detail-header__icon">
            <el-icon :size="22"><Monitor /></el-icon>
          </span>
          <div class="detail-header__text">
            <div class="detail-header__name-row">
              <h1 class="detail-header__name">{{ agent?.hostname || agent?.id || "-" }}</h1>
              <span v-if="agent" class="detail-state" :class="`is-${stateInfo.tone}`">
                <i class="detail-state__dot" />
                {{ stateInfo.label }}
              </span>
            </div>
            <div v-if="agent" class="detail-header__meta">
              <span>{{ agent.currentIp || "-" }}</span>
              <span class="sep">·</span>
              <span>{{ osLabel }}</span>
              <span class="sep">·</span>
              <span>{{ coresLabel }}</span>
            </div>
          </div>
        </div>

        <div class="detail-header__actions">
          <!-- 刷新数据：从「更多」菜单提出来，放在事件中心左侧直接可见 -->
          <el-button v-if="agent" :icon="Refresh" :loading="loading" @click="load">
            刷新数据
          </el-button>

          <!-- 事件中心：该服务器关联的事件设置与处理 -->
          <el-button
            v-if="agent"
            :icon="Bell"
            :class="{ 'ec-btn-live': eventCenterUnresolved > 0 }"
            @click="openEventCenter"
          >
            事件中心
            <span v-if="eventCenterUnresolved > 0" class="ec-count">
              {{ eventCenterUnresolved > 99 ? "99+" : eventCenterUnresolved }}
            </span>
          </el-button>

          <!-- 远程连接：按操作系统给出可用协议（Windows → RDP / VNC，其它 → SSH / VNC） -->
          <el-dropdown trigger="click" @command="handleRemoteCommand">
            <el-button type="primary">
              远程连接
              <el-icon class="detail-header__caret"><ArrowDown /></el-icon>
            </el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item
                  v-for="item in remoteActions"
                  :key="item.command"
                  :command="item.command"
                >
                  {{ item.label }}
                </el-dropdown-item>
                <el-dropdown-item v-if="!remoteActions.length" disabled>
                  {{ remoteHint }}
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>

          <!-- 更多：刷新 / 告警规则 / Docker / 复制 ID / 返回列表 -->
          <el-dropdown trigger="click" @command="handleMoreCommand">
            <el-button class="detail-header__more" :icon="MoreFilled" aria-label="更多操作" />
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="rules" :icon="Setting">告警规则设置</el-dropdown-item>
                <el-dropdown-item command="docker" :icon="Monitor">Docker 状态</el-dropdown-item>
                <el-dropdown-item command="copy" :icon="DocumentCopy" divided>
                  复制主机 ID
                </el-dropdown-item>
                <el-dropdown-item command="back" :icon="Back">返回服务器列表</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </div>

      <nav class="detail-tabs" aria-label="服务器详情视图">
        <button
          v-for="tab in VIEW_TABS"
          :key="tab.key"
          type="button"
          class="detail-tab"
          :class="{ 'is-active': isTabActive(tab.key) }"
          @click="switchView(tab.key)"
        >
          {{ tab.label }}
        </button>
      </nav>
    </header>

    <el-skeleton v-if="loading && !agent" :rows="8" animated />
    <template v-else-if="agent">
      <OverviewPanel
        v-if="activeView === 'overview'"
        :agent="agent"
        :processes="processes"
        @refreshed="load"
      />
      <ChartsPanel v-else-if="activeView === 'charts'" :agent="agent" />
      <AlertsPanel v-else-if="activeView === 'alerts'" :agent="agent" />
      <DockerStatusPanel v-else-if="activeView === 'docker'" :agent-id="agent.id" />
    </template>
    <el-empty v-else description="服务器不存在或暂时无法读取" />

    <!-- SSH 终端 / 远程桌面（RDP / VNC）统一弹窗宿主 -->
    <RemoteAccessHost ref="accessHost" />

    <!-- 告警规则设置（该机阈值） -->
    <AlertRuleDialog
      v-if="agent"
      v-model="ruleDialogVisible"
      :agent-id="agent.id"
      :agent-label="agent.hostname || agent.id"
    />

    <!-- 事件中心抽屉：当前服务器关联的事件设置与处理（按主机过滤） -->
    <el-drawer
      v-model="eventCenterVisible"
      :title="`事件中心 · ${agent?.hostname || agent?.id || ''}`"
      size="960px"
      destroy-on-close
    >
      <div class="ec-drawer-body">
        <p class="ec-drawer-desc">
          该服务器关联的信号、事件、策略与处置动作。点击「事件设置」页签可调整该机参与的事件策略。
        </p>
        <EventCenterPanel
          v-if="agent"
          ref="eventCenterPanel"
          :fixed-agent-id="agent.id"
          :agent-names="eventAgentNames"
        />
        <div class="ec-drawer-footer">
          <el-button link type="primary" @click="goEventCenterPage">
            在事件中心页面中打开全部主机 →
          </el-button>
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import {
  ArrowDown,
  Back,
  Bell,
  DocumentCopy,
  Monitor,
  MoreFilled,
  Refresh,
  Setting,
} from "@element-plus/icons-vue";
import MonitorAPI, { type MonitorAgent, type MonitorProcess } from "@/api/monitor";
import EventCenterAPI from "@/api/eventcenter";
import { hasPerm } from "@/utils/auth";
import EventCenterPanel from "../event-center/components/EventCenterPanel.vue";
import OverviewPanel from "./components/OverviewPanel.vue";
import ChartsPanel from "./components/ChartsPanel.vue";
import AlertsPanel from "./components/AlertsPanel.vue";
import DockerStatusPanel from "./components/DockerStatusPanel.vue";
import AlertRuleDialog from "../agent/components/AlertRuleDialog.vue";
import RemoteAccessHost from "../components/RemoteAccessHost.vue";

defineOptions({ name: "MonitorAgentDetail" });

/** 标签页：告警规则以弹窗形式打开，其余对应页面视图。 */
const VIEW_TABS = [
  { key: "overview", label: "监控概览" },
  { key: "charts", label: "详细图表" },
  { key: "alerts", label: "告警事件" },
  { key: "rules", label: "告警规则" },
  { key: "docker", label: "Docker 状态" },
] as const;

type TabKey = (typeof VIEW_TABS)[number]["key"];
type ViewKey = "overview" | "charts" | "alerts" | "docker";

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

const route = useRoute();
const router = useRouter();
const loading = ref(false);
const agent = ref<MonitorAgent | null>(null);
/** processes Agent 上报的进程快照（最多滞后 30 秒），供概览的进程 Top 100 使用。 */
const processes = ref<MonitorProcess[]>([]);
const activeView = ref<ViewKey>("overview");
const ruleDialogVisible = ref(false);

/** isWindows 判断目标主机是否 Windows，用于决定远程桌面协议。 */
const isWindows = computed(() => /windows/i.test(agent.value?.os || ""));

/** stateInfo 主机在线状态文案与色调。 */
const stateInfo = computed(() => {
  const state = (agent.value?.onlineState || "").toLowerCase();
  if (state === "online") return { label: "在线", tone: "success" };
  if (state === "suspect") return { label: "疑似异常", tone: "warning" };
  return { label: "离线", tone: "danger" };
});

/** osLabel 头部系统与架构，如「Linux amd64」。 */
const osLabel = computed(() => {
  const a = agent.value;
  if (!a) return "-";
  const os = (a.os || "").trim();
  const pretty = os ? os.charAt(0).toUpperCase() + os.slice(1) : "";
  const arch = (a.architecture || "").trim();
  return [pretty, arch].filter(Boolean).join(" ") || "-";
});

/** coresLabel 头部核心规格，如「4 核 4 线程」。 */
const coresLabel = computed(() => {
  const a = agent.value;
  if (!a) return "-";
  const physical = a.physicalCpuCores || 0;
  const logical = a.logicalCpuCores || 0;
  if (!physical && !logical) return "-";
  return `${physical || "-"} 核 ${logical || "-"} 线程`;
});

/** currentAgentId 从路由参数读取服务器 ID，缺失或占位值返回空串。 */
function currentAgentId(): string {
  const raw = Array.isArray(route.params.id) ? route.params.id[0] : route.params.id;
  if (!raw || raw === "undefined" || raw === "null") return "";
  return raw;
}

/**
 * load 拉取服务器资产信息。
 *
 * 行为约束：ID 非法时不发请求，直接置空并展示空态，避免把 /agents/undefined 打到后端。
 */
async function load(): Promise<void> {
  const id = currentAgentId();
  if (!id) {
    agent.value = null;
    processes.value = [];
    return;
  }
  loading.value = true;
  try {
    const detail = await MonitorAPI.getAgent(id);
    agent.value = detail.agent;
    processes.value = detail.processes ?? [];
  } finally {
    loading.value = false;
  }
}

/** isTabActive 当前高亮的标签页：告警规则弹窗打开时高亮「告警规则」。 */
function isTabActive(key: TabKey): boolean {
  if (key === "rules") return ruleDialogVisible.value;
  return activeView.value === key && !ruleDialogVisible.value;
}

/** switchView 处理标签页点击：告警规则打开弹窗，其余切换视图。 */
function switchView(key: TabKey): void {
  if (key === "rules") {
    ruleDialogVisible.value = true;
    return;
  }
  activeView.value = key;
}

/** 更多菜单命令。 */
async function handleMoreCommand(command: string): Promise<void> {
  switch (command) {
    case "rules":
      ruleDialogVisible.value = true;
      break;
    case "docker":
      activeView.value = "docker";
      break;
    case "copy":
      if (agent.value?.id) {
        try {
          await navigator.clipboard.writeText(agent.value.id);
          ElMessage.success("已复制主机 ID");
        } catch {
          ElMessage.warning("复制失败，请手动选择复制");
        }
      }
      break;
    case "back":
      router.push("/monitor/agents");
      break;
    default:
      break;
  }
}

/** 远程连接协议，与 handleRemoteCommand 的分支一一对应。 */
type RemoteCommand = "ssh" | "rdp" | "vnc";

/**
 * remoteActions 组装「远程连接」下拉项：按操作系统给出可用协议，并逐个校验权限。
 *
 * Windows → RDP / VNC；其它系统 → SSH / VNC（RDP 在 Linux 上要额外装 xrdp，不默认给出）。
 */
const remoteActions = computed<Array<{ command: RemoteCommand; label: string }>>(() => {
  const actions: Array<{ command: RemoteCommand; label: string }> = [];
  if (isWindows.value) {
    if (hasPerm("monitor:rdp:connect")) actions.push({ command: "rdp", label: "RDP 远程桌面" });
  } else if (hasPerm("monitor:ssh:connect")) {
    actions.push({ command: "ssh", label: "SSH 终端" });
  }
  if (hasPerm("monitor:rdp:connect")) actions.push({ command: "vnc", label: "VNC 远程桌面" });
  return actions;
});

/** remoteHint 无可用协议时的原因说明（下拉里以禁用项展示，便于排查权限问题）。 */
const remoteHint = computed(() =>
  isWindows.value
    ? "无可用连接：缺少 monitor:rdp:connect 权限（Windows 走 RDP / VNC）"
    : "无可用连接：缺少 monitor:ssh:connect 与 monitor:rdp:connect 权限"
);

/** handleRemoteCommand 处理「远程连接」下拉的选择。 */
async function handleRemoteCommand(command: string): Promise<void> {
  switch (command) {
    case "ssh":
      await openSsh();
      break;
    case "rdp":
    case "vnc":
      await openRemoteDesktop(command);
      break;
    default:
      break;
  }
}

/** openSsh 换取一次性票据后打开 SSH 终端弹窗。 */
async function openSsh(): Promise<void> {
  if (!agent.value) return;
  try {
    const { ticket } = await MonitorAPI.getSshTicket(agent.value.id);
    accessHost.value?.openSsh(agent.value.id, ticket);
  } catch {
    /* 错误提示由 request 拦截器统一处理 */
  }
}

/** openRemoteDesktop 打开远程桌面弹窗。 */
async function openRemoteDesktop(protocol: "rdp" | "vnc"): Promise<void> {
  if (!agent.value) return;
  try {
    await MonitorAPI.getRemoteDesktopTicket(agent.value.id, protocol);
    accessHost.value?.openRemoteDesktop(agent.value.id, protocol);
  } catch {
    /* 错误提示由 request 拦截器统一处理 */
  }
}

// ===== 事件中心（按当前服务器过滤） =====
const eventCenterVisible = ref(false);
const eventCenterPanel = ref<EventCenterPanelExpose>();
/** eventCenterUnresolved 该机待处置事件数（按钮角标）。 */
const eventCenterUnresolved = ref(0);
/** eventAgentNames 事件中心面板需要的主机名映射（固定当前机）。 */
const eventAgentNames = computed<Record<string, string>>(() =>
  agent.value ? { [agent.value.id]: agent.value.hostname || agent.value.id } : {}
);

/** EventCenterPanelExpose 抽屉内面板的公开方法。 */
interface EventCenterPanelExpose {
  refresh(): void;
}

/** openEventCenter 打开事件中心抽屉并刷新该机的事件统计。 */
function openEventCenter(): void {
  eventCenterVisible.value = true;
  void loadEventCenterStats();
}

/** loadEventCenterStats 拉取该机的事件中心 KPI（静默失败，不影响页面其余功能）。 */
async function loadEventCenterStats(): Promise<void> {
  if (!agent.value) return;
  try {
    const stats = await EventCenterAPI.getStats(agent.value.id);
    eventCenterUnresolved.value = stats.incidentsUnresolved ?? 0;
  } catch {
    eventCenterUnresolved.value = 0;
  }
}

/** goEventCenterPage 跳转事件中心页面（全部主机视角）。 */
function goEventCenterPage(): void {
  eventCenterVisible.value = false;
  router.push("/monitor/event-center");
}

onMounted(() => {
  void load();
  // 事件中心角标延后加载，不阻塞详情首屏。
  setTimeout(() => {
    void loadEventCenterStats();
  }, 300);
});
</script>

<style scoped>
.agent-detail {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
  min-height: 100%;
  padding: 12px 14px 16px;
  background: var(--page-bg);
}

/* ===== 顶部主机头部 ===== */
.detail-header {
  position: relative;
  padding: 16px 20px 0;
  background: var(--el-bg-color-overlay);
  border: 1px solid var(--card-border);
  border-radius: 14px;
  box-shadow: var(--card-shadow);
}

.detail-header__top {
  display: flex;
  flex-wrap: wrap;
  gap: 14px 20px;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 14px;
}

.detail-header__identity {
  display: flex;
  flex: 1;
  gap: 12px;
  align-items: center;
  min-width: 0;
}

.detail-header__icon {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 46px;
  height: 46px;
  color: var(--el-color-primary);
  background: color-mix(in srgb, var(--el-color-primary) 12%, var(--el-bg-color-overlay));
  border: 1px solid color-mix(in srgb, var(--el-color-primary) 20%, transparent);
  border-radius: 12px;
}

.detail-header__text {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.detail-header__name-row {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  min-width: 0;
}

.detail-header__name {
  max-width: 100%;
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 20px;
  font-weight: 650;
  line-height: 1.2;
  color: var(--el-text-color-primary);
  letter-spacing: 0.2px;
  white-space: nowrap;
}

.detail-state {
  display: inline-flex;
  flex-shrink: 0;
  gap: 6px;
  align-items: center;
  font-size: 12.5px;
  font-weight: 600;

  &__dot {
    width: 7px;
    height: 7px;
    background: currentcolor;
    border-radius: 50%;
  }

  &.is-success {
    color: var(--el-color-success);

    .detail-state__dot {
      box-shadow: 0 0 0 3px color-mix(in srgb, var(--el-color-success) 20%, transparent);
      animation: statePulse 2s ease-out infinite;
    }
  }

  &.is-warning {
    color: var(--el-color-warning);
  }

  &.is-danger {
    color: var(--el-color-danger);
  }
}

.detail-header__meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 8px;
  align-items: center;
  font-size: 12.5px;
  font-variant-numeric: tabular-nums;
  color: var(--el-text-color-secondary);

  .sep {
    opacity: 0.5;
  }
}

.detail-header__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.detail-header__actions :deep(.el-button) {
  height: 34px;
  border-radius: 9px;
}

.detail-header__more {
  width: 34px;
  padding: 0;
}

.detail-header__caret {
  margin-left: 4px;
}

/* ===== 标签页导航 ===== */
.detail-tabs {
  display: flex;
  gap: 2px;
  margin: 0 -6px;
  overflow-x: auto;
  scrollbar-width: none;
  border-top: 1px solid var(--el-border-color-lighter);

  &::-webkit-scrollbar {
    display: none;
  }
}

.detail-tab {
  position: relative;
  flex-shrink: 0;
  padding: 11px 14px 10px;
  font-size: 13.5px;
  color: var(--el-text-color-secondary);
  white-space: nowrap;
  cursor: pointer;
  background: none;
  border: none;
  transition: color 0.16s ease;

  &:hover {
    color: var(--el-color-primary);
  }

  &.is-active {
    font-weight: 600;
    color: var(--el-color-primary);

    &::after {
      position: absolute;
      right: 14px;
      bottom: 0;
      left: 14px;
      height: 2.5px;
      content: "";
      background: var(--el-color-primary);
      border-radius: 3px 3px 0 0;
    }
  }
}

/* ===== 事件中心按钮与抽屉 ===== */
.ec-btn-live {
  position: relative;
}

.ec-count {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  margin-left: 6px;
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  color: #fff;
  background: var(--el-color-danger);
  border-radius: 999px;
}

.ec-drawer-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.ec-drawer-desc {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.ec-drawer-footer {
  padding-top: 12px;
  margin-top: auto;
  text-align: right;
}

@keyframes statePulse {
  0% {
    box-shadow: 0 0 0 0 color-mix(in srgb, var(--el-color-success) 50%, transparent);
  }

  70% {
    box-shadow: 0 0 0 5px transparent;
  }

  100% {
    box-shadow: 0 0 0 0 transparent;
  }
}

@media (max-width: 1200px) {
  .detail-header__identity {
    flex-basis: 100%;
  }

  .detail-header__actions {
    justify-content: flex-end;
    width: 100%;
  }
}

@media (max-width: 768px) {
  .agent-detail {
    padding: 10px;
  }

  .detail-header {
    padding: 14px 14px 0;
  }

  .detail-header__name {
    font-size: 18px;
  }

  .detail-header__actions {
    justify-content: flex-start;
  }
}

@media (prefers-reduced-motion: reduce) {
  .detail-state.is-success .detail-state__dot {
    animation: none;
  }
}
</style>
