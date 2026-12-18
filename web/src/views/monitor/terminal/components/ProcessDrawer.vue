<template>
  <el-drawer
    :model-value="visible"
    :title="`系统进程 - ${agentLabel || agentId}`"
    size="780px"
    @update:model-value="(value: boolean) => emit('update:visible', value)"
    @open="onOpen"
  >
    <div class="process-toolbar">
      <el-input
        v-model="keyword"
        size="small"
        placeholder="按进程名 / 命令 / 属主 / PID 过滤"
        clearable
        class="filter-input"
      />
      <el-button size="small" :icon="Refresh" :loading="loading || refreshing" @click="reload">
        刷新
      </el-button>
    </div>
    <div class="process-hint">
      数据由后端通过 SSH 查询，结果会短暂缓存（约 8 秒）以支持快速重开；点「刷新」可强制重新采集。
      默认按内存占用从高到低排列。 「重启」只对 systemd 托管的服务有效（后端按 cgroup 反查
      unit），重启期间该服务会短暂中断。
    </div>

    <!-- 新鲜度提示：有旧数据时先画出来、后台再刷新，这里说明眼前的数字有多旧 -->
    <div v-if="freshnessText" class="process-freshness">{{ freshnessText }}</div>
    <div v-if="errorText" class="process-error">{{ errorText }}</div>

    <el-table
      v-loading="loading"
      :data="filtered"
      height="calc(100vh - 260px)"
      size="small"
      stripe
      :row-style="{ cursor: 'pointer' }"
      @row-click="openDetail"
    >
      <el-table-column prop="pid" label="PID" width="80" />
      <el-table-column label="程序名" min-width="150" show-overflow-tooltip>
        <template #default="{ row }">{{ row.name || "-" }}</template>
      </el-table-column>
      <el-table-column label="USER" width="100">
        <template #default="{ row }">{{ row.user || "-" }}</template>
      </el-table-column>
      <el-table-column label="CPU" width="80" align="right">
        <template #default="{ row }">
          {{ row.cpuPercent ? `${row.cpuPercent.toFixed(1)}%` : "-" }}
        </template>
      </el-table-column>
      <el-table-column label="内存" width="95" align="right">
        <template #default="{ row }">{{ formatBytes(row.rssBytes) }}</template>
      </el-table-column>
      <el-table-column label="内存占比" width="95" align="right">
        <template #default="{ row }">
          {{ row.memPercent ? `${row.memPercent.toFixed(1)}%` : "-" }}
        </template>
      </el-table-column>
      <el-table-column label="命令" min-width="220" show-overflow-tooltip>
        <template #default="{ row }">{{ row.command || "-" }}</template>
      </el-table-column>
      <el-table-column label="操作" width="130" fixed="right">
        <template #default="{ row }">
          <el-button
            v-hasPerm="'monitor:ssh:process:restart'"
            link
            type="primary"
            size="small"
            :loading="restartingPid === row.pid"
            @click="restart(row as MonitorProcessInfo)"
          >
            重启
          </el-button>
          <el-button
            v-hasPerm="'monitor:ssh:process:kill'"
            link
            type="danger"
            size="small"
            :loading="killingPid === row.pid"
            @click="kill(row as MonitorProcessInfo)"
          >
            杀死
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    <!-- 二级抽屉：点击某一行后展开该进程的详情（数据来自 /proc/<pid>） -->
    <ProcessDetailDrawer v-model:visible="detailVisible" :agent-id="agentId" :pid="detailPid" />
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { Refresh } from "@element-plus/icons-vue";

import MonitorAPI, { type MonitorProcessInfo } from "@/api/monitor";
import ProcessDetailDrawer from "./ProcessDetailDrawer.vue";

defineOptions({ name: "MonitorProcessDrawer" });

const props = defineProps<{
  /** visible 抽屉显隐。 */
  visible: boolean;
  /** agentId 主机标识。 */
  agentId: string;
  /** agentLabel 展示用的主机名（为空时退回 agentId）。 */
  agentLabel?: string;
}>();

const emit = defineEmits<{
  "update:visible": [value: boolean];
}>();

const loading = ref(false);
/** refreshing 后台刷新中：屏幕上已有上一次的数据，此时不该再盖一层 loading 遮罩。 */
const refreshing = ref(false);
/** lastLoadedAt 上次成功取到数据的时刻；0 表示还没取到过。 */
const lastLoadedAt = ref(0);
const errorText = ref("");
const keyword = ref("");
const processes = ref<MonitorProcessInfo[]>([]);
/** nowMs 本地时钟，仅用于算「数据更新于 N 秒前」；抽屉不可见时停表。 */
const nowMs = ref(Date.now());
let ageTimer: number | undefined;
/** killingPid 正在结束的进程号：只让对应行的按钮转圈，避免整表 loading。 */
const killingPid = ref(0);
/** restartingPid 正在重启的进程号。 */
const restartingPid = ref(0);
/** 二级详情抽屉的显隐与目标进程号。 */
const detailVisible = ref(false);
const detailPid = ref(0);

/**
 * openDetail 点击列表行时打开二级详情抽屉。
 *
 * 必须排除操作列：那一列的点击是"重启 / 杀死"按钮，若同时弹出详情会互相干扰。
 * Element Plus 的 row-click 会带上被点击的列，用它判断即可。
 */
function openDetail(row: MonitorProcessInfo, column: { label?: string } | null): void {
  if (column?.label === "操作") return;
  detailPid.value = row.pid;
  detailVisible.value = true;
}

/** filtered 按关键字过滤后的进程列表。 */
const filtered = computed(() => {
  const text = keyword.value.trim().toLowerCase();
  if (!text) return processes.value;
  return processes.value.filter((item) =>
    [item.name, item.command, item.user, String(item.pid)].some((field) =>
      (field || "").toLowerCase().includes(text)
    )
  );
});

/** freshnessText 数据新鲜度提示；空串表示还没取到过数据（此时由 loading 遮罩表达）。 */
const freshnessText = computed(() => {
  if (!lastLoadedAt.value) return "";
  if (refreshing.value) return "正在刷新…";
  const seconds = Math.max(0, Math.round((nowMs.value - lastLoadedAt.value) / 1000));
  if (seconds < 3) return "刚刚更新";
  if (seconds < 60) return `数据更新于 ${seconds} 秒前`;
  return `数据更新于 ${Math.round(seconds / 60)} 分钟前`;
});

/**
 * onOpen 打开抽屉时加载。
 *
 * 已有数据就静默刷新（不盖遮罩）：列表留在原地，用户不必盯着 loading 等这一次 SSH 往返。
 */
function onOpen(): void {
  void load({ silent: processes.value.length > 0 });
}

/** reload 手动刷新：带 refresh 跳过服务端缓存强制重新采集（这条路径必须真的去查）。 */
function reload(): void {
  void load({ force: true });
}

/**
 * load 拉取进程列表。
 *
 * 不做轮询：后端每次查询都会新建 SSH 连接，按需刷新更合适。
 *
 * 参数 Parameters:
 *   - options.silent (boolean): true 时不显示表格遮罩（屏幕上已有数据，盖住它反而更糟）。
 *   - options.force (boolean): true 时跳过服务端缓存强制重新采集。
 */
async function load(options: { silent?: boolean; force?: boolean } = {}): Promise<void> {
  if (!props.agentId) return;
  if (options.silent) {
    refreshing.value = true;
  } else {
    loading.value = true;
  }
  errorText.value = "";
  try {
    processes.value = await MonitorAPI.agentProcesses(props.agentId, { force: options.force });
    lastLoadedAt.value = Date.now();
  } catch (error) {
    const message = error instanceof Error ? error.message : "获取进程列表失败";
    // 已有数据就保留（提示改为"这是上次数据"），否则才清空并弹提示。
    if (processes.value.length) {
      errorText.value = `刷新失败，当前显示的是上次数据：${message}`;
    } else {
      ElMessage.error(message);
    }
  } finally {
    loading.value = false;
    refreshing.value = false;
  }
}

/** startAgeTimer 启动新鲜度计时（1 秒粒度，与主机状态面板同一做法）。 */
function startAgeTimer(): void {
  stopAgeTimer();
  nowMs.value = Date.now();
  ageTimer = window.setInterval(() => (nowMs.value = Date.now()), 1000);
}

/** stopAgeTimer 停止新鲜度计时：抽屉关着时没有每秒重算的必要。 */
function stopAgeTimer(): void {
  if (ageTimer !== undefined) window.clearInterval(ageTimer);
  ageTimer = undefined;
}

// 跟随抽屉显隐启停计时器；immediate 让首帧与 visible 初值保持一致。
watch(
  () => props.visible,
  (visible) => (visible ? startAgeTimer() : stopAgeTimer()),
  {
    immediate: true,
  }
);
onBeforeUnmount(stopAgeTimer);

/** kill 结束进程：二次确认后调用，成功则刷新列表。 */
async function kill(row: MonitorProcessInfo): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确定结束进程 ${row.name || "未知"}（PID ${row.pid}，属主 ${row.user || "未知"}）吗？该操作不可撤销。`,
      "结束进程",
      { type: "warning", confirmButtonText: "结束进程", cancelButtonText: "取消" }
    );
  } catch {
    return; // 用户取消
  }
  killingPid.value = row.pid;
  try {
    await MonitorAPI.killAgentProcess(props.agentId, row.pid);
    ElMessage.success(`已结束进程 ${row.pid}`);
    await load();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "结束进程失败");
  } finally {
    killingPid.value = 0;
  }
}

/** restart 重启进程：仅对 systemd 托管的服务有效，后端按 cgroup 反查 unit 后 systemctl restart。 */
async function restart(row: MonitorProcessInfo): Promise<void> {
  const label = row.command || row.name || `PID ${row.pid}`;
  try {
    await ElMessageBox.confirm(
      `确定重启 ${label}（PID ${row.pid}）吗？该操作仅对 systemd 托管的服务有效，重启期间服务会短暂中断。`,
      "重启进程",
      { type: "warning", confirmButtonText: "重启", cancelButtonText: "取消" }
    );
  } catch {
    return; // 用户取消
  }
  restartingPid.value = row.pid;
  try {
    const result = await MonitorAPI.restartAgentProcess(props.agentId, row.pid);
    // 提示里必须给出「新进程号」：只报重启前的 PID，操作者会以为重启没生效（进程号没变）。
    const newPID = result?.mainPID ? `，新进程 PID ${result.mainPID}` : "";
    if (result && result.mainPID > 0 && !result.changed) {
      ElMessage.warning(
        `已执行重启，但 ${result.unit} 的主进程号仍为 ${result.mainPID}，可能未真正重启，请在列表中确认`
      );
    } else {
      ElMessage.success(`已重启 ${result?.unit || label}${newPID}`);
    }
    // 重启后进程号会变，刷新列表让操作者看到新进程。
    await load();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "重启进程失败");
  } finally {
    restartingPid.value = 0;
  }
}

/** formatBytes 把字节数格式化为可读文本。 */
function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return "-";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index += 1;
  }
  return `${value.toFixed(index === 0 ? 0 : 1)} ${units[index]}`;
}
</script>

<style scoped>
.process-toolbar {
  display: flex;
  gap: 8px;
  margin-bottom: 8px;
}
.filter-input {
  flex: 1;
}
.process-hint {
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.process-freshness {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.process-error {
  padding: 8px 10px;
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--el-color-danger);
  background: var(--el-color-danger-light-9);
  border-radius: 4px;
}
</style>
