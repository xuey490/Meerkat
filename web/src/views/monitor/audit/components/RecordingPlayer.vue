<template>
  <el-drawer
    :model-value="visible"
    title="录像回放"
    size="72%"
    destroy-on-close
    @update:model-value="(value: boolean) => emit('update:visible', value)"
    @closed="teardown"
  >
    <div class="player">
      <div class="player__meta">
        <el-tag size="small" :type="protocolTagType(session?.protocol)">
          {{ (session?.protocol || "").toUpperCase() }}
        </el-tag>
        <span class="player__host">{{ session?.hostname || session?.agentId }}</span>
        <span class="player__operator">操作人：{{ session?.operator || "-" }}</span>
      </div>

      <div class="player__stage">
        <div ref="stageRef" class="player__canvas" />
        <div v-if="loading" class="player__overlay">
          <el-icon class="player__spin"><Loading /></el-icon>
          <p>正在加载录像…</p>
        </div>
        <div v-else-if="errorMessage" class="player__overlay">
          <el-icon class="player__error-icon"><WarningFilled /></el-icon>
          <p>{{ errorMessage }}</p>
        </div>
      </div>

      <div class="player__controls">
        <el-button-group>
          <el-button :icon="playing ? VideoPause : VideoPlay" :disabled="!ready" @click="toggle">
            {{ playing ? "暂停" : "播放" }}
          </el-button>
          <el-button :icon="RefreshLeft" :disabled="!ready" @click="restart">回到开头</el-button>
        </el-button-group>
        <el-slider
          v-model="positionMs"
          class="player__slider"
          :min="0"
          :max="durationMs || 1"
          :disabled="!ready"
          :show-tooltip="false"
          @change="seek"
        />
        <span class="player__time">{{ formatMs(positionMs) }} / {{ formatMs(durationMs) }}</span>
      </div>
    </div>
  </el-drawer>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from "vue";
import { ElMessage } from "element-plus";
import {
  Loading,
  RefreshLeft,
  VideoPause,
  VideoPlay,
  WarningFilled,
} from "@element-plus/icons-vue";
import Guacamole from "guacamole-common-js";

import MonitorAPI, { type UnifiedSession } from "@/api/monitor";
import { AuthStorage } from "@/utils/auth";

defineOptions({ name: "RecordingPlayer" });

const props = defineProps<{
  /** visible 抽屉显隐。 */
  visible: boolean;
  /** session 待回放的会话记录。 */
  session?: UnifiedSession;
}>();

/** protocolTagType 按协议返回标签样式：RDP 橙色、VNC 绿色、SSH 蓝色。 */
function protocolTagType(protocol?: string): "primary" | "success" | "warning" {
  if (protocol === "rdp") return "warning";
  if (protocol === "vnc") return "success";
  return "primary";
}

const emit = defineEmits<{
  "update:visible": [value: boolean];
}>();

const stageRef = ref<HTMLElement>();
const loading = ref(false);
const ready = ref(false);
const playing = ref(false);
const errorMessage = ref("");
const positionMs = ref(0);
const durationMs = ref(0);

let recording: InstanceType<typeof Guacamole.SessionRecording> | undefined;
let recordingTunnel: InstanceType<typeof Guacamole.StaticHTTPTunnel> | undefined;
/** blobUrl 录像下载后生成的对象地址，释放前需要 revoke。 */
let blobUrl = "";
/** ticker 播放中的定时器：回放过程不会触发 onprogress，位置只能轮询获取。 */
let ticker = 0;

/** fitDisplay 把画面等比缩放到容器内（contain）。与实时画面的 cover 不同，
 * 回放要看全桌面，宁可留黑边也不能裁掉内容；图层是绝对定位，不能用 CSS max-width 缩放。 */
function fitDisplay(): void {
  const display = recording?.getDisplay();
  const stage = stageRef.value;
  if (!display || !stage) return;
  const dw = display.getWidth();
  const dh = display.getHeight();
  if (!dw || !dh || !stage.clientWidth || !stage.clientHeight) return;
  display.scale(Math.min(stage.clientWidth / dw, stage.clientHeight / dh));
}

/** onWindowResize 抽屉宽度随窗口变化，画面需要重新适配。 */
function onWindowResize(): void {
  fitDisplay();
}

/** formatMs 把毫秒格式化为 mm:ss。 */
function formatMs(value: number): string {
  const total = Math.max(0, Math.floor(value / 1000));
  const mm = String(Math.floor(total / 60)).padStart(2, "0");
  const ss = String(total % 60).padStart(2, "0");
  return `${mm}:${ss}`;
}

/** teardown 释放回放器与对象地址。 */
function teardown(): void {
  recording?.abort();
  recording = undefined;
  recordingTunnel = undefined;
  window.removeEventListener("resize", onWindowResize);
  if (ticker) {
    window.clearInterval(ticker);
    ticker = 0;
  }
  playing.value = false;
  ready.value = false;
  loading.value = false;
  positionMs.value = 0;
  durationMs.value = 0;
  errorMessage.value = "";
  if (stageRef.value) stageRef.value.innerHTML = "";
  if (blobUrl) {
    URL.revokeObjectURL(blobUrl);
    blobUrl = "";
  }
}

/**
 * load 下载录像并初始化回放器。
 *
 * 录像接口需要登录态，而回放器内部用 XHR 拉流、带不了 Authorization 头，
 * 因此这里先带令牌取回 Blob，再交给回放器加载。
 */
async function load(session: UnifiedSession): Promise<void> {
  teardown();
  if (!session.recordingPath) {
    errorMessage.value = "该会话没有录像";
    return;
  }
  loading.value = true;

  const url = MonitorAPI.unifiedSessionRecordingUrl(session.protocol, session.sourceId);
  const token = AuthStorage.getAccessToken();
  const response = await fetch(url, {
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    loading.value = false;
    errorMessage.value = `录像下载失败（HTTP ${response.status}）`;
    return;
  }
  const blob = await response.blob();
  if (!blob.size || response.headers.get("Content-Type")?.includes("text/html")) {
    loading.value = false;
    errorMessage.value = "录像文件为空或下载地址返回了网页内容";
    return;
  }
  blobUrl = URL.createObjectURL(blob);

  // SessionRecording 接收 Blob 或 Guacamole.Tunnel，不能直接传 blob: URL 字符串。
  // 1.5.0 的 Blob 分支存在兼容问题，借助静态 HTTP 隧道读取对象 URL 最稳妥。
  recordingTunnel = new Guacamole.StaticHTTPTunnel(blobUrl);
  recording = new Guacamole.SessionRecording(recordingTunnel);
  recording.onload = () => {
    durationMs.value = recording?.getDuration() ?? 0;
    ready.value = true;
    loading.value = false;
    // onprogress 在加载期间把 position 推到了末尾，播放前归零。
    positionMs.value = 0;
    recording?.play();
    // 回放时 onprogress 不再触发，用轮询驱动进度条与时间显示。
    if (!ticker) {
      ticker = window.setInterval(() => {
        if (playing.value) positionMs.value = recording?.getPosition() ?? 0;
      }, 500);
    }
  };
  recording.onprogress = (position: number) => {
    positionMs.value = position;
  };
  recording.onplay = () => {
    playing.value = true;
  };
  recording.onpause = () => {
    playing.value = false;
  };
  recording.onerror = (error: { message?: string }) => {
    loading.value = false;
    errorMessage.value = error?.message || "录像解析失败";
  };
  recording.connect();

  // 画布要等 display 就绪后再挂载，这里下一帧插入；挂载后立即按容器缩放。
  requestAnimationFrame(() => {
    const display = recording?.getDisplay();
    if (display && stageRef.value) {
      display.onresize = () => fitDisplay();
      stageRef.value.appendChild(display.getElement());
      fitDisplay();
    }
  });
  // 抽屉宽度是百分比，窗口变化时同步缩放。
  window.addEventListener("resize", onWindowResize);
}

/** toggle 播放 / 暂停。 */
function toggle(): void {
  if (!recording) return;
  if (playing.value) recording.pause();
  else recording.play();
}

/** restart 回到录像开头。
 * seek 是异步的：回调触发前 currentFrame 仍停在结尾，此时直接 play() 会被
 * 「已到最后一帧」判定吞掉，所以把播放放进 seek 完成回调里。
 * guacamole-common-js 1.5.0 的类型定义漏了 seek 的完成回调参数，运行时是支持的。 */
function restart(): void {
  const current = recording;
  if (!current) return;
  const seekable = current as unknown as {
    seek: (position: number, callback?: () => void) => void;
  };
  seekable.seek(0, () => {
    if (!playing.value) current.play();
  });
  positionMs.value = 0;
}

/** seek 拖动进度条跳转。 */
function seek(value: number | number[]): void {
  if (!recording) return;
  const target = Array.isArray(value) ? value[0] : value;
  recording.seek(target);
}

watch(
  () => [props.visible, props.session?.key] as const,
  ([visible, sessionKey]) => {
    if (visible && sessionKey && props.session) {
      void load(props.session).catch((error: unknown) => {
        loading.value = false;
        const message = error instanceof Error ? error.message : "录像加载失败";
        errorMessage.value = message;
        ElMessage.error(message);
      });
    } else if (!visible) {
      teardown();
    }
  },
  { immediate: true }
);

onBeforeUnmount(teardown);
</script>

<style scoped>
.player {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: 100%;
}
.player__meta {
  display: flex;
  gap: 10px;
  align-items: center;
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.player__host {
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.player__stage {
  position: relative;
  flex: 1;
  min-height: 320px;
  overflow: hidden;
  background: #000;
  border-radius: 6px;
}
.player__canvas {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 100%;
}
/* 画面缩放统一走 display.scale()：guacamole 图层是绝对定位，
   CSS max-width 只能约束到全尺寸图层容器，画面会被放大裁切，看似黑屏。 */
.player__overlay {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  color: rgb(255 255 255 / 82%);
  background: rgb(0 0 0 / 55%);
}
.player__spin {
  font-size: 26px;
  animation: player-spin 1.2s linear infinite;
}
.player__error-icon {
  font-size: 30px;
  color: var(--el-color-danger);
}
.player__controls {
  display: flex;
  gap: 14px;
  align-items: center;
}
.player__slider {
  flex: 1;
}
.player__time {
  min-width: 96px;
  font-family: Consolas, "Courier New", monospace;
  font-size: 13px;
  color: var(--el-text-color-regular);
  text-align: right;
}
@keyframes player-spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
