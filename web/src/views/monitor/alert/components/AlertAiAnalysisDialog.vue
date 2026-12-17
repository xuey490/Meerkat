<template>
  <!-- append-to-body：详情抽屉里也会打开本弹窗，必须挂在 body 下才能盖住抽屉遮罩 -->
  <el-dialog
    :model-value="modelValue"
    title="AI 告警分析"
    width="720px"
    append-to-body
    :close-on-click-modal="false"
    @update:model-value="handleVisibleChange"
    @open="onOpen"
    @closed="reset"
  >
    <div ref="bodyRef" v-loading="starting" class="analysis-body">
      <!-- 对话区：逐条渲染历史报告与本次会话的问答 -->
      <template v-if="turns.length">
        <div v-for="(turn, i) in turns" :key="i" class="turn" :class="`turn-${turn.role}`">
          <div v-if="turn.meta" class="turn-meta">{{ turn.meta }}</div>
          <!-- 追问的用户消息：纯文本浅色块 -->
          <div v-if="turn.role === 'user'" class="user-question">{{ turn.text }}</div>
          <template v-else>
            <div v-if="turn.reasoning" class="reasoning">{{ turn.reasoning }}</div>
            <div v-if="turn.text" class="answer" v-html="renderMarkdown(turn.text)" />
            <div v-else-if="turn.streaming" class="thinking-dots">
              <span />
              <span />
              <span />
            </div>
          </template>
        </div>
      </template>

      <!-- 出错提示：未配置模型时给「去设置」引导 -->
      <el-alert
        v-if="errorText"
        type="error"
        :closable="false"
        show-icon
        class="analysis-error"
        title="分析失败"
      >
        <div class="error-line">{{ errorText }}</div>
        <el-button
          v-if="/服务商|模型/.test(errorText)"
          size="small"
          type="primary"
          plain
          @click="goProviderSettings"
        >
          去设置模型
        </el-button>
      </el-alert>

      <!-- 空态（打开时自动发起；此处为载入失败/无报告的兜底） -->
      <div v-if="!turns.length && !streaming && !errorText && !starting" class="analysis-empty">
        点击「重新分析」开始。
      </div>
    </div>

    <!-- 追问输入：分析完成后可继续就这条告警提问（带历史上下文） -->
    <div class="followup-row">
      <el-input
        v-model="followUpText"
        type="textarea"
        :rows="2"
        resize="none"
        :disabled="streaming || starting"
        maxlength="2000"
        placeholder="追问：例如「磁盘当时哪个进程占用最高？」"
        @keydown.enter.exact.prevent="sendFollowUp"
      />
      <el-button
        type="primary"
        :disabled="streaming || starting || !followUpText.trim()"
        @click="sendFollowUp"
      >
        追问
      </el-button>
    </div>

    <template #footer>
      <el-button :disabled="starting || streaming" @click="start">重新分析</el-button>
      <el-button @click="handleVisibleChange(false)">关闭</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { nextTick, ref } from "vue";
import { useRouter } from "vue-router";

import {
  cancelChatRun,
  listAnalysisReports,
  startAlertAnalysis,
  startAlertFollowUp,
  streamChatRun,
} from "@/api/ai/chat-stream";
import type { AiAnalysisReport, AiChatEvent } from "@/api/ai";
import { renderMarkdown } from "@/views/ai/provider/markdown";

defineOptions({ name: "AlertAiAnalysisDialog" });

const props = defineProps<{
  /** 弹窗显隐（v-model） */
  modelValue: boolean;
  /** 告警主键 */
  alertId: number;
}>();

const emit = defineEmits<{
  (event: "update:modelValue", value: boolean): void;
}>();

const router = useRouter();

/** turn 是对话区的一条消息（历史报告 / 用户追问 / AI 回答）。 */
interface Turn {
  role: "user" | "assistant";
  text: string;
  /** assistant 的推理过程（浅色折叠）。 */
  reasoning?: string;
  /** 元信息（报告来源/时间），渲染在消息上方的小字。 */
  meta?: string;
  /** 是否仍在流式生成。 */
  streaming?: boolean;
}

const turns = ref<Turn[]>([]);
const starting = ref(false);
const streaming = ref(false);
const errorText = ref("");
const followUpText = ref("");
const bodyRef = ref<HTMLElement | null>(null);

let runId = "";
let abort: AbortController | undefined;

/** scrollBottom 流式追加时把输出区滚到底部。 */
function scrollBottom(): void {
  void nextTick(() => {
    if (bodyRef.value) bodyRef.value.scrollTop = bodyRef.value.scrollHeight;
  });
}

/** reportMeta 把报告来源与时间拼成消息上方的小字。 */
function reportMeta(report: AiAnalysisReport): string {
  const source = report.source === "auto" ? "告警自动分析" : "人工分析";
  const time = report.createdAt ? report.createdAt.replace("T", " ").slice(0, 16) : "";
  return `${source} · ${report.model || "未知模型"}${time ? ` · ${time}` : ""}`;
}

/** onOpen 打开弹窗：优先回显最近一次持久化报告，没有历史才自动发起新分析。 */
async function onOpen(): Promise<void> {
  if (!props.alertId) return;
  try {
    const reports = await listAnalysisReports(props.alertId, 1);
    if (reports.length && reports[0].summary) {
      turns.value = [{ role: "assistant", text: reports[0].summary, meta: reportMeta(reports[0]) }];
      scrollBottom();
      return;
    }
  } catch {
    // 历史读取失败不阻塞：直接走自动分析。
  }
  await start();
}

/** start 发起一次全新分析；已有进行中的运行先取消。 */
async function start(): Promise<void> {
  if (!props.alertId) return;
  stopRun();
  errorText.value = "";
  starting.value = true;
  const turn: Turn = { role: "assistant", text: "", reasoning: "", streaming: true };
  turns.value.push(turn);

  try {
    runId = await startAlertAnalysis(props.alertId);
  } catch (e) {
    errorText.value = e instanceof Error ? e.message : String(e);
    turn.streaming = false;
    turns.value.pop();
    starting.value = false;
    return;
  }
  starting.value = false;
  streaming.value = true;
  abort = new AbortController();

  try {
    await streamChatRun(runId, (ev: AiChatEvent) => handleEvent(ev, turn), abort.signal);
  } catch (e) {
    const text = e instanceof Error ? e.message : String(e);
    if (!text.includes("abort")) {
      errorText.value = text;
    }
  } finally {
    turn.streaming = false;
    streaming.value = false;
    abort = undefined;
    runId = "";
  }
}

/** sendFollowUp 发送一次追问：用户消息入列，AI 回答流式追加。 */
async function sendFollowUp(): Promise<void> {
  const question = followUpText.value.trim();
  if (!question || streaming.value || starting.value || !props.alertId) return;
  stopRun();
  errorText.value = "";
  followUpText.value = "";
  turns.value.push({ role: "user", text: question });
  const turn: Turn = { role: "assistant", text: "", reasoning: "", streaming: true };
  turns.value.push(turn);
  streaming.value = true;
  scrollBottom();

  try {
    runId = await startAlertFollowUp(props.alertId, question);
  } catch (e) {
    errorText.value = e instanceof Error ? e.message : String(e);
    turn.streaming = false;
    streaming.value = false;
    return;
  }
  abort = new AbortController();

  try {
    await streamChatRun(runId, (ev: AiChatEvent) => handleEvent(ev, turn), abort.signal);
  } catch (e) {
    const text = e instanceof Error ? e.message : String(e);
    if (!text.includes("abort")) {
      errorText.value = text;
    }
  } finally {
    turn.streaming = false;
    streaming.value = false;
    abort = undefined;
    runId = "";
  }
}

/** handleEvent 把 SSE 事件折进对应的回答轮次。 */
function handleEvent(ev: AiChatEvent, turn: Turn): void {
  switch (ev.type) {
    case "text":
      turn.text += ev.text ?? "";
      scrollBottom();
      break;
    case "reasoning":
      turn.reasoning = (turn.reasoning ?? "") + (ev.text ?? "");
      scrollBottom();
      break;
    case "error":
      errorText.value = ev.text ?? "未知错误";
      break;
    case "done":
      break;
  }
}

/** stopRun 取消进行中的运行（关闭弹窗、重新分析/追问前调用）。 */
function stopRun(): void {
  abort?.abort();
  abort = undefined;
  if (runId) {
    void cancelChatRun(runId).catch(() => undefined);
    runId = "";
  }
  streaming.value = false;
}

/** handleVisibleChange 关闭弹窗时顺手取消还在进行的分析。 */
function handleVisibleChange(value: boolean): void {
  if (!value) stopRun();
  emit("update:modelValue", value);
}

/** reset 弹窗关闭动画结束后清空内容，下次打开是全新状态。 */
function reset(): void {
  turns.value = [];
  errorText.value = "";
  followUpText.value = "";
}

/** goProviderSettings 未配置模型时引导到 AI 服务商设置页。 */
function goProviderSettings(): void {
  handleVisibleChange(false);
  router.push("/ai/provider");
}
</script>

<style scoped>
.analysis-body {
  min-height: 120px;
  max-height: 60vh;
  overflow-y: auto;
}
.turn {
  margin-bottom: 14px;
}
.turn:last-child {
  margin-bottom: 0;
}
.turn-meta {
  margin-bottom: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.analysis-empty {
  padding: 32px 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
  text-align: center;
}
.analysis-error {
  margin-top: 8px;
}
.error-line {
  margin-bottom: 8px;
  word-break: break-all;
}

/* 追问的用户消息：浅色块 + 右对齐观感 */
.user-question {
  padding: 6px 10px;
  font-size: 13px;
  color: var(--el-text-color-regular);
  word-break: break-word;
  white-space: pre-wrap;
  background: var(--el-fill-color-light);
  border-radius: 6px;
}

/* reasoning：浅色引用块，流式时只是过程展示 */
.reasoning {
  padding: 6px 10px;
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  white-space: pre-wrap;
  border-left: 3px solid var(--el-border-color);
}

/* answer：markdown 输出（renderMarkdown 产出的 md-* class，样式与 AI 助手面板一致） */
.answer {
  font-size: 13px;
  line-height: 1.7;
  word-break: break-word;
}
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

/* 追问输入行 */
.followup-row {
  display: flex;
  gap: 8px;
  align-items: flex-end;
  margin-top: 12px;
}
.followup-row .el-button {
  flex: none;
}

.thinking-dots {
  display: inline-flex;
  gap: 4px;
  padding: 8px 0;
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
</style>
