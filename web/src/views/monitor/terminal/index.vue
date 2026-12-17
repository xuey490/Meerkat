<template>
  <div class="terminal-page">
    <el-page-header class="terminal-header" @back="handleBack">
      <template #content>SSH 终端 - {{ agentId }}</template>
      <template #extra>
        <el-button type="primary" size="small" plain @click="aiVisible = true">
          <el-icon class="ai-btn-icon"><ChatDotRound /></el-icon>
          AI 助手
        </el-button>
        <el-button type="primary" size="small" plain :loading="connecting" @click="reconnect">
          重新连接
        </el-button>
        <el-dropdown trigger="click" @command="onSystemCommand">
          <el-button size="small" plain :icon="Setting">
            系统操作
            <el-icon class="el-icon--right"><ArrowDown /></el-icon>
          </el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="sftp" :icon="FolderOpened">
                SFTP 文件管理{{ sftpVisible ? "（已开启）" : "" }}
              </el-dropdown-item>
              <el-dropdown-item command="process" :icon="Monitor">
                系统进程{{ processVisible ? "（已开启）" : "" }}
              </el-dropdown-item>
              <el-dropdown-item command="ports" :icon="Connection">
                系统端口{{ portsVisible ? "（已开启）" : "" }}
              </el-dropdown-item>
              <el-dropdown-item command="services" :icon="List">
                系统服务{{ servicesVisible ? "（已开启）" : "" }}
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-dropdown trigger="click" @command="onThemeCommand">
          <el-button size="small" plain :icon="Brush">
            主题
            <el-icon class="el-icon--right"><ArrowDown /></el-icon>
          </el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item
                v-for="t in TERMINAL_THEMES"
                :key="t.key"
                :command="`theme:${t.key}`"
              >
                {{ themeKey === t.key ? "✓ " : "" }}{{ t.label }}
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-button size="small" plain :icon="SwitchButton" @click="disconnectAndClose">
          断开连接
        </el-button>
      </template>
    </el-page-header>
    <div class="terminal-body">
      <!-- 左侧主机状态：静态信息与快照来自后端已有接口（Telegraf 上报），
           仅时区/时钟走 SSH 实时采集。宽度固定、不参与 flex 伸缩。 -->
      <HostStatsPanel :agent-id="agentId" />
      <div
        ref="containerRef"
        class="terminal-container"
        :style="{ background: currentTheme.background }"
      >
        <TerminalSearchBox
          :visible="searchVisible"
          :search-addon="searchAddon"
          @close="searchVisible = false"
        />
      </div>
      <div v-show="sftpVisible" class="sftp-panel">
        <div class="sftp-toolbar">
          <el-breadcrumb separator="/" class="sftp-breadcrumb">
            <el-breadcrumb-item>
              <el-link :underline="false" @click="enterDir('/')">根目录</el-link>
            </el-breadcrumb-item>
            <el-breadcrumb-item v-for="(seg, idx) in pathSegments" :key="idx">
              <el-link :underline="false" @click="enterDir(pathUpTo(idx))">{{ seg }}</el-link>
            </el-breadcrumb-item>
          </el-breadcrumb>
          <div class="sftp-actions">
            <el-button size="small" :icon="Upload" @click="triggerUpload">上传</el-button>
            <input ref="uploadInput" type="file" style="display: none" @change="onFileSelected" />
            <el-button
              size="small"
              link
              :icon="Close"
              title="关闭 SFTP 面板"
              @click="sftpVisible = false"
            />
          </div>
        </div>

        <!-- 上传任务面板 -->
        <div v-if="uploadTask.visible" class="upload-task-panel">
          <div class="upload-task-header">
            <span class="upload-task-title">上传任务</span>
            <el-button size="small" link :icon="Close" @click="uploadTask.visible = false" />
          </div>
          <div class="upload-task-item">
            <div class="upload-task-info">
              <el-icon class="upload-task-icon"><Document /></el-icon>
              <span class="upload-task-name" :title="uploadTask.name">{{ uploadTask.name }}</span>
              <span class="upload-task-status" :class="uploadTask.status">
                {{ uploadTaskStatusText }}
              </span>
            </div>
            <el-progress
              :percentage="uploadTask.percent"
              :status="
                uploadTask.status === 'error'
                  ? 'exception'
                  : uploadTask.status === 'success'
                    ? 'success'
                    : undefined
              "
              :stroke-width="6"
            />
            <div class="upload-task-size">
              {{ formatBytes(uploadTask.loaded) }} / {{ formatBytes(uploadTask.total) }}
            </div>
          </div>
        </div>

        <el-table
          v-loading="sftpLoading"
          :data="sftpFiles"
          size="small"
          stripe
          height="calc(100% - 44px)"
          @row-click="(row: any) => onRowClick(row as SftpFileInfo)"
        >
          <el-table-column prop="name" label="名称" min-width="140" show-overflow-tooltip>
            <template #default="{ row }">
              <el-icon v-if="row.isDir" class="file-icon"><Folder /></el-icon>
              <el-icon v-else class="file-icon"><Document /></el-icon>
              <span class="file-name">{{ row.name }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="size" label="大小" width="90">
            <template #default="{ row }">{{ row.isDir ? "-" : formatBytes(row.size) }}</template>
          </el-table-column>
          <el-table-column prop="modTime" label="修改时间" width="140" />
          <el-table-column label="操作" width="140" fixed="right">
            <template #default="{ row }">
              <el-button
                v-if="isEditableFile(row.name)"
                type="primary"
                size="small"
                link
                :icon="Edit"
                title="编辑"
                @click.stop="editFile(row as SftpFileInfo)"
              />
              <el-button
                type="primary"
                size="small"
                link
                :icon="Download"
                title="下载"
                @click.stop="downloadFile(row as SftpFileInfo)"
              />
              <el-button
                type="primary"
                size="small"
                link
                :icon="Edit"
                title="重命名"
                @click.stop="renameFile(row as SftpFileInfo)"
              />
              <el-button
                type="danger"
                size="small"
                link
                :icon="Delete"
                title="删除"
                @click.stop="deleteFile(row as SftpFileInfo)"
              />
            </template>
          </el-table-column>
        </el-table>
      </div>

      <!-- 终端 AI 助手：与 SFTP 面板同层级的内嵌侧栏（v-show,无遮罩），
           打开时终端自动缩窄，关闭后恢复。 -->
      <AiPanelDrawer
        v-model:visible="aiVisible"
        kind="ssh"
        :current-session-id="aiSessionId"
        :agent-id="agentId"
      />
    </div>

    <!-- ProcessDrawer 必须留在根 div 内：页面出现第二个根节点（Fragment）后，
         <transition mode="out-in"> 无法对旧视图完成 leave，导致离开本页时下一个页面
         永远不被插入 DOM——表现为「关闭 SSH 终端标签后服务器列表全白」。 -->
    <ProcessDrawer v-model:visible="processVisible" :agent-id="agentId" :agent-label="agentId" />

    <!-- 端口与服务抽屉：数据同样由后端通过 SSH 实时查询，按需刷新 -->
    <PortsDrawer v-model:visible="portsVisible" :agent-id="agentId" :agent-label="agentId" />
    <ServicesDrawer v-model:visible="servicesVisible" :agent-id="agentId" :agent-label="agentId" />

    <CodeEditorDialog
      v-model:visible="editorVisible"
      v-model:content="editorContent"
      :agent-id="agentId"
      :file-info="editorFile"
      @saved="loadSftpList"
    />
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, computed, watch, nextTick } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ElMessage, ElMessageBox } from "element-plus";
import { ChatDotRound } from "@element-plus/icons-vue";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { ClipboardAddon } from "@xterm/addon-clipboard";
import { ImageAddon } from "@xterm/addon-image";
import { ProgressAddon } from "@xterm/addon-progress";
import { SearchAddon } from "@xterm/addon-search";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { WebLinksAddon } from "@xterm/addon-web-links";
import {
  Upload,
  Folder,
  Document,
  Download,
  Edit,
  Delete,
  Close,
  Monitor,
  SwitchButton,
  ArrowDown,
  Brush,
  Connection,
  FolderOpened,
  List,
  Setting,
} from "@element-plus/icons-vue";
import "@xterm/xterm/css/xterm.css";

import MonitorAPI from "@/api/monitor";
import type { SftpFileInfo } from "@/api/monitor";
import { AuthStorage } from "@/utils/auth";
import { useTagsViewStore } from "@/stores";
import HostStatsPanel from "./components/HostStatsPanel.vue";
import PortsDrawer from "./components/PortsDrawer.vue";
import AiPanelDrawer from "@/views/ai/chat/components/AiPanelDrawer.vue";
import ProcessDrawer from "./components/ProcessDrawer.vue";
import ServicesDrawer from "./components/ServicesDrawer.vue";
import TerminalSearchBox from "./components/TerminalSearchBox.vue";
import CodeEditorDialog from "./components/CodeEditorDialog.vue";

defineOptions({ name: "MonitorTerminal" });

const props = withDefaults(
  defineProps<{
    /** dialogMode 弹窗模式：主机与票据由宿主传入，不读路由、不操作标签页。 */
    dialogMode?: boolean;
    /** agentIdProp 弹窗模式下的主机标识。 */
    agentIdProp?: string;
    /** ticketProp 弹窗模式下的一次性票据（打开弹窗时由宿主换取）。 */
    ticketProp?: string;
  }>(),
  { dialogMode: false, agentIdProp: "", ticketProp: "" }
);
const emit = defineEmits<{ close: [] }>();

const route = useRoute();
const router = useRouter();
const tagsViewStore = useTagsViewStore();
// 弹窗模式取 props、页面模式取路由参数；两者都只在组件创建时确定一次
//（弹窗每次打开都是新实例：v-if + destroy-on-close，不存在中途切换）。
const agentId = props.dialogMode ? props.agentIdProp : String(route.params.id ?? "");
const containerRef = ref<HTMLElement>();
const connecting = ref(false);

let term: Terminal | undefined;
let socket: WebSocket | undefined;
/* 终端 AI 助手：抽屉显隐 + 当前 WS 会话主键（服务端首帧下发）。 */
const aiVisible = ref(false);
const aiSessionId = ref<number>();
let fit: FitAddon | undefined;
let searchAddon: SearchAddon | undefined;
/** 本次连接是否曾握手成功：用于区分「网关/握手失败」与「会话正常结束」。 */
let connected = false;
/** resizeObserver 观察终端容器尺寸：任何布局变化（弹窗尺寸、SFTP 面板、窗口缩放）都要重新 fit。 */
let resizeObserver: ResizeObserver | undefined;
/** 上一次 fit 时用到的容器尺寸，用于避免与 ResizeObserver 互相触发形成回环。 */
let lastFitWidth = 0;
let lastFitHeight = 0;

/* 搜索框显隐 */
const searchVisible = ref(false);
/* 代码编辑器弹窗 */
const editorVisible = ref(false);
const editorFile = ref<SftpFileInfo | undefined>();
const editorContent = ref("");

/* SFTP 状态 */
const sftpVisible = ref(false);
/* 系统进程抽屉显隐：与 SFTP 面板互不影响，可以同时打开 */
const processVisible = ref(false);
/* 系统端口 / 系统服务的抽屉显隐（各自独立，可同时打开） */
const portsVisible = ref(false);
const servicesVisible = ref(false);
const sftpLoading = ref(false);
const sftpPath = ref("/");
const sftpFiles = ref<SftpFileInfo[]>([]);
const uploadInput = ref<HTMLInputElement>();

/** onSystemCommand 处理「系统操作」下拉菜单：SFTP 为开关，其余打开对应抽屉。 */
function onSystemCommand(command: string | number | object): void {
  switch (String(command)) {
    case "sftp":
      sftpVisible.value = !sftpVisible.value;
      break;
    case "process":
      processVisible.value = true;
      break;
    case "ports":
      portsVisible.value = true;
      break;
    case "services":
      servicesVisible.value = true;
      break;
  }
}

/* 终端配色主题：背景 + 字体 + 光标 + 选区。选择持久化到 localStorage，跨会话记住。
   容器背景跟随主题（浅色主题下若保留深灰容器，四周会露出难看的深色边）。 */
interface TerminalThemePreset {
  key: string;
  label: string;
  background: string;
  foreground: string;
  cursor: string;
  cursorAccent: string;
  selectionBackground: string;
}
const TERMINAL_THEMES: TerminalThemePreset[] = [
  {
    key: "dark",
    label: "经典黑（默认）",
    background: "#0c0c0c",
    foreground: "#cccccc",
    cursor: "#ffffff",
    cursorAccent: "#0c0c0c",
    selectionBackground: "#264f78",
  },
  {
    key: "vscode",
    label: "深空灰",
    background: "#1e1e1e",
    foreground: "#d4d4d4",
    cursor: "#aeafad",
    cursorAccent: "#1e1e1e",
    selectionBackground: "#264f78",
  },
  {
    key: "light",
    label: "极简白",
    background: "#ffffff",
    foreground: "#24292e",
    cursor: "#333333",
    cursorAccent: "#ffffff",
    selectionBackground: "#add6ff",
  },
  {
    key: "solarized-dark",
    label: "Solarized 深色",
    background: "#002b36",
    foreground: "#839496",
    cursor: "#93a1a1",
    cursorAccent: "#002b36",
    selectionBackground: "#073642",
  },
  {
    key: "solarized-light",
    label: "Solarized 浅色",
    background: "#fdf6e3",
    foreground: "#657b83",
    cursor: "#657b83",
    cursorAccent: "#fdf6e3",
    selectionBackground: "#eee8d5",
  },
  {
    key: "hacker",
    label: "黑客绿",
    background: "#0a0f0a",
    foreground: "#33ff66",
    cursor: "#33ff66",
    cursorAccent: "#0a0f0a",
    selectionBackground: "#1e4d1e",
  },
];
const TERMINAL_THEME_STORAGE_KEY = "monitor-terminal-theme";

function loadStoredThemeKey(): string {
  const stored = localStorage.getItem(TERMINAL_THEME_STORAGE_KEY) ?? "";
  return TERMINAL_THEMES.some((t) => t.key === stored) ? stored : TERMINAL_THEMES[0].key;
}
const themeKey = ref(loadStoredThemeKey());
const currentTheme = computed(
  () => TERMINAL_THEMES.find((t) => t.key === themeKey.value) ?? TERMINAL_THEMES[0]
);

/** buildXtermTheme 把预设转成 xterm 的 ITheme 选项（只覆盖配色字段，ANSI 色保持默认）。 */
function buildXtermTheme(theme: TerminalThemePreset) {
  return {
    background: theme.background,
    foreground: theme.foreground,
    cursor: theme.cursor,
    cursorAccent: theme.cursorAccent,
    selectionBackground: theme.selectionBackground,
  };
}

function setTheme(key: string): void {
  const theme = TERMINAL_THEMES.find((t) => t.key === key);
  if (!theme) return;
  themeKey.value = key;
  localStorage.setItem(TERMINAL_THEME_STORAGE_KEY, key);
  if (term) term.options.theme = buildXtermTheme(theme);
}

/** onThemeCommand 处理「主题」下拉菜单：theme,<key>。 */
function onThemeCommand(command: string | number | object): void {
  setTheme(String(command).replace(/^theme:/, ""));
}

interface UploadTask {
  visible: boolean;
  name: string;
  percent: number;
  loaded: number;
  total: number;
  status: "uploading" | "success" | "error";
}
const uploadTask = ref<UploadTask>({
  visible: false,
  name: "",
  percent: 0,
  loaded: 0,
  total: 0,
  status: "uploading",
});

const uploadTaskStatusText = computed(() => {
  if (uploadTask.value.status === "success") return "上传成功";
  if (uploadTask.value.status === "error") return "上传失败";
  return "上传中";
});

const pathSegments = computed(() => {
  return sftpPath.value.split("/").filter((s) => s !== "");
});

function pathUpTo(idx: number): string {
  return "/" + pathSegments.value.slice(0, idx + 1).join("/");
}

/**
 * 拼装 WebSocket 地址：走前端基地址前缀（开发 `/dev-api`、生产 `/prod-api`），
 * 由反向代理转发到后端；https 页面自动使用 wss。
 *
 * @param ticket 一次性连接票据
 */
function buildWsUrl(ticket: string): string {
  const base = import.meta.env.VITE_APP_BASE_API || "";
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  return `${proto}//${location.host}${base}/api/v1/monitor/ssh/ws?ticket=${encodeURIComponent(ticket)}`;
}

function sendResize(): void {
  if (!fit || !socket || socket.readyState !== WebSocket.OPEN) return;
  const dims = fit.proposeDimensions();
  if (dims && dims.cols > 0 && dims.rows > 0) {
    socket.send(JSON.stringify({ type: "resize", cols: dims.cols, rows: dims.rows }));
  }
}

/** 关闭当前连接（主动关闭不触发失败提示）。 */
function closeSocket(): void {
  if (socket && socket.readyState !== WebSocket.CLOSED) {
    socket.onclose = null;
    socket.onerror = null;
    socket.close();
  }
  socket = undefined;
}

/**
 * 断开 SSH 会话并关闭当前终端。
 *
 * 与直接关掉承载窗口不同：那样 WebSocket 要等组件卸载时才被动收尾；
 * 这里先显式断开再关闭，语义与用户预期一致（按钮就叫「断开连接」）。
 */
async function disconnectAndClose(): Promise<void> {
  const target = props.dialogMode ? "弹窗" : "终端标签";
  try {
    await ElMessageBox.confirm(
      `断开后 ${agentId} 的 SSH 会话会立即结束（正在执行的远程命令将被中断），并关闭这个${target}。`,
      "断开连接",
      { type: "warning", confirmButtonText: "断开并关闭", cancelButtonText: "取消" }
    );
  } catch {
    return; // 用户取消
  }

  // 主动断开：closeSocket 会摘掉 onclose/onerror，因此不会弹出「连接已断开」的失败提示。
  closeSocket();
  connected = false;

  closeSelf();
}

/**
 * closeSelf 按当前承载方式关闭自己。
 *
 * 弹窗模式只通知宿主收起弹窗（不碰标签页体系）；页面模式才复用标签栏的关闭语义：
 * 摘掉标签 + 清 keep-alive 缓存 + 跳回上一个标签。
 */
function closeSelf(): void {
  if (props.dialogMode) {
    emit("close");
    return;
  }
  tagsViewStore.closeCurrentView();
}

/** handleBack 顶部返回按钮：弹窗模式收弹窗，页面模式退回上一页。 */
function handleBack(): void {
  if (props.dialogMode) {
    emit("close");
    return;
  }
  router.back();
}

/**
 * 建立 SSH 终端连接。
 *
 * @param reuseTicket 是否复用地址栏里的一次性票据；重连必须传 false（旧票已消费）
 */
async function connect(reuseTicket: boolean): Promise<void> {
  if (!term || connecting.value) return;
  connecting.value = true;
  connected = false;
  closeSocket();

  try {
    let ticket = props.dialogMode ? props.ticketProp : String(route.query.ticket ?? "");
    if (!reuseTicket || !ticket) {
      ticket = (await MonitorAPI.getSshTicket(agentId)).ticket;
    }
    term.write(`\r\n\x1b[36m正在连接 ${agentId} ...\x1b[0m\r\n`);

    const ws = new WebSocket(buildWsUrl(ticket));
    socket = ws;

    ws.onopen = () => {
      connected = true;
      connecting.value = false;
      term?.write("\x1b[32m已连接\x1b[0m\r\n");
      fit?.fit();
      sendResize();
    };
    ws.onmessage = (event) => {
      const data =
        typeof event.data === "string" ? event.data : new TextDecoder().decode(event.data);
      // 服务端首帧是会话标识 JSON（AI 助手面板用），不写入终端画面。
      if (!aiSessionId.value && data.startsWith("{")) {
        try {
          const frame = JSON.parse(data) as { type?: string; id?: number };
          if (frame.type === "session" && typeof frame.id === "number") {
            aiSessionId.value = frame.id;
            return;
          }
        } catch {
          /* 非会话帧，按终端输出处理 */
        }
      }
      term?.write(data);
    };
    ws.onclose = (event) => {
      connecting.value = false;
      if (connected) {
        term?.write("\r\n\x1b[33m[连接已关闭]\x1b[0m\r\n");
        return;
      }
      // 未握手成功：浏览器不暴露握手阶段的 HTTP 状态码，只能拿到 close code（1006 = 异常关闭）。
      term?.write(
        `\r\n\x1b[31m[连接失败] WebSocket 握手未成功（close code ${event.code}）\x1b[0m\r\n` +
          "\x1b[33m常见原因：\n" +
          "  1) 反向代理未透传 Upgrade / Connection 头（浏览器会报 400 或 200）；\n" +
          "  2) 票据已过期或已被使用（票据 30 秒有效、一次即焚，刷新页面请重新进入，或点右上角「重新连接」）；\n" +
          "  3) 后端未启动或端口不通。\x1b[0m\r\n"
      );
      ElMessage.error("终端连接失败，请查看终端内的排查提示");
    };
    ws.onerror = () => {
      // 统一交给 onclose 输出提示，避免重复刷屏。
    };
  } catch {
    connecting.value = false;
  }
}

/** 重新连接：旧票据已消费，需要重新签发。 */
function reconnect(): void {
  void connect(false);
}

/* SFTP 操作 */
watch(sftpVisible, (visible) => {
  if (visible && sftpFiles.value.length === 0) {
    void loadSftpList();
  }
  /* SFTP 面板显隐会改变 flex 布局，需要重新 fit */
  nextTick(() => {
    requestAnimationFrame(() => {
      fit?.fit();
      sendResize();
    });
  });
});

/* AI 助手面板显隐同样改变 flex 布局，重新 fit 终端。 */
watch(aiVisible, () => {
  nextTick(() => {
    requestAnimationFrame(() => {
      fit?.fit();
      sendResize();
    });
  });
});

async function loadSftpList() {
  if (!sftpVisible.value) return;
  sftpLoading.value = true;
  try {
    sftpFiles.value = await MonitorAPI.sftpList(agentId, sftpPath.value);
  } catch (e: any) {
    // axios 拦截器已弹出错误提示，此处仅记录，避免重复弹窗
    console.error("SFTP 列表加载失败:", e?.message || e);
  } finally {
    sftpLoading.value = false;
  }
}

function enterDir(dir: string) {
  sftpPath.value = dir;
  void loadSftpList();
}

function onRowClick(row: SftpFileInfo) {
  if (row.isDir) {
    enterDir(row.path);
  }
}

function triggerUpload() {
  uploadInput.value?.click();
}

async function onFileSelected(e: Event) {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  const remotePath = sftpPath.value.endsWith("/")
    ? sftpPath.value + file.name
    : sftpPath.value + "/" + file.name;

  uploadTask.value = {
    visible: true,
    name: file.name,
    percent: 0,
    loaded: 0,
    total: file.size,
    status: "uploading",
  };

  try {
    await MonitorAPI.sftpUpload(agentId, remotePath, file, (loaded, total) => {
      uploadTask.value.loaded = loaded;
      uploadTask.value.total = total;
      uploadTask.value.percent = Math.round((loaded / total) * 100);
    });
    uploadTask.value.status = "success";
    uploadTask.value.percent = 100;
    ElMessage.success("上传成功");
    void loadSftpList();
  } catch (err: any) {
    uploadTask.value.status = "error";
    ElMessage.error(err?.message || "上传失败");
  } finally {
    input.value = "";
  }
}

function downloadFile(row: SftpFileInfo) {
  const url = MonitorAPI.sftpDownloadUrl(agentId, row.path);
  const a = document.createElement("a");
  a.href = url;
  a.setAttribute("download", row.name);
  const token = AuthStorage.getAccessToken();
  if (token) {
    a.setAttribute("data-token", token);
  }
  // 由于下载需要 Authorization header，前端直接通过 a 标签无法携带，
  // 这里使用 fetch + blob 下载方式。
  void fetch(url, {
    headers: { Authorization: `Bearer ${token || ""}` },
  })
    .then((res) => {
      if (!res.ok) throw new Error(`${res.status}`);
      return res.blob();
    })
    .then((blob) => {
      const blobUrl = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = blobUrl;
      link.download = row.name;
      document.body.appendChild(link);
      link.click();
      document.body.removeChild(link);
      URL.revokeObjectURL(blobUrl);
    })
    .catch(() => {
      ElMessage.error("下载失败");
    });
}

async function renameFile(row: SftpFileInfo) {
  const { value } = await ElMessageBox.prompt("请输入新文件名", "重命名", {
    confirmButtonText: "确认",
    cancelButtonText: "取消",
    inputValue: row.name,
    inputPattern: /\S/,
    inputErrorMessage: "文件名不能为空",
  });
  if (!value || value === row.name) return;
  const parent = row.path.substring(0, row.path.lastIndexOf("/")) || "/";
  const newPath = parent.endsWith("/") ? parent + value : parent + "/" + value;
  try {
    await MonitorAPI.sftpRename(agentId, row.path, newPath);
    ElMessage.success("重命名成功");
    void loadSftpList();
  } catch {
    ElMessage.error("重命名失败");
  }
}

async function deleteFile(row: SftpFileInfo) {
  try {
    await ElMessageBox.confirm(`确定删除 "${row.name}" 吗？此操作不可恢复。`, "删除确认", {
      confirmButtonText: "删除",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  try {
    await MonitorAPI.sftpDelete(agentId, row.path);
    ElMessage.success("删除成功");
    void loadSftpList();
  } catch (err: any) {
    const msg = err?.response?.data?.msg || err?.message || "删除失败";
    ElMessage.error(msg);
    console.error("删除失败详情:", err);
  }
}

/** 判断文件名是否为可编辑的文本文件 */
function isEditableFile(name: string): boolean {
  const textExts = [
    ".txt",
    ".md",
    ".json",
    ".xml",
    ".yaml",
    ".yml",
    ".toml",
    ".conf",
    ".config",
    ".ini",
    ".cfg",
    ".env",
    ".sh",
    ".bash",
    ".zsh",
    ".fish",
    ".ps1",
    ".js",
    ".ts",
    ".jsx",
    ".tsx",
    ".vue",
    ".py",
    ".go",
    ".rs",
    ".java",
    ".c",
    ".cpp",
    ".h",
    ".hpp",
    ".rb",
    ".php",
    ".pl",
    ".lua",
    ".r",
    ".scala",
    ".kt",
    ".css",
    ".scss",
    ".less",
    ".sass",
    ".html",
    ".htm",
    ".svg",
    ".sql",
    ".dockerfile",
    "dockerfile",
    ".gitignore",
    ".gitattributes",
    ".properties",
    ".gradle",
    ".pom",
    ".sbt",
    ".log",
    ".csv",
    ".tsv",
  ];
  const lower = name.toLowerCase();
  return textExts.some((ext) => lower.endsWith(ext) || lower === ext.replace(".", ""));
}

async function editFile(row: SftpFileInfo) {
  try {
    const res = await MonitorAPI.sftpRead(agentId, row.path);
    editorFile.value = row;
    editorContent.value = res.content;
    editorVisible.value = true;
  } catch (err: any) {
    ElMessage.error(err?.message || "读取文件失败");
  }
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  return `${(n / 1024 / 1024 / 1024).toFixed(1)} GB`;
}

onMounted(() => {
  const container = containerRef.value;
  if (!container) return;
  term = new Terminal({
    cursorBlink: true,
    fontSize: 14,
    fontFamily: "Consolas, 'Courier New', monospace",
    scrollback: 5000,
    allowProposedApi: true,
    /* 按用户上次选择的配色创建（默认经典黑）；运行中切换走 setTheme → options.theme */
    theme: buildXtermTheme(currentTheme.value),
  });
  fit = new FitAddon();
  term.loadAddon(fit);

  /* 加载 xterm 全系 addon */
  const unicode11 = new Unicode11Addon();
  term.loadAddon(unicode11);
  term.unicode.activeVersion = "11";

  const clipboard = new ClipboardAddon();
  term.loadAddon(clipboard);

  const image = new ImageAddon();
  term.loadAddon(image);

  const progress = new ProgressAddon();
  term.loadAddon(progress);

  const webLinks = new WebLinksAddon();
  term.loadAddon(webLinks);

  searchAddon = new SearchAddon();
  term.loadAddon(searchAddon);

  term.open(container);

  term.onData((data: string) => {
    if (socket?.readyState === WebSocket.OPEN) socket.send(data);
  });

  /* Ctrl+F / Cmd+F 呼出搜索框 */
  term.attachCustomKeyEventHandler((ev: KeyboardEvent) => {
    if ((ev.ctrlKey || ev.metaKey) && ev.key === "f") {
      ev.preventDefault();
      searchVisible.value = true;
      return false;
    }
    if (ev.key === "Escape" && searchVisible.value) {
      searchVisible.value = false;
      return false;
    }
    return true;
  });

  /* 容器尺寸一变就重新 fit。
     只监听 window.resize 是不够的：弹窗尺寸变化、SFTP 面板显隐、flex 重排都会改变容器
     宽高，而这些都不触发 window 事件；何况 sendResize 只是把行列数上报后端，并不改变
     终端自身的渲染尺寸——不重新 fit，画面会一直停在旧尺寸上（表现为高度不随窗口变化）。 */
  resizeObserver = new ResizeObserver((entries) => {
    const rect = entries[0]?.contentRect;
    if (!rect) return;
    // 尺寸没变就不重复 fit：fit 会改动终端内部尺寸，无守卫时可能与观察互相触发。
    if (Math.abs(rect.width - lastFitWidth) < 1 && Math.abs(rect.height - lastFitHeight) < 1) {
      return;
    }
    lastFitWidth = rect.width;
    lastFitHeight = rect.height;
    fit?.fit();
    sendResize();
  });
  resizeObserver.observe(container);
  void connect(true);

  /* 延迟 fit：确保父容器 flex 布局完成后终端才能拿到正确尺寸 */
  requestAnimationFrame(() => {
    fit?.fit();
    sendResize();
  });
});

onBeforeUnmount(() => {
  resizeObserver?.disconnect();
  resizeObserver = undefined;
  closeSocket();
  term?.dispose();
});
</script>

<style scoped>
.terminal-page {
  display: flex;
  flex-direction: column;
  height: 100%;
  background: #000;
}
.terminal-header {
  padding: 8px 16px;
  background: #1e1e1e;
}
/* 系统操作 / 主题 是 el-dropdown 包着的按钮，不再是相邻的 .el-button 兄弟节点，
   Element Plus 的默认按钮间距失效；用 flex gap 统一补齐，并对齐居中。 */
.terminal-header :deep(.el-page-header__extra) {
  display: inline-flex;
  gap: 12px;
  align-items: center;
}
.terminal-body {
  display: flex;
  flex: 1;
  overflow: hidden;
}
.terminal-container {
  position: relative;
  flex: 1;
  padding: 8px 4px 4px;
  overflow: hidden;
}
.sftp-panel {
  display: flex;
  flex-shrink: 0;
  flex-direction: column;
  width: 420px;
  background: #141414;
  border-left: 1px solid #333;
}
.sftp-toolbar {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  border-bottom: 1px solid #333;
}
.sftp-breadcrumb {
  flex: 1;
  min-width: 0;
  font-size: 12px;
}
.sftp-breadcrumb :deep(.el-breadcrumb__inner) {
  color: #ccc;
}
.sftp-breadcrumb :deep(.el-breadcrumb__inner.is-link:hover) {
  color: #409eff;
}
.sftp-actions {
  flex-shrink: 0;
}
.file-icon {
  margin-right: 6px;
  vertical-align: middle;
  color: #909399;
}
.file-name {
  vertical-align: middle;
}
.upload-task-panel {
  padding: 12px;
  margin: 8px 12px;
  background: #1e1e1e;
  border: 1px solid #333;
  border-radius: 4px;
}
.upload-task-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
}
.upload-task-title {
  font-size: 14px;
  font-weight: 600;
  color: #fff;
}
.upload-task-item {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.upload-task-info {
  display: flex;
  gap: 8px;
  align-items: center;
  overflow: hidden;
}
.upload-task-icon {
  flex-shrink: 0;
  color: #909399;
}
.upload-task-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  color: #e0e0e0;
  white-space: nowrap;
}
.upload-task-status {
  flex-shrink: 0;
  font-size: 12px;
}
.upload-task-status.uploading {
  color: #e6a23c;
}
.upload-task-status.success {
  color: #67c23a;
}
.upload-task-status.error {
  color: #f56c6c;
}
.upload-task-size {
  font-size: 12px;
  color: #999;
}
</style>
