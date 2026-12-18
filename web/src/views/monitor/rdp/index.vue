<template>
  <div class="rdp-page">
    <div class="rdp-toolbar">
      <div class="rdp-toolbar__left">
        <el-button link :icon="ArrowLeft" @click="leave">返回</el-button>
        <span class="rdp-host">{{ agentId }}</span>
        <el-tag v-if="protocol" size="small" :type="protocol === 'rdp' ? 'primary' : 'success'">
          {{ protocol.toUpperCase() }}
        </el-tag>
      </div>
      <div class="rdp-toolbar__right">
        <span class="rdp-status" :class="`rdp-status--${stateKind}`">
          <i class="rdp-status__dot" />
          {{ stateText }}
        </span>
        <span v-if="connectedAt" class="rdp-duration">{{ durationText }}</span>
        <el-button
          size="small"
          plain
          :icon="RefreshRight"
          :disabled="connecting"
          @click="reconnect"
        >
          重新连接
        </el-button>
        <el-dropdown trigger="click" @command="onQualityCommand">
          <el-button size="small" plain :icon="SetUp" :disabled="connecting">画质</el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item disabled>色深</el-dropdown-item>
              <el-dropdown-item
                v-for="opt in COLOR_DEPTH_OPTIONS"
                :key="opt.value"
                :command="`color:${opt.value}`"
              >
                {{ colorDepth === opt.value ? "✓ " : "" }}{{ opt.label }}
              </el-dropdown-item>
              <el-dropdown-item divided disabled>编码偏好</el-dropdown-item>
              <el-dropdown-item
                v-for="opt in ENCODING_OPTIONS"
                :key="opt.value"
                :command="`encoding:${opt.value}`"
              >
                {{ encoding === opt.value ? "✓ " : "" }}{{ opt.label }}
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-button size="small" plain :icon="FullScreen" @click="toggleFullscreen">全屏</el-button>
        <el-button
          v-if="protocol === 'vnc'"
          size="small"
          plain
          type="primary"
          @click="aiVisible = true"
        >
          <el-icon class="ai-btn-icon"><ChatDotRound /></el-icon>
          AI 助手
        </el-button>
        <el-button
          size="small"
          plain
          type="danger"
          :icon="SwitchButton"
          @click="disconnectAndClose"
        >
          断开连接
        </el-button>
      </div>
    </div>

    <div class="rdp-body" :class="{ 'rdp-body--fullscreen': fullscreen }">
      <div ref="displayRef" class="rdp-display" />

      <div v-if="connecting" class="rdp-mask">
        <el-icon class="rdp-mask__icon"><Loading /></el-icon>
        <p class="rdp-mask__text">正在建立远程桌面连接…</p>
      </div>

      <div v-if="errorMessage" class="rdp-error">
        <el-icon class="rdp-error__icon"><WarningFilled /></el-icon>
        <p class="rdp-error__title">连接失败</p>
        <p class="rdp-error__detail">{{ errorMessage }}</p>
        <el-button size="small" type="primary" @click="reconnect">重试</el-button>
      </div>

      <div v-if="stateKind === 'connected'" class="rdp-info">
        <span>开始于 {{ startedText }}</span>
        <span class="rdp-info__sep">·</span>
        <span>{{ recordingEnabled ? "会话录制中" : "未开启录制" }}</span>
      </div>

      <!-- VNC AI 助手抽屉：截图理解画面,代理模式可执行点击/输入。 -->
      <AiPanelDrawer v-model:visible="aiVisible" kind="vnc" :agent-id="agentId" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ElMessage, ElMessageBox } from "element-plus";
import {
  ArrowLeft,
  ChatDotRound,
  FullScreen,
  Loading,
  RefreshRight,
  SetUp,
  SwitchButton,
  WarningFilled,
} from "@element-plus/icons-vue";
import Guacamole from "guacamole-common-js";

import MonitorAPI from "@/api/monitor";
import AiPanelDrawer from "@/views/ai/chat/components/AiPanelDrawer.vue";
import { useTagsViewStore } from "@/stores";

defineOptions({ name: "MonitorRdp" });

const props = withDefaults(
  defineProps<{
    /** dialogMode 弹窗模式：主机与协议由宿主传入，不读路由、不操作标签页。 */
    dialogMode?: boolean;
    /** agentIdProp 弹窗模式下的主机标识。 */
    agentIdProp?: string;
    /** protocolProp 弹窗模式下的协议（rdp / vnc）。 */
    protocolProp?: "" | "rdp" | "vnc";
  }>(),
  { dialogMode: false, agentIdProp: "", protocolProp: "" }
);
const emit = defineEmits<{ close: [] }>();

/** Guacamole.Client 的连接状态常量（0 空闲 / 1 连接中 / 2 等待 / 3 已连接 / 4 断开中 / 5 已断开）。 */
const STATE_CONNECTED = 3;
const STATE_DISCONNECTED = 5;

const route = useRoute();
const router = useRouter();
const tagsViewStore = useTagsViewStore();

// 弹窗模式取 props、页面模式取路由参数（组件创建时确定一次，弹窗每次打开都是新实例）。
const agentId = props.dialogMode ? props.agentIdProp : String(route.params.id ?? "");
const displayRef = ref<HTMLElement>();

// 弹窗模式下协议由宿主显式指定；页面模式留空，连接时由 URL 或服务端探测决定。
// 显式标注 <string>：否则初始值的字面量联合（"" | "rdp" | "vnc"）会收窄 ref 类型，
// 后面把服务端返回的 string 赋进来就会报 TS2322。
const protocol = ref<string>(props.dialogMode ? props.protocolProp : "");
const recordingEnabled = ref(false);
const connecting = ref(false);
const connected = ref(false);
const errorMessage = ref("");
const fullscreen = ref(false);
const connectedAt = ref(0);
const durationSeconds = ref(0);
/* VNC AI 助手抽屉显隐。 */
const aiVisible = ref(false);

let tunnel: InstanceType<typeof Guacamole.WebSocketTunnel> | undefined;
let client: InstanceType<typeof Guacamole.Client> | undefined;
let keyboard: InstanceType<typeof Guacamole.Keyboard> | undefined;
let timer: number | undefined;

/** stateKind 把连接状态归一化为四类，供样式与文案使用。 */
const stateKind = computed(() => {
  if (errorMessage.value) return "failed";
  if (connected.value) return "connected";
  if (connecting.value) return "connecting";
  return "idle";
});

const stateText = computed(() => {
  switch (stateKind.value) {
    case "failed":
      return "连接失败";
    case "connected":
      return "已连接";
    case "connecting":
      return "连接中";
    default:
      return "未连接";
  }
});

const durationText = computed(() => {
  const total = durationSeconds.value;
  const hh = String(Math.floor(total / 3600)).padStart(2, "0");
  const mm = String(Math.floor((total % 3600) / 60)).padStart(2, "0");
  const ss = String(total % 60).padStart(2, "0");
  return `${hh}:${mm}:${ss}`;
});

const startedText = computed(() =>
  connectedAt.value
    ? new Date(connectedAt.value).toLocaleTimeString("zh-CN", { hour12: false })
    : "-"
);

/** 画质选项（交互与默认值对齐 Motty）：色深 32/16/8，编码偏好 auto/ZRLE/Hextile/Raw。 */
const COLOR_DEPTH_OPTIONS = [
  { value: 32, label: "32 位色（默认）" },
  { value: 16, label: "16 位色" },
  { value: 8, label: "8 位色" },
] as const;
const ENCODING_OPTIONS = [
  { value: "auto", label: "自动（默认）" },
  { value: "zrle", label: "ZRLE（压缩率高）" },
  { value: "hextile", label: "Hextile（占用 CPU 较少）" },
  { value: "raw", label: "Raw（占用 CPU 最少）" },
] as const;
/** colorDepth / encoding 是会话内的画质偏好：重连后自动重放给新的远端会话。 */
const colorDepth = ref(32);
const encoding = ref("auto");

/** sendQuality 把当前画质偏好下发给服务端（native VNC 会实时切换，无需重连）。 */
function sendQuality(): void {
  if (!connected.value || !client) return;
  // 服务端自定义指令：quality,<colorDepth>,<encoding>;（见 vncnative/session.go handleQuality）
  client.sendMessage("quality", String(colorDepth.value), encoding.value);
}

/** onQualityCommand 处理画质下拉菜单的选择。 */
function onQualityCommand(command: string | number | object): void {
  const value = String(command);
  if (value.startsWith("color:")) {
    const depth = Number(value.slice("color:".length));
    if ([32, 16, 8].includes(depth)) colorDepth.value = depth;
  } else if (value.startsWith("encoding:")) {
    encoding.value = value.slice("encoding:".length);
  } else {
    return;
  }
  sendQuality();
}

/** releaseClient 释放当前客户端与定时器，避免重连时泄漏。 */
function releaseClient(): void {
  // 监听必须先摘掉：重连会重新走一遍 connect，不摘就会每连一次多挂一份。
  window.removeEventListener("resize", resize);
  if (timer !== undefined) {
    window.clearInterval(timer);
    timer = undefined;
  }
  if (client) {
    client.disconnect();
    client = undefined;
  }
  tunnel = undefined;
  if (displayRef.value) displayRef.value.innerHTML = "";
  connected.value = false;
  connecting.value = false;
  connectedAt.value = 0;
  durationSeconds.value = 0;
}

/**
 * connect 建立 WS 通道并把远端画面挂到容器里。
 *
 * 票据每次现取：列表页带过来的那张 30 秒且取用即焚，刷新 / 热更新 / 重连都会作废。
 * 协议优先用地址栏上的（点 VNC 就连 VNC），没有再交给服务端探测。
 */
async function connect(): Promise<void> {
  releaseClient();
  errorMessage.value = "";
  connecting.value = true;

  try {
    const requested = props.dialogMode ? props.protocolProp : route.query.protocol;
    const issued = await MonitorAPI.getRemoteDesktopTicket(
      agentId,
      requested === "vnc" ? "vnc" : requested === "rdp" ? "rdp" : undefined
    );
    const ticketValue = issued.ticket;
    const wsPath = issued.wsPath || "/api/v1/monitor/rdp/ws";
    protocol.value = issued.protocol;
    recordingEnabled.value = issued.recording;
    const wsProtocol = window.location.protocol === "https:" ? "wss:" : "ws:";
    // 开发环境 VITE_APP_BASE_API=/dev-api，必须和 SSH 终端一样走这个前缀，
    // Vite 才会把 WS 转到 8090；直连 /api/v1/... 会被开发服务器自己掐掉。
    // WebSocketTunnel.connect 会再拼 "?" + data，所以这里的 URL 不能带查询串。
    const base = import.meta.env.VITE_APP_BASE_API || "";
    const wsUrl = `${wsProtocol}//${window.location.host}${base}${wsPath}`;

    tunnel = new Guacamole.WebSocketTunnel(wsUrl);
    // Guacamole 默认每 15 秒发一次 ping；远程桌面切换后台标签时容易误判超时，放宽到 30 秒。
    tunnel.receiveTimeout = 30000;

    client = new Guacamole.Client(tunnel);
    const display = client.getDisplay();
    displayRef.value?.appendChild(display.getElement());
    // 画面尺寸由远端 size 指令决定；用 scale 适配容器，不要对 canvas 做 CSS 缩放
    // （图层是绝对定位，max-width 会把画面裁没）。
    display.onresize = () => fitDisplay();

    client.onstatechange = (state: number) => {
      if (state === STATE_CONNECTED) {
        connected.value = true;
        connecting.value = false;
        connectedAt.value = Date.now();
        timer = window.setInterval(() => {
          durationSeconds.value = Math.floor((Date.now() - connectedAt.value) / 1000);
        }, 1000);
        resize();
        requestAnimationFrame(() => fitDisplay());
        // 新会话的服务端画质是默认值（32 位 + 自动编码），把用户已选的偏好重放一遍。
        // 只对 native VNC 有意义：RDP 走 guacd，无此自定义指令，服务端会忽略。
        if (protocol.value === "vnc") sendQuality();
      } else if (state === STATE_DISCONNECTED) {
        connecting.value = false;
        if (connected.value) {
          connected.value = false;
          if (timer !== undefined) {
            window.clearInterval(timer);
            timer = undefined;
          }
        } else if (!errorMessage.value) {
          errorMessage.value =
            protocol.value === "vnc"
              ? "远程桌面连接已断开（请确认目标机 VNC 已启动且监听地址可由 guacd 访问）"
              : "远程桌面连接已断开（请检查 RDP 用户名、密码及远程登录权限）";
        }
      }
    };

    client.onerror = (status: { message?: string }) => {
      connecting.value = false;
      errorMessage.value = status?.message || "远端拒绝连接或网络中断";
    };
    // 套接字被掐断时 Client 自己不一定改状态，遮罩会一直转。隧道错误要单独接。
    tunnel.onerror = (status: { message?: string }) => {
      connecting.value = false;
      if (!errorMessage.value) {
        errorMessage.value = status?.message || "远程桌面连接已断开";
      }
    };

    // 剪贴板互通：服务端复制的内容写入本机剪贴板。
    client.onclipboard = (stream: { onblob: (cb: (blob: Blob) => void) => void }) => {
      stream.onblob((blob: Blob) => {
        const reader = new FileReader();
        reader.onload = () => {
          const text = String(reader.result ?? "");
          if (text) void navigator.clipboard?.writeText(text).catch(() => undefined);
        };
        reader.readAsText(blob);
      });
    };

    const mouse = new Guacamole.Mouse(display.getElement());
    mouse.onmousedown =
      mouse.onmouseup =
      mouse.onmousemove =
        (state: unknown) => {
          // Client.isConnected 把 WAITING 也算已连接，此时 WebSocket 仍可能是 CONNECTING。
          if (!connected.value) return;
          // 第二个参数 true：坐标是本地缩放后的，由库换回远端像素。
          client?.sendMouseState(state, true);
        };

    // 地址、账号、密码由服务端在和 guacd 握手时注入，这里只带票据和初始分辨率。
    const { width, height } = viewportSize();
    client.connect(
      `ticket=${encodeURIComponent(ticketValue)}&width=${width}&height=${height}&dpi=96`
    );
    resize();
    window.addEventListener("resize", resize);
  } catch (error) {
    connecting.value = false;
    errorMessage.value = error instanceof Error ? error.message : "获取连接票据失败";
  }
}

/** viewportSize 取画面容器尺寸，不要用 window.innerWidth（含侧栏，VNC 会被拉成一条宽黑带）。 */
function viewportSize(): { width: number; height: number } {
  const el = displayRef.value;
  return {
    width: Math.max(640, el?.clientWidth || window.innerWidth),
    height: Math.max(480, el?.clientHeight || window.innerHeight - 120),
  };
}

/** fitDisplay 按容器铺满（cover）：等比放大，多出来的从右/下裁掉，不再留黑边。 */
function fitDisplay(): void {
  if (!client || !displayRef.value) return;
  const display = client.getDisplay();
  const dw = display.getWidth();
  const dh = display.getHeight();
  if (!dw || !dh) return;
  const { clientWidth, clientHeight } = displayRef.value;
  if (!clientWidth || !clientHeight) return;
  display.scale(Math.max(clientWidth / dw, clientHeight / dh));
}

/** resize 把容器尺寸发给远端，再按铺满缩放。TigerVNC 支持桌面大小更新。 */
function resize(): void {
  if (!client || !connected.value) return;
  const { width, height } = viewportSize();
  client.sendSize(width, height);
  fitDisplay();
}

/** reconnect 手动重连（旧票据已消费，会重新签发）。 */
async function reconnect(): Promise<void> {
  await connect();
}

/** toggleFullscreen 切换全屏显示。 */
async function toggleFullscreen(): Promise<void> {
  const body = document.querySelector(".rdp-body") as HTMLElement | null;
  if (!body) return;
  try {
    if (!document.fullscreenElement) {
      await body.requestFullscreen();
      fullscreen.value = true;
    } else {
      await document.exitFullscreen();
      fullscreen.value = false;
    }
  } catch {
    ElMessage.warning("当前浏览器不允许进入全屏");
  }
}

/** disconnectAndClose 断开会话并关闭承载窗口。 */
async function disconnectAndClose(): Promise<void> {
  const target = props.dialogMode ? "弹窗" : "标签页";
  try {
    await ElMessageBox.confirm(
      `断开后 ${agentId} 的远程桌面会话会立即结束，并关闭这个${target}。`,
      "断开连接",
      { type: "warning", confirmButtonText: "断开并关闭", cancelButtonText: "取消" }
    );
  } catch {
    return;
  }
  releaseClient();
  closeSelf();
}

/**
 * closeSelf 按当前承载方式关闭自己。
 *
 * 弹窗模式只通知宿主收起弹窗；页面模式才复用标签栏的关闭语义
 *（摘掉标签 + 清 keep-alive 缓存 + 跳回上一个标签）。
 */
function closeSelf(): void {
  if (props.dialogMode) {
    emit("close");
    return;
  }
  tagsViewStore.closeCurrentView();
}

/** leave 返回上一页/关闭弹窗（不主动断开，由组件卸载时收尾）。 */
function leave(): void {
  if (props.dialogMode) {
    emit("close");
    return;
  }
  router.back();
}

onMounted(() => {
  // 键盘桥接只建一次：它监听的是 document 级事件，放在 connect 里重建会累积监听器。
  // 回调通过 client 变量取值，因此重连后自然指向新的客户端实例。
  keyboard = new Guacamole.Keyboard(document);
  keyboard.onkeydown = (keysym: number) => {
    // 未进 STATE_CONNECTED 时不往隧道写：WAITING 阶段 WS 还在 CONNECTING。
    // 返回 false 让浏览器自己处理按键（否则会吞掉刷新/输入）。
    if (!connected.value) return false;
    client?.sendKeyEvent(1, keysym);
    return true;
  };
  keyboard.onkeyup = (keysym: number) => {
    if (!connected.value) return;
    client?.sendKeyEvent(0, keysym);
  };

  // 录像开关与连接凭据都由服务端决定：这里只负责发起连接与提示操作人。
  void connect();
});

onBeforeUnmount(() => {
  window.removeEventListener("resize", resize);
  if (keyboard) {
    keyboard.onkeydown = null;
    keyboard.onkeyup = null;
    keyboard.reset();
    keyboard = undefined;
  }
  releaseClient();
});
</script>

<style scoped>
.rdp-page {
  display: flex;
  flex-direction: column;
  height: 100%;
}
.rdp-toolbar {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 8px 16px;
  background: var(--el-bg-color);
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.rdp-toolbar__left,
.rdp-toolbar__right {
  display: flex;
  gap: 10px;
  align-items: center;
}
.rdp-host {
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.rdp-status {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.rdp-status__dot {
  width: 8px;
  height: 8px;
  background: var(--el-color-info);
  border-radius: 50%;
}
.rdp-status--connecting .rdp-status__dot {
  background: var(--el-color-warning);
}
.rdp-status--connected .rdp-status__dot {
  background: var(--el-color-success);
}
.rdp-status--failed .rdp-status__dot {
  background: var(--el-color-danger);
}
.rdp-duration {
  font-family: Consolas, "Courier New", monospace;
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.rdp-body {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
  overflow: hidden;
  background: #000;
}
/* AI 面板打开时桌面显示区缩窄（面板自身 flex-shrink:0）。 */
.rdp-display {
  position: relative;
  flex: 1;
  min-width: 0;
  height: 100%;
  overflow: hidden;
}
.rdp-body--fullscreen {
  height: 100vh;
}
.rdp-display {
  position: relative;
  width: 100%;
  height: 100%;
  overflow: hidden;
}
.rdp-display :deep(canvas) {
  outline: none;
}
.rdp-mask,
.rdp-error {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
  align-items: center;
  justify-content: center;
  color: #fff;
  background: rgb(0 0 0 / 65%);
}
.rdp-mask__icon {
  font-size: 28px;
  animation: rdp-spin 1.2s linear infinite;
}
.rdp-mask__text,
.rdp-error__title {
  margin: 0;
  font-size: 14px;
}
.rdp-error__icon {
  font-size: 32px;
  color: var(--el-color-danger);
}
.rdp-error__detail {
  max-width: 520px;
  margin: 0;
  font-size: 13px;
  line-height: 1.6;
  color: rgb(255 255 255 / 78%);
  text-align: center;
}
.rdp-info {
  position: absolute;
  bottom: 12px;
  left: 12px;
  padding: 4px 10px;
  font-size: 12px;
  color: rgb(255 255 255 / 82%);
  pointer-events: none;
  background: rgb(0 0 0 / 45%);
  border-radius: 4px;
}
.rdp-info__sep {
  margin: 0 6px;
}
@keyframes rdp-spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
