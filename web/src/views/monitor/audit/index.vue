<template>
  <div class="monitor-page">
    <!-- 筛选：统一会话审计（SSH / RDP / VNC），回车即查询、重置回第一页 -->
    <el-card shadow="never" class="filter-card">
      <el-form :inline="true" :model="filters" @submit.prevent>
        <el-form-item label="关键字">
          <el-input
            v-model="filters.keyword"
            placeholder="主机 / 主机名 / 操作人 / 用户 / IP"
            clearable
            class="filter-keyword"
            @keyup.enter="search"
            @clear="search"
          />
        </el-form-item>
        <el-form-item label="协议">
          <el-select
            v-model="filters.protocol"
            placeholder="全部协议"
            class="filter-protocol"
            @change="search"
          >
            <el-option label="全部协议" value="" />
            <el-option label="SSH" value="ssh" />
            <el-option label="RDP" value="rdp" />
            <el-option label="VNC" value="vnc" />
          </el-select>
        </el-form-item>
        <el-form-item label="主机">
          <el-input
            v-model="filters.agentId"
            placeholder="主机标识或主机名"
            clearable
            class="filter-text"
            @keyup.enter="search"
            @clear="search"
          />
        </el-form-item>
        <el-form-item label="操作人">
          <el-input
            v-model="filters.operator"
            placeholder="按操作人过滤"
            clearable
            class="filter-text-sm"
            @keyup.enter="search"
            @clear="search"
          />
        </el-form-item>
        <el-form-item label="状态">
          <el-select
            v-model="filters.status"
            placeholder="全部"
            clearable
            class="filter-status"
            @change="search"
          >
            <el-option label="进行中" value="active" />
            <el-option label="已结束" value="closed" />
            <el-option label="失败" value="failed" />
          </el-select>
        </el-form-item>
        <el-form-item label="开始时间">
          <el-date-picker
            v-model="filters.range"
            type="datetimerange"
            range-separator="至"
            start-placeholder="开始时间"
            end-placeholder="结束时间"
            value-format="YYYY-MM-DD HH:mm:ss"
          />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :icon="Search" @click="search">查询</el-button>
          <el-button :icon="RefreshLeft" @click="reset">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <div class="card-header__title">
            <span>会话审计</span>
            <span class="card-header__sub">统一查看 SSH / RDP / VNC 会话记录，支持命令流与录像回放</span>
          </div>
          <div class="card-header__actions">
            <span class="total-tip">共 {{ total }} 条会话</span>
            <el-button
              v-hasPerm="'monitor:audit:delete'"
              type="danger"
              size="small"
              :disabled="!hasSelection"
              @click="handleClean"
            >
              清理会话{{ hasSelection ? `（${selectedRows.length}）` : "" }}
            </el-button>
          </div>
        </div>
      </template>

      <el-table
        v-loading="loading"
        :data="rows"
        stripe
        row-key="key"
        @selection-change="handleSelectionChange"
      >
        <el-table-column type="selection" width="42" fixed="left" align="center" />
        <el-table-column label="协议" width="78" fixed="left">
          <template #default="{ row }">
            <el-tag size="small" effect="light" :type="protocolTagType(row.protocol)">
              {{ (row.protocol || "").toUpperCase() }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="主机" min-width="160" show-overflow-tooltip>
          <template #default="{ row }">
            <div class="host-cell">
              <span class="host-cell__name">{{ row.hostname || row.agentId || "-" }}</span>
              <span v-if="row.hostname && row.agentId" class="host-cell__id">{{ row.agentId }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="操作人" width="110" show-overflow-tooltip>
          <template #default="{ row }">
            <div class="host-cell">
              <span class="host-cell__name">{{ row.operator || "-" }}</span>
              <span v-if="row.username" class="host-cell__id">用户 {{ row.username }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="来源 IP" width="100" show-overflow-tooltip>
          <template #default="{ row }">{{ row.clientIp || "-" }}</template>
        </el-table-column>
        <el-table-column label="开始时间 / 时长" width="170">
          <template #default="{ row }">
            <div class="host-cell">
              <span class="host-cell__name">{{ formatDateTime(row.startedAt) }}</span>
              <span class="host-cell__id">持续 {{ formatDuration(row.durationSec) }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="80">
          <template #default="{ row }">
            <el-tag size="small" :type="statusType(row.status)">{{ statusText(row.status) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="输入 / 输出" width="142">
          <template #default="{ row }">
            <span class="nowrap">{{ formatBytes(row.bytesIn) }} / {{ formatBytes(row.bytesOut) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="断开原因" min-width="100" show-overflow-tooltip>
          <template #default="{ row }">{{ row.closeReason || "-" }}</template>
        </el-table-column>
        <el-table-column label="操作" fixed="right" width="110">
          <template #default="{ row }">
            <el-button
              v-if="row.protocol === 'ssh'"
              type="primary"
              size="small"
              link
              @click="openCommands(row as UnifiedSession)"
            >
              命令
            </el-button>
            <el-button
              v-if="row.recordingPath"
              type="primary"
              size="small"
              link
              @click="openReplay(row as UnifiedSession)"
            >
              回放
            </el-button>
            <span v-if="row.protocol !== 'ssh' && !row.recordingPath" class="dim">无录像</span>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty description="暂无会话记录" :image-size="80" />
        </template>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="pageNum"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          @current-change="fetchData"
          @size-change="onSizeChange"
        />
      </div>
    </el-card>

    <!-- SSH 命令流弹窗 -->
    <el-dialog v-model="commandsDialog.visible" :title="commandsTitle" width="720px" append-to-body>
      <el-table v-loading="commandsLoading" :data="commands" max-height="480" size="small" stripe>
        <el-table-column prop="seq" label="#" width="60" />
        <el-table-column prop="command" label="命令" show-overflow-tooltip />
        <el-table-column label="时间" width="90">
          <template #default="{ row }">{{ formatClock(row.recordedAt) }}</template>
        </el-table-column>
        <template #empty>
          <el-empty description="该会话没有记录到命令" :image-size="64" />
        </template>
      </el-table>
    </el-dialog>

    <!-- SSH 录像回放弹窗（asciinema） -->
    <el-dialog
      v-model="replayDialog.visible"
      title="会话回放"
      width="960px"
      append-to-body
      @closed="closeReplay"
    >
      <div class="replay-wrapper">
        <div class="replay-controls">
          <el-button-group>
            <el-button size="small" :icon="VideoPlay" @click="replayPlay">播放</el-button>
            <el-button size="small" :icon="VideoPause" @click="replayPause">暂停</el-button>
            <el-button size="small" :icon="Close" @click="replayStop">停止</el-button>
          </el-button-group>
          <div class="replay-control-item">
            <span class="control-label">播放速度</span>
            <el-select v-model="replaySpeed" size="small" style="width: 90px" @change="onSpeedChange">
              <el-option label="0.5x" :value="0.5" />
              <el-option label="1.0x" :value="1" />
              <el-option label="1.5x" :value="1.5" />
              <el-option label="2.0x" :value="2" />
              <el-option label="3.0x" :value="3" />
            </el-select>
          </div>
          <div class="replay-control-item">
            <span class="control-label">画面大小</span>
            <el-select v-model="replayFit" size="small" style="width: 110px" @change="onFitChange">
              <el-option label="适应宽度" value="width" />
              <el-option label="适应高度" value="height" />
              <el-option label="原始大小" value="none" />
            </el-select>
          </div>
        </div>
        <div ref="replayEl" class="replay-container" />
      </div>
    </el-dialog>

    <!-- RDP / VNC 录像回放抽屉（guacamole） -->
    <RecordingPlayer v-model:visible="playerVisible" :session="activeDesktopSession" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { create as createPlayer, type Player } from "asciinema-player";
import { RefreshLeft, Search, VideoPlay, VideoPause, Close } from "@element-plus/icons-vue";
import "asciinema-player/dist/bundle/asciinema-player.css";

import MonitorAPI, { type SshCommand, type UnifiedSession } from "@/api/monitor";
import { AuthStorage } from "@/utils/auth";
import RecordingPlayer from "./components/RecordingPlayer.vue";

defineOptions({ name: "MonitorAudit" });

const loading = ref(false);
const rows = ref<UnifiedSession[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);

/** 多选：统一会话用 key（协议:主键）标识，选中后按协议拆分清理。 */
const selectedRows = ref<UnifiedSession[]>([]);
const hasSelection = computed(() => selectedRows.value.length > 0);

function handleSelectionChange(selection: UnifiedSession[]): void {
  selectedRows.value = selection;
}

/** 筛选条件：协议默认空 = 全部协议（SSH / RDP / VNC 一起展示）。 */
const filters = reactive<{
  keyword: string;
  protocol: string;
  agentId: string;
  operator: string;
  status: string;
  range: [string, string] | null;
}>({
  keyword: "",
  protocol: "",
  agentId: "",
  operator: "",
  status: "",
  range: null,
});

const commands = ref<SshCommand[]>([]);
const commandsLoading = ref(false);
const commandsTitle = ref("命令记录");
const commandsDialog = reactive({ visible: false });

const replayDialog = reactive({ visible: false });
const replayEl = ref<HTMLElement>();
const replayPlayer = ref<Player | undefined>();
const replaySpeed = ref(1);
const replayFit = ref("width");

const playerVisible = ref(false);
const activeDesktopSession = ref<UnifiedSession>();

/** protocolTagType 按协议返回标签样式：SSH 蓝色、RDP 橙色、VNC 绿色。 */
function protocolTagType(protocol: string): "primary" | "success" | "warning" | "info" {
  if (protocol === "ssh") return "primary";
  if (protocol === "rdp") return "warning";
  if (protocol === "vnc") return "success";
  return "info";
}

function statusType(status: string): "primary" | "success" | "danger" | "info" {
  switch (status) {
    case "active":
      return "primary";
    case "failed":
      return "danger";
    case "closed":
      return "success";
    default:
      return "info";
  }
}

function statusText(status: string): string {
  switch (status) {
    case "active":
      return "进行中";
    case "failed":
      return "失败";
    case "closed":
      return "已结束";
    default:
      return status || "-";
  }
}

function formatDateTime(value?: string): string {
  if (!value) return "-";
  const normalized = value.includes("T") ? value : value.replace(" ", "T");
  const parsed = new Date(normalized);
  if (Number.isNaN(parsed.getTime())) return value.replace("T", " ").slice(0, 19);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())} ${pad(parsed.getHours())}:${pad(parsed.getMinutes())}:${pad(parsed.getSeconds())}`;
}

function formatDuration(seconds?: number): string {
  if (seconds == null || seconds < 0) return "-";
  const hh = Math.floor(seconds / 3600);
  const mm = Math.floor((seconds % 3600) / 60);
  const ss = Math.floor(seconds % 60);
  if (hh > 0) return `${hh}h ${mm}m`;
  if (mm > 0) return `${mm}m ${ss}s`;
  return `${ss}s`;
}

function formatClock(value?: string): string {
  if (!value) return "-";
  return value.slice(11, 19);
}

function formatBytes(value?: number): string {
  const n = value ?? 0;
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

/** fetchData 按当前筛选与分页拉取统一会话列表。 */
async function fetchData(): Promise<void> {
  loading.value = true;
  try {
    const params: Record<string, string | number> = {
      pageNum: pageNum.value,
      pageSize: pageSize.value,
    };
    // 空值不传：后端按「不过滤」处理
    if (filters.keyword.trim()) params.keyword = filters.keyword.trim();
    if (filters.protocol) params.protocol = filters.protocol;
    if (filters.agentId.trim()) params.agentId = filters.agentId.trim();
    if (filters.operator.trim()) params.operator = filters.operator.trim();
    if (filters.status) params.status = filters.status;
    if (filters.range && filters.range.length === 2) {
      params.startedAt = `${filters.range[0]},${filters.range[1]}`;
    }
    const result = await MonitorAPI.getUnifiedSessions(params);
    rows.value = result.list ?? [];
    total.value = result.total ?? 0;
    selectedRows.value = [];
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "查询会话记录失败");
  } finally {
    loading.value = false;
  }
}

/** search 带筛选条件查询：回到第一页，否则会停在一个可能不存在的页码上。 */
async function search(): Promise<void> {
  pageNum.value = 1;
  await fetchData();
}

/** onSizeChange 每页条数变化时回到第一页。 */
async function onSizeChange(): Promise<void> {
  pageNum.value = 1;
  await fetchData();
}

/** reset 清空筛选并回到第一页（协议恢复为全部）。 */
async function reset(): Promise<void> {
  filters.keyword = "";
  filters.protocol = "";
  filters.agentId = "";
  filters.operator = "";
  filters.status = "";
  filters.range = null;
  await search();
}

/**
 * handleClean 清理选中的会话记录。
 *
 * 统一列表可能同时勾选 SSH 与桌面会话：后端按「协议:主键」拆分，SSH 连同命令流与录像、
 * RDP / VNC 连同桌面录像一起删除，不可恢复。若整页都被清掉，回退一页再刷新。
 */
async function handleClean(): Promise<void> {
  const selected = selectedRows.value;
  if (!selected.length) return;
  const sshCount = selected.filter((row) => row.protocol === "ssh").length;
  const desktopCount = selected.length - sshCount;
  const parts: string[] = [];
  if (sshCount > 0) parts.push(`${sshCount} 条 SSH 会话（含命令流与录像）`);
  if (desktopCount > 0) parts.push(`${desktopCount} 条桌面会话（含录像）`);
  try {
    await ElMessageBox.confirm(
      `确认清理选中的 ${parts.join("、")} 吗？清理后不可恢复。`,
      "清理会话",
      { type: "warning", confirmButtonText: "清理", cancelButtonText: "取消" }
    );
  } catch {
    return; // 用户取消
  }
  try {
    const result = await MonitorAPI.cleanUnifiedSessions(selected.map((row) => row.key).join(","));
    ElMessage.success(`已清理 ${result.removed} 条会话记录`);
    selectedRows.value = [];
    if (pageNum.value > 1 && result.removed >= rows.value.length) {
      pageNum.value -= 1;
    }
    await fetchData();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "清理会话失败");
  }
}

async function openCommands(row: UnifiedSession): Promise<void> {
  commandsTitle.value = `命令记录 · ${row.hostname || row.agentId}`;
  commandsDialog.visible = true;
  commands.value = [];
  commandsLoading.value = true;
  try {
    commands.value = await MonitorAPI.getSessionCommands(row.sourceId);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "查询命令记录失败");
  } finally {
    commandsLoading.value = false;
  }
}

/** openReplay 按协议分流：SSH 打开 asciinema 弹窗，RDP / VNC 打开 guacamole 抽屉。 */
function openReplay(row: UnifiedSession): void {
  if (row.protocol === "ssh") {
    void openSshReplay(row);
    return;
  }
  activeDesktopSession.value = row;
  playerVisible.value = true;
}

async function openSshReplay(row: UnifiedSession): Promise<void> {
  replayDialog.visible = true;
  replaySpeed.value = 1;
  replayFit.value = "width";
  await nextTick();
  const el = replayEl.value;
  if (!el) return;
  el.innerHTML = "";

  const url = MonitorAPI.unifiedSessionRecordingUrl(row.protocol, row.sourceId);
  try {
    const response = await fetch(url, {
      headers: { Authorization: `Bearer ${AuthStorage.getAccessToken()}` },
    });
    if (!response.ok) {
      ElMessage.error(`录像加载失败: ${response.status} ${response.statusText}`);
      replayDialog.visible = false;
      return;
    }
    const text = await response.text();
    if (!text.trim()) {
      ElMessage.warning("录像文件为空");
      replayDialog.visible = false;
      return;
    }
    replayPlayer.value = createPlayer(
      { data: text },
      el,
      { fit: replayFit.value as "width" | "height" | "both" | "none" }
    );
  } catch {
    ElMessage.error("录像加载异常，请检查网络或会话是否存在");
    replayDialog.visible = false;
  }
}

function closeReplay(): void {
  replayPlayer.value?.dispose();
  replayPlayer.value = undefined;
  if (replayEl.value) replayEl.value.innerHTML = "";
}

function replayPlay() {
  (replayPlayer.value as unknown as { play?: () => void })?.play?.();
}

function replayPause() {
  (replayPlayer.value as unknown as { pause?: () => void })?.pause?.();
}

function replayStop() {
  const player = replayPlayer.value as unknown as {
    pause?: () => void;
    seek?: (n: number) => void;
  };
  player?.pause?.();
  player?.seek?.(0);
}

function onSpeedChange(val: number) {
  (replayPlayer.value as unknown as { setSpeed?: (n: number) => void })?.setSpeed?.(val);
}

function onFitChange() {
  // asciinema-player 3.x 没有直接切换 fit 的方法，需要重建播放器
  ElMessage.info("画面大小将在下次打开回放时生效");
}

onMounted(fetchData);
</script>

<style scoped>
.monitor-page {
  padding: 16px;
}
.filter-card {
  margin-bottom: 16px;
}
.filter-card :deep(.el-form-item) {
  margin-bottom: 8px;
}
.filter-keyword {
  width: 240px;
}
.filter-protocol {
  width: 120px;
}
.filter-text {
  width: 170px;
}
.filter-text-sm {
  width: 140px;
}
.filter-status {
  width: 110px;
}
.card-header {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  justify-content: space-between;
}
.card-header__title {
  display: flex;
  gap: 10px;
  align-items: baseline;
  min-width: 0;
}
.card-header__title > span:first-child {
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.card-header__sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.card-header__actions {
  display: flex;
  gap: 12px;
  align-items: center;
}
.total-tip {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.host-cell {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  line-height: 1.35;
}
.host-cell__name {
  overflow: hidden;
  color: var(--el-text-color-primary);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.host-cell__id {
  overflow: hidden;
  font-size: 11px;
  color: var(--el-text-color-secondary);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.nowrap {
  font-size: 12px;
  white-space: nowrap;
}
.dim {
  font-size: 13px;
  color: var(--el-text-color-placeholder);
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
.replay-wrapper {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.replay-controls {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 8px 12px;
  background: #1e1e1e;
  border-radius: 4px;
}
.replay-control-item {
  display: flex;
  gap: 6px;
  align-items: center;
}
.control-label {
  font-size: 12px;
  color: #ccc;
  white-space: nowrap;
}
.replay-container {
  min-height: 400px;
  overflow: hidden;
  background: #000;
  border-radius: 4px;
}
</style>
