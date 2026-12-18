<template>
  <!-- 内嵌侧栏面板（非遮罩抽屉）：与终端/桌面同级参与 flex 布局，
       打开时主区域自动缩窄，左侧内容不变暗、不被遮挡。 -->
  <div v-show="visible" class="panel">
    <div class="panel-inner">
      <!-- 顶栏 -->
      <div class="panel-header">
        <div class="panel-title">
          <el-icon><ChatDotRound /></el-icon>
          <span>AI 助手</span>
          <el-tag v-if="modelName" size="small" type="success">{{ modelName }}</el-tag>
        </div>
        <div class="panel-actions">
          <el-tooltip content="新建会话" placement="bottom">
            <el-button size="small" text :icon="Plus" @click="newConversation" />
          </el-tooltip>
          <el-tooltip content="对话历史" placement="bottom">
            <el-button size="small" text :icon="Clock" @click="openHistory" />
          </el-tooltip>
          <el-tooltip content="清除本终端历史" placement="bottom">
            <el-button size="small" text :icon="Delete" @click="clearSessionHistory" />
          </el-tooltip>
          <el-button size="small" text :icon="Close" @click="emit('update:visible', false)" />
        </div>
      </div>

      <!-- 未配置模型引导 -->
      <div v-if="!modelName" class="model-missing">
        <span>先添加服务商并选择一个模型。</span>
        <el-button size="small" @click="goProviderSettings">设置模型</el-button>
      </div>

      <!-- 消息区 -->
      <div ref="listRef" class="panel-body">
        <div v-if="!messages.length" class="panel-empty">
          <div class="empty-icon">🤖</div>
          <div class="empty-title">就这个{{ kind === "vnc" ? "桌面" : "终端" }}提问</div>
          <div class="empty-sub">
            助手能看到{{
              kind === "vnc" ? "屏幕画面" : "屏幕上的内容"
            }};在代理模式下,它还可以替你执行操作。
          </div>
          <div class="empty-suggestions">
            <button
              v-for="s in suggestions"
              :key="s"
              class="suggestion"
              type="button"
              @click="send(s)"
            >
              <span>{{ s }}</span>
              <el-icon><ArrowRight /></el-icon>
            </button>
          </div>
        </div>

        <template v-for="(msg, i) in messages" :key="i">
          <!-- 用户消息 -->
          <div v-if="msg.role === 'user'" class="msg msg-user">{{ msg.content }}</div>

          <!-- 审批卡片 -->
          <div v-else-if="msg.role === 'approval'" class="msg msg-approval">
            <div class="approval-head">
              <el-tag type="warning" size="small">需要批准 · {{ msg.approval.level }}</el-tag>
              <span class="approval-target">{{ msg.approval.target }}</span>
            </div>
            <div class="approval-summary">{{ msg.approval.summary }}</div>
            <div v-if="msg.approval.reasons?.length" class="approval-reasons">
              <div v-for="r in msg.approval.reasons" :key="r">· {{ r }}</div>
            </div>
            <div v-if="msg.approval.state === 'pending'" class="approval-actions">
              <el-button size="small" type="primary" @click="decide(true, msg)">批准执行</el-button>
              <el-button size="small" @click="decide(false, msg)">拒绝</el-button>
            </div>
            <div v-else class="approval-state">
              {{ msg.approval.state === "approved" ? "已批准" : "已拒绝" }}
            </div>
          </div>

          <!-- 工具卡片 -->
          <div v-else-if="msg.role === 'tool'" class="msg msg-tool">
            <div class="tool-head" @click="msg.open = !msg.open">
              <span class="tool-icon">{{ msg.isError ? "⚠" : "⚙" }}</span>
              <span class="tool-name">{{ toolLabel(msg.tool) }}</span>
              <span class="tool-summary">{{ toolShort(msg) }}</span>
              <el-icon class="tool-chevron" :class="{ open: msg.open }"><ArrowDown /></el-icon>
            </div>
            <pre v-show="msg.open" class="tool-body">{{ msg.content }}</pre>
          </div>

          <!-- 助手回答 -->
          <div v-else class="msg msg-assistant">
            <div v-if="msg.reasoning" class="reasoning">{{ msg.reasoning }}</div>
            <div class="answer" v-html="renderMarkdown(msg.content)" />
          </div>
        </template>

        <div v-if="streaming && !assistantVisible" class="msg msg-assistant">
          <div class="thinking-dots">
            <span />
            <span />
            <span />
          </div>
        </div>
      </div>

      <!-- 底部输入区 -->
      <div class="panel-footer">
        <div class="footer-row">
          <el-select
            v-model="selectedSession"
            size="small"
            class="session-select"
            :disabled="streaming || sessions.length <= 1"
          >
            <el-option
              v-for="s in sessions"
              :key="s.id"
              :label="s.id.replace(':', ' · ') + (s.username ? ` (${s.username})` : '')"
              :value="s.sessionId"
            />
          </el-select>
          <el-radio-group v-model="mode" size="small">
            <el-radio-button value="ask">问答</el-radio-button>
            <el-radio-button value="agent">代理</el-radio-button>
          </el-radio-group>
        </div>
        <div v-if="mode === 'ask'" class="mode-hint">
          问答模式只回答问题;要执行命令请切换到代理模式。
        </div>
        <div v-else-if="autoUpTo === 'god'" class="mode-hint mode-god">
          上帝模式:AI 将自动执行命令,不再弹出审批确认(极高危命令与安全护栏仍会拦截)。
        </div>
        <div v-else class="mode-hint mode-agent">
          代理模式:不超过「{{ riskLabel }}」风险的命令自动执行,更高风险会先询问。
        </div>
        <div class="input-row">
          <el-input
            v-model="draft"
            type="textarea"
            :rows="4"
            resize="none"
            :placeholder="streaming ? '助手正在回答…' : '输入问题,Enter 发送,Shift+Enter 换行'"
            :disabled="streaming || !modelName || !selectedSession"
            @keydown.enter="onEnter"
          />
          <el-button
            v-if="!streaming"
            type="primary"
            class="send-btn"
            :icon="Promotion"
            :disabled="!draft.trim() || !modelName || !selectedSession"
            @click="send()"
          />
          <el-button v-else type="warning" class="send-btn" :icon="CircleClose" @click="stopRun" />
        </div>
      </div>
    </div>

    <!-- 对话历史弹窗：会话列表（分页）→ 消息明细（分页） -->
    <el-dialog v-model="historyVisible" title="对话历史" width="560px" append-to-body>
      <template v-if="!historyDetail">
        <!-- 过滤栏：按机器 Agent ID / 会话类型 -->
        <div class="history-filter">
          <el-input
            v-model="historyAgent"
            size="small"
            clearable
            placeholder="按机器 Agent ID 过滤,留空查看全部"
            @keyup.enter="searchHistory"
          />
          <el-select v-model="historyKind" size="small" class="history-kind">
            <el-option label="全部类型" value="" />
            <el-option label="SSH" value="ssh" />
            <el-option label="VNC" value="vnc" />
          </el-select>
          <el-button size="small" type="primary" :icon="Search" @click="searchHistory">
            查询
          </el-button>
        </div>

        <!-- 会话列表 -->
        <div v-loading="historyLoading" class="history-list">
          <div
            v-for="s in historySessions"
            :key="s.sessionKey"
            class="history-item"
            @click="openHistorySession(s)"
          >
            <div class="history-item-head">
              <el-tag size="small" :type="s.sessionKind === 'vnc' ? 'warning' : 'primary'">
                {{ s.sessionKind.toUpperCase() }}
              </el-tag>
              <span class="history-agent" :title="s.agentId">{{ s.agentId || "未知机器" }}</span>
              <span class="history-time">{{ formatTime(s.lastAt) }}</span>
            </div>
            <div class="history-preview" :title="s.preview">{{ s.preview || "(无用户提问)" }}</div>
            <div class="history-meta">
              {{ s.messageCount }} 条消息 · 会话 {{ s.sessionKey.replace(":", " #") }}
            </div>
          </div>
          <div v-if="!historyLoading && !historySessions.length" class="history-empty">
            暂无对话历史
          </div>
        </div>

        <!-- 会话分页 -->
        <div class="history-pagination">
          <el-pagination
            v-model:current-page="historyPage"
            :page-size="historyPageSize"
            :total="historyTotal"
            :pager-count="5"
            layout="prev, pager, next"
            small
            @current-change="loadHistorySessions"
          />
        </div>
      </template>

      <template v-else>
        <!-- 消息明细视图 -->
        <div class="history-detail-head">
          <el-button size="small" :icon="Back" @click="closeHistoryDetail">返回列表</el-button>
          <span class="history-detail-title">
            {{ historyDetail.agentId || "未知机器" }} · 会话
            {{ historyDetail.sessionKey.replace(":", " #") }}
          </span>
          <el-button
            size="small"
            type="primary"
            plain
            class="history-export"
            @click="exportHistory(historyDetail.sessionKey)"
          >
            导出 HTML
          </el-button>
        </div>
        <div v-loading="historyMsgLoading" class="history-msgs">
          <template v-for="m in historyMsgs" :key="m.id">
            <div v-if="m.role === 'user'" class="msg msg-user">{{ m.content }}</div>
            <div v-else-if="m.role === 'assistant'" class="msg msg-assistant">
              <div class="answer" v-html="renderMarkdown(m.content)" />
            </div>
            <div v-else class="history-tool">{{ m.content }}</div>
          </template>
          <div v-if="!historyMsgLoading && !historyMsgs.length" class="history-empty">
            该会话暂无消息
          </div>
        </div>
        <div class="history-pagination">
          <el-pagination
            v-model:current-page="historyMsgPage"
            :page-size="historyMsgPageSize"
            :total="historyMsgTotal"
            :pager-count="5"
            layout="prev, pager, next"
            small
            @current-change="loadHistoryMessages"
          />
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, watch } from "vue";
import { useRouter } from "vue-router";
import {
  ArrowDown,
  ArrowRight,
  Back,
  ChatDotRound,
  CircleClose,
  Clock,
  Close,
  Delete,
  Plus,
  Promotion,
  Search,
} from "@element-plus/icons-vue";
import { ElMessage, ElMessageBox } from "element-plus";
import AiAPI from "@/api/ai";
import type {
  AiChatEvent,
  AiChatHistoryMessage,
  AiChatSessionSummary,
  AiRiskLevel,
  AiTerminalSession,
} from "@/api/ai";
import {
  approveChatRun,
  cancelChatRun,
  exportChatSession,
  startChatRun,
  streamChatRun,
} from "@/api/ai/chat-stream";
import { renderMarkdown } from "../../provider/markdown";

defineOptions({ name: "AiPanelDrawer" });

const props = withDefaults(
  defineProps<{
    visible: boolean;
    /** 会话类型 ssh / vnc。 */
    kind?: "ssh" | "vnc";
    /** 当前页面绑定的会话主键（终端页 WS 首帧下发）。 */
    currentSessionId?: number | null;
    /** 目标资产 ID（提示用）。 */
    agentId?: string;
  }>(),
  { kind: "ssh", currentSessionId: null, agentId: "" }
);

const emit = defineEmits<{ (e: "update:visible", v: boolean): void }>();

const router = useRouter();

// ---------------- 模型状态 ----------------
const modelName = ref("");
const riskLabel = ref("低");
/** 无需确认直接执行的风险上限原值（god = 上帝模式）。 */
const autoUpTo = ref<AiRiskLevel>("low");
const maxSteps = ref(30);

async function loadModelStatus() {
  try {
    const data = await AiAPI.chatModels();
    const providerId = Number(data.defaultProvider);
    const provider = data.providers.find((p) => p.id === providerId);
    modelName.value = provider && data.defaultModel ? `${provider.name}/${data.defaultModel}` : "";
    const map: Record<string, string> = { low: "低", medium: "中", high: "高", god: "上帝模式" };
    autoUpTo.value = data.autoUpTo ?? "low";
    riskLabel.value = map[data.autoUpTo] ?? "低";
    maxSteps.value = Number(data.maxSteps) || 30;
  } catch {
    modelName.value = "";
  }
}

function goProviderSettings() {
  router.push("/ai/provider");
}

// ---------------- 会话目标 ----------------
const sessions = ref<AiTerminalSession[]>([]);
const selectedSession = ref<number>();

async function loadSessions() {
  try {
    const { list } = await AiAPI.terminalSessionsKind(props.kind);
    sessions.value = list ?? [];
    if (
      props.currentSessionId &&
      sessions.value.some((s) => s.sessionId === props.currentSessionId)
    ) {
      selectedSession.value = props.currentSessionId;
    } else if (sessions.value.length) {
      // 终端页有首帧会话号时已精确绑定；VNC 页取最新打开的会话（列表末位）。
      selectedSession.value = sessions.value[sessions.value.length - 1].sessionId;
    } else if (props.currentSessionId) {
      selectedSession.value = props.currentSessionId;
    }
  } catch {
    sessions.value = [];
  }
}

// ---------------- 对话状态 ----------------
interface ToolMsg {
  role: "tool";
  tool: string;
  content: string;
  isError: boolean;
  open: boolean;
}
interface ApprovalMsg {
  role: "approval";
  approval: {
    id: string;
    tool: string;
    command?: string;
    summary: string;
    target: string;
    level: string;
    reasons?: string[];
    state: "pending" | "approved" | "declined";
  };
}
interface ChatMsg {
  role: "user" | "assistant";
  content: string;
  reasoning?: string;
}
type Msg = ChatMsg | ToolMsg | ApprovalMsg;

const messages = ref<Msg[]>([]);
const draft = ref("");
const mode = ref<"ask" | "agent">("ask");
const streaming = ref(false);
const assistantVisible = ref(false);
const listRef = ref<HTMLElement>();
let abort: AbortController | undefined;
let runId = "";

/**
 * 建议提示词池：SSH 会话 8 条（3 条基础排障 + 5 条性能/告警分析），VNC 3 条。
 * 每次打开抽屉随机抽 5 条展示，避免固定三条看腻也让更多场景被发现。
 */
const SSH_SUGGESTION_POOL = [
  "解释最近的报错并告诉我怎么修复",
  "这里什么占用了最多磁盘空间?",
  "看看哪些进程在监听哪些端口",
  "分析近 1 小时 CPU 峰值",
  "检查告警规则是否合理",
  "分析当前系统负载",
  "诊断高内存占用",
  "生成今日性能报告",
];
const VNC_SUGGESTION_POOL = [
  "看看当前屏幕上是什么页面",
  "帮我打开任务管理器",
  "这个界面报错是什么原因?",
];
/** SUGGESTION_COUNT 每次展示的建议条数（池不足时全量展示）。 */
const SUGGESTION_COUNT = 5;

const suggestions = ref<string[]>([]);

/** shuffleSuggestions 按会话类型随机抽取建议词。 */
function shuffleSuggestions(): void {
  const pool = props.kind === "vnc" ? VNC_SUGGESTION_POOL : SSH_SUGGESTION_POOL;
  suggestions.value = [...pool].sort(() => Math.random() - 0.5).slice(0, SUGGESTION_COUNT);
}

watch(assistantVisible, (visible) => {
  if (visible) shuffleSuggestions();
});
// 首次渲染也抽一次：抽屉已打开的挂载场景（如刷新页面）不至于空列表。
shuffleSuggestions();

function toolLabel(tool?: string) {
  const map: Record<string, string> = {
    terminal_exec: "执行命令",
    terminal_read: "读取终端",
    terminal_send: "发送输入",
    list_sessions: "查询会话",
    host_resources: "查询监控指标",
    desktop_screenshot: "截取屏幕",
    desktop_act: "桌面操作",
    list_agents: "主机列表",
    query_alerts: "查询告警",
    query_metrics: "查询指标",
    query_services: "服务探测",
    security_status: "本机安全",
    agents_security: "多机安全",
    sys_overview: "系统总览",
    list_processes: "进程列表",
    list_ports: "端口列表",
    list_disks: "磁盘列表",
    list_network: "网络接口",
    list_services: "服务列表",
    dir_usage: "目录体积",
    read_file: "读文件",
    search_logs: "搜日志",
    clean_temp: "清理临时文件",
    truncate_log: "截断日志",
    freeze_process: "冻结进程",
    resume_process: "恢复进程",
    kill_process: "结束进程",
    write_file: "写文件",
    delete_path: "删除文件",
    compress_dir: "压缩归档",
    modify_sshd: "修改 SSH 配置",
  };
  return map[tool ?? ""] ?? tool ?? "工具";
}

function toolShort(msg: ToolMsg) {
  if (msg.tool === "terminal_exec" || msg.tool === "desktop_act") {
    return msg.isError ? "失败" : "完成";
  }
  return msg.isError ? "失败" : "完成";
}

function toolCommandFromArgs(args?: string): string {
  try {
    const parsed = args ? (JSON.parse(args) as Record<string, unknown>) : {};
    if (typeof parsed.command === "string") return parsed.command;
    if (typeof parsed.action === "string") return parsed.action;
  } catch {
    /* 忽略 */
  }
  return "";
}

function scrollBottom() {
  void nextTick(() => {
    if (listRef.value) listRef.value.scrollTop = listRef.value.scrollHeight;
  });
}

function onEnter(e: Event | KeyboardEvent) {
  if (e instanceof KeyboardEvent && e.shiftKey) return;
  e.preventDefault();
  if (!streaming.value) send();
}

async function send(preset?: string) {
  const question = (preset ?? draft.value).trim();
  if (!question || streaming.value || !selectedSession.value) return;
  if (preset) draft.value = "";
  else draft.value = "";
  messages.value.push({ role: "user", content: question });
  streaming.value = true;
  assistantVisible.value = false;
  scrollBottom();

  try {
    runId = await startChatRun({
      kind: props.kind,
      sessionId: selectedSession.value,
      mode: mode.value,
      question,
    });
    abort = new AbortController();
    await streamChatRun(runId, (ev: AiChatEvent) => handleEvent(ev), abort.signal);
  } catch (e) {
    const text = e instanceof Error ? e.message : String(e);
    if (text !== "The user aborted a request." && !text.includes("abort")) {
      messages.value.push({ role: "assistant", content: `**出错了**: ${text}` });
    }
  } finally {
    streaming.value = false;
    assistantVisible.value = false;
    abort = undefined;
    scrollBottom();
  }
}

/** 把事件流折叠进消息列表：文本增量合并到最后一条助手消息。 */
function handleEvent(ev: AiChatEvent) {
  switch (ev.type) {
    case "text": {
      const last = messages.value[messages.value.length - 1];
      if (last && last.role === "assistant") {
        last.content += ev.text ?? "";
      } else {
        messages.value.push({ role: "assistant", content: ev.text ?? "" });
      }
      assistantVisible.value = true;
      scrollBottom();
      break;
    }
    case "reasoning": {
      const last = messages.value[messages.value.length - 1];
      if (last && last.role === "assistant") {
        last.reasoning = (last.reasoning ?? "") + (ev.text ?? "");
      } else {
        messages.value.push({ role: "assistant", content: "", reasoning: ev.text ?? "" });
        assistantVisible.value = true;
      }
      break;
    }
    case "tool_start":
      messages.value.push({
        role: "tool",
        tool: ev.tool ?? "",
        content: `参数: ${ev.args ?? "{}"}`,
        isError: false,
        open: false,
      });
      scrollBottom();
      break;
    case "tool_done": {
      const tool = ev.tool ?? "";
      // 补充执行详情到对应工具卡片（terminal_exec 显示命令本身）。
      const card = [...messages.value].reverse().find((m) => m.role === "tool");
      if (card && card.role === "tool") {
        card.isError = !!ev.isError;
        const command =
          toolCommandFromArgs(card.content.replace(/^参数: /, "") || "null") || undefined;
        const commandText = command ? `\n命令: ${command}` : "";
        card.content = `结果${ev.isError ? "(失败)" : ""}:${commandText}\n${ev.text ?? ""}`;
        card.open = ev.isError || /exit|命令|错误/.test(ev.text ?? "");
      }
      if (tool === "desktop_screenshot" && !ev.isError) {
        // 截图结果图像在服务端已附加给模型；面板上仅提示。
      }
      scrollBottom();
      break;
    }
    case "approval_request":
      if (ev.request) {
        messages.value.push({
          role: "approval",
          approval: { ...ev.request, state: "pending" },
        });
        scrollBottom();
      }
      break;
    case "done":
      break;
    case "error":
      messages.value.push({ role: "assistant", content: `**出错了**: ${ev.text ?? "未知错误"}` });
      scrollBottom();
      break;
  }
}

async function decide(approved: boolean, msg: ApprovalMsg) {
  msg.approval.state = approved ? "approved" : "declined";
  await approveChatRun(runId, approved);
}

async function stopRun() {
  abort?.abort();
  if (runId) {
    try {
      await cancelChatRun(runId);
    } catch {
      /* 忽略 */
    }
  }
  streaming.value = false;
}

function newConversation() {
  messages.value = [];
}

async function clearSessionHistory() {
  try {
    await ElMessageBox.confirm("将删除该终端保存的助手对话,确定清除?", "清除历史", {
      type: "warning",
    });
  } catch {
    return;
  }
  const key = `${props.kind}:${selectedSession.value ?? ""}`;
  const { removed } = await AiAPI.clearHistory(key);
  messages.value = [];
  ElMessage.success(`已清除 ${removed} 条历史`);
}

// ---------------- 对话历史弹窗 ----------------
const historyVisible = ref(false);
const historyAgent = ref("");
const historyKind = ref("");
const historyPage = ref(1);
const historyPageSize = 10;
const historyTotal = ref(0);
const historySessions = ref<AiChatSessionSummary[]>([]);
const historyLoading = ref(false);

/** 明细视图（null = 显示会话列表）。 */
const historyDetail = ref<AiChatSessionSummary | null>(null);
const historyMsgPage = ref(1);
const historyMsgPageSize = 50;
const historyMsgTotal = ref(0);
const historyMsgs = ref<AiChatHistoryMessage[]>([]);
const historyMsgLoading = ref(false);

/** openHistory 打开弹窗：默认带上当前机器的 Agent ID 过滤。 */
function openHistory() {
  historyVisible.value = true;
  historyDetail.value = null;
  historyAgent.value = props.agentId ?? "";
  historyKind.value = "";
  searchHistory();
}

/** searchHistory 回到第一页重新查询会话列表。 */
function searchHistory() {
  historyPage.value = 1;
  void loadHistorySessions();
}

/** loadHistorySessions 拉取会话汇总分页。 */
async function loadHistorySessions() {
  historyLoading.value = true;
  try {
    const data = await AiAPI.chatSessions({
      agentId: historyAgent.value.trim() || undefined,
      kind: historyKind.value || undefined,
      pageNum: historyPage.value,
      pageSize: historyPageSize,
    });
    historySessions.value = data.list ?? [];
    historyTotal.value = data.total ?? 0;
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : "查询对话历史失败");
  } finally {
    historyLoading.value = false;
  }
}

/** openHistorySession 进入某会话的消息明细。 */
function openHistorySession(s: AiChatSessionSummary) {
  historyDetail.value = s;
  historyMsgPage.value = 1;
  void loadHistoryMessages();
}

/** loadHistoryMessages 拉取明细消息分页（正序）。 */
async function loadHistoryMessages() {
  if (!historyDetail.value) return;
  historyMsgLoading.value = true;
  try {
    const data = await AiAPI.chatMessages({
      sessionKey: historyDetail.value.sessionKey,
      pageNum: historyMsgPage.value,
      pageSize: historyMsgPageSize,
    });
    historyMsgs.value = data.list ?? [];
    historyMsgTotal.value = data.total ?? 0;
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : "查询对话消息失败");
  } finally {
    historyMsgLoading.value = false;
  }
}

/** closeHistoryDetail 返回会话列表（顺带刷新，反映最新消息数）。 */
function closeHistoryDetail() {
  historyDetail.value = null;
  void loadHistorySessions();
}

/** exportHistory 把该会话的历史导出为自包含单文件 HTML（后端渲染，浏览器下载）。 */
async function exportHistory(sessionKey: string) {
  try {
    await exportChatSession(sessionKey);
    ElMessage.success("已导出");
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : "导出失败");
  }
}

/** formatTime 时间短格式（与 AI 服务商页一致）。 */
function formatTime(value: string): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString("zh-CN", { hour12: false });
}

watch(
  () => props.visible,
  (visible) => {
    if (visible) {
      void loadModelStatus();
      void loadSessions();
    }
  },
  { immediate: true }
);

watch(
  () => props.currentSessionId,
  (id) => {
    if (id && !selectedSession.value) selectedSession.value = id;
  }
);

onBeforeUnmount(() => abort?.abort());
</script>

<style scoped>
/* 根面板：与终端/桌面同层级的固定宽度侧栏（flex 兄弟节点），不产生遮罩。 */
.panel {
  display: flex;
  flex-shrink: 0;
  flex-direction: column;
  width: 440px;
  height: 100%;
  overflow: hidden;
  background: var(--el-bg-color);
  border-left: 1px solid var(--el-border-color-lighter);
}

.panel-inner {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.panel-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.panel-title {
  display: flex;
  gap: 6px;
  align-items: center;
  font-weight: 600;
}

.panel-actions {
  display: flex;
  align-items: center;
}

.model-missing {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 12px;
  margin: 12px 14px 0;
  font-size: 13px;
  background: var(--el-fill-color-light);
  border-radius: 8px;
}

.panel-body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
  padding: 14px;
  overflow-y: auto;
}

.panel-empty {
  padding: 60px 8px 0;
  text-align: center;
}

.empty-icon {
  font-size: 34px;
}

.empty-title {
  margin-top: 10px;
  font-size: 16px;
  font-weight: 700;
}

.empty-sub {
  margin-top: 6px;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.empty-suggestions {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 22px;
}

.suggestion {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  padding: 12px 14px;
  font-size: 13px;
  text-align: left;
  cursor: pointer;
  background: var(--el-fill-color-blank);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 10px;
  transition: background 0.15s;
}

.suggestion:hover {
  background: var(--el-fill-color-light);
}

.msg {
  max-width: 100%;
  font-size: 13px;
  line-height: 1.6;
}

.msg-user {
  align-self: flex-end;
  max-width: 85%;
  padding: 8px 12px;
  word-break: break-word;
  white-space: pre-wrap;
  background: var(--el-color-primary-light-9);
  border-radius: 12px 12px 2px 12px;
}

.msg-assistant {
  align-self: stretch;
}

.answer {
  word-break: break-word;
}

/* ---------------- markdown 渲染样式 ----------------
   v-html 注入的内容不带 scoped 标记，必须用 :deep() 穿透。 */
.answer :deep(.md-p) {
  margin: 0 0 8px;
}

.answer :deep(> .md-p:last-child) {
  margin-bottom: 0;
}

.answer :deep(.md-h) {
  margin: 10px 0 6px;
  font-weight: 600;
  line-height: 1.4;
}

.answer :deep(> .md-h:first-child) {
  margin-top: 0;
}

.answer :deep(h1.md-h) {
  font-size: 16px;
}

.answer :deep(h2.md-h) {
  font-size: 15px;
}

.answer :deep(h3.md-h) {
  font-size: 14px;
}

.answer :deep(h4.md-h),
.answer :deep(h5.md-h),
.answer :deep(h6.md-h) {
  font-size: 13px;
}

.answer :deep(.md-list) {
  padding-left: 20px;
  margin: 0 0 8px;
}

.answer :deep(.md-list .md-list) {
  margin: 2px 0;
}

.answer :deep(li) {
  margin: 2px 0;
}

.answer :deep(.md-table) {
  display: block;
  max-width: 100%;
  margin: 0 0 8px;
  overflow-x: auto;
  font-size: 12px;
  border-collapse: collapse;
}

.answer :deep(.md-table th),
.answer :deep(.md-table td) {
  padding: 4px 8px;
  text-align: left;
  border: 1px solid var(--el-border-color-lighter);
}

.answer :deep(.md-table th) {
  font-weight: 600;
  white-space: nowrap;
  background: var(--el-fill-color-light);
}

.answer :deep(.md-quote) {
  padding: 6px 10px;
  margin: 0 0 8px;
  color: var(--el-text-color-regular);
  background: var(--el-fill-color-light);
  border-left: 3px solid var(--el-color-primary-light-5);
  border-radius: 0 6px 6px 0;
}

.answer :deep(.md-quote .md-p) {
  margin: 0;
}

.answer :deep(.md-hr) {
  margin: 10px 0;
  border: none;
  border-top: 1px solid var(--el-border-color-lighter);
}

.answer :deep(.md-code) {
  position: relative;
  padding: 10px 12px;
  margin: 0 0 8px;
  overflow-x: auto;
  font-family: Consolas, "Courier New", monospace;
  font-size: 12px;
  line-height: 1.5;
  white-space: pre;
  background: var(--el-fill-color-light);
  border-radius: 6px;
}

.answer :deep(.md-lang) {
  display: block;
  margin-bottom: 4px;
  font-size: 11px;
  color: var(--el-text-color-secondary);
}

.answer :deep(code.md-inline) {
  padding: 1px 5px;
  font-family: Consolas, "Courier New", monospace;
  font-size: 12px;
  color: var(--el-color-primary);
  background: var(--el-fill-color-light);
  border-radius: 4px;
}

.answer :deep(a) {
  color: var(--el-color-primary);
}

.answer :deep(pre.md-code code) {
  padding: 0;
  color: inherit;
  background: none;
}

.reasoning {
  padding: 6px 10px;
  margin-bottom: 6px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  white-space: pre-wrap;
  border-left: 3px solid var(--el-border-color);
}

.msg-tool {
  overflow: hidden;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 8px;
}

.tool-head {
  display: flex;
  gap: 6px;
  align-items: center;
  padding: 7px 10px;
  font-size: 12px;
  cursor: pointer;
  background: var(--el-fill-color-lighter);
}

.tool-name {
  font-weight: 600;
}

.tool-summary {
  flex: 1;
  color: var(--el-text-color-secondary);
  text-align: right;
}

.tool-chevron {
  transition: transform 0.15s;
}

.tool-chevron.open {
  transform: rotate(180deg);
}

.tool-body {
  max-height: 260px;
  padding: 8px 10px;
  margin: 0;
  overflow-y: auto;
  font-family: var(--el-font-family, monospace);
  font-size: 12px;
  word-break: break-all;
  white-space: pre-wrap;
}

.msg-approval {
  padding: 10px 12px;
  background: var(--el-color-warning-light-9);
  border: 1px solid var(--el-color-warning-light-5);
  border-radius: 8px;
}

.approval-head {
  display: flex;
  gap: 8px;
  align-items: center;
}

.approval-target {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.approval-summary {
  margin-top: 6px;
  font-weight: 600;
  word-break: break-all;
}

.approval-reasons {
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.approval-actions {
  display: flex;
  gap: 8px;
  margin-top: 8px;
}

.approval-state {
  margin-top: 6px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.panel-footer {
  padding: 12px 12px 20px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.footer-row {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
}

.session-select {
  flex: 1;
  min-width: 0;
}

.mode-hint {
  margin-top: 6px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.mode-hint.mode-agent {
  color: var(--el-color-warning);
}

.mode-hint.mode-god {
  font-weight: 600;
  color: var(--el-color-danger);
}

.input-row {
  display: flex;
  gap: 8px;
  align-items: flex-end;
  margin-top: 8px;
}

.send-btn {
  width: 40px;
  height: 40px;
}

.thinking-dots {
  display: inline-flex;
  gap: 4px;
}

.thinking-dots span {
  width: 6px;
  height: 6px;
  background: var(--el-text-color-placeholder);
  border-radius: 50%;
  animation: ai-blink 1.2s infinite ease-in-out;
}

.thinking-dots span:nth-child(2) {
  animation-delay: 0.2s;
}

.thinking-dots span:nth-child(3) {
  animation-delay: 0.4s;
}

@keyframes ai-blink {
  0%,
  80%,
  100% {
    opacity: 0.25;
  }
  40% {
    opacity: 1;
  }
}

/* ---------------- 对话历史弹窗 ---------------- */
.history-filter {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 10px;
}

.history-filter .el-input {
  flex: 1;
}

.history-kind {
  flex-shrink: 0;
  width: 96px;
}

.history-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 160px;
  max-height: 420px;
  overflow-y: auto;
}

.history-item {
  padding: 8px 10px;
  cursor: pointer;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 8px;
  transition: background 0.15s;
}

.history-item:hover {
  background: var(--el-fill-color-light);
}

.history-item-head {
  display: flex;
  gap: 8px;
  align-items: center;
}

.history-agent {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.history-time {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.history-preview {
  margin-top: 5px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  color: var(--el-text-color-regular);
  white-space: nowrap;
}

.history-meta {
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.history-empty {
  padding: 40px 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
  text-align: center;
}

.history-pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 10px;
}

.history-detail-head {
  display: flex;
  gap: 10px;
  align-items: center;
  margin-bottom: 10px;
}

.history-export {
  margin-left: auto;
}

.history-detail-title {
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
}

.history-msgs {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 160px;
  max-height: 420px;
  overflow-y: auto;
}

.history-tool {
  align-self: center;
  max-width: 90%;
  padding: 4px 10px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  word-break: break-word;
  white-space: pre-wrap;
  background: var(--el-fill-color-lighter);
  border-radius: 6px;
}
</style>
