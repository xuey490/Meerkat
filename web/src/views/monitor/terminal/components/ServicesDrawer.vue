<template>
  <el-drawer
    :model-value="visible"
    :title="`系统服务 - ${agentLabel || agentId}`"
    size="980px"
    @update:model-value="(value: boolean) => emit('update:visible', value)"
    @open="onOpen"
  >
    <div class="services-toolbar">
      <el-input
        v-model="keyword"
        size="small"
        placeholder="搜索服务"
        clearable
        class="filter-input"
      />
      <el-button size="small" :icon="Refresh" :loading="loading || refreshing" @click="reload">
        刷新
      </el-button>
    </div>

    <!-- 新鲜度提示：有旧数据时先画出来、后台再刷新，这里说明眼前的数字有多旧 -->
    <div v-if="freshnessText" class="services-freshness">{{ freshnessText }}</div>

    <div v-if="errorText" class="services-error">{{ errorText }}</div>

    <el-table
      v-loading="loading"
      :data="filtered"
      height="calc(100vh - 210px)"
      size="small"
      stripe
      :row-style="{ cursor: 'pointer' }"
      @row-click="openDetail"
    >
      <el-table-column prop="unit" label="单元" min-width="220" sortable show-overflow-tooltip />
      <el-table-column prop="active" label="状态" width="100" sortable>
        <template #default="{ row }">
          <span class="svc-state" :class="row.active">{{ row.active || "-" }}</span>
        </template>
      </el-table-column>
      <el-table-column prop="startup" label="自启" width="110" sortable>
        <template #default="{ row }">{{ row.startup || "-" }}</template>
      </el-table-column>
      <el-table-column label="描述" min-width="240" show-overflow-tooltip>
        <template #default="{ row }">{{ row.description || row.unit }}</template>
      </el-table-column>
      <el-table-column label="操作" width="120" fixed="right">
        <template #default="{ row }">
          <!-- 受保护的服务：入口置灰，并把服务端给出的原因挂在 tooltip 上，
               让操作者知道「为什么这个不能点」，而不是以为界面坏了。 -->
          <el-tooltip :disabled="!row.protected" :content="row.blockReason" placement="left">
            <span>
              <el-dropdown
                v-hasPerm="'monitor:ssh:service:manage'"
                :disabled="row.protected || Boolean(operatingUnit)"
                trigger="click"
                @command="(command: string) => operate(row as MonitorServiceUnit, command)"
              >
                <el-button size="small" :loading="operatingUnit === row.unit">操作 ▾</el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="start">启动</el-dropdown-item>
                    <el-dropdown-item command="stop">停止</el-dropdown-item>
                    <el-dropdown-item command="restart">重启</el-dropdown-item>
                    <el-dropdown-item command="enable">开机自启</el-dropdown-item>
                    <el-dropdown-item command="disable">禁用自启</el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </span>
          </el-tooltip>
        </template>
      </el-table-column>
    </el-table>

    <!-- 二级抽屉：点击某一行后展开该服务的详情与日志 -->
    <ServiceDetailDrawer v-model:visible="detailVisible" :agent-id="agentId" :unit="detailUnit" />
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { Refresh } from "@element-plus/icons-vue";

import MonitorAPI, { type MonitorServiceUnit } from "@/api/monitor";
import ServiceDetailDrawer from "./ServiceDetailDrawer.vue";

defineOptions({ name: "MonitorServicesDrawer" });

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

/** actionLabels 操作的中文名，用于按钮提示与结果消息。 */
const actionLabels: Record<string, string> = {
  start: "启动",
  stop: "停止",
  restart: "重启",
  enable: "设置开机自启",
  disable: "禁用开机自启",
};

/**
 * destructiveActions 需要二次确认的操作。
 *
 * 只把「会中断服务」或「会改变开机行为」的动作纳入确认：启动与开机自启是增量操作，
 * 失败了大不了没生效；停止 / 重启会立刻中断业务，禁用自启则会影响故障恢复，
 * 三者都值得让操作者再看一眼目标单元名。
 */
const destructiveActions = new Set(["stop", "restart", "disable"]);

/** impactHints 二次确认里对后果的一句话说明。 */
const impactHints: Record<string, string> = {
  stop: "该服务会立即停止，依赖它的业务会中断。",
  restart: "该服务会先停止再启动，期间会短暂中断。",
  disable: "取消后，主机重启将不再自动拉起该服务。",
};

const loading = ref(false);
/** refreshing 后台刷新中：屏幕上已有上一次的数据，此时不该再盖一层 loading 遮罩。 */
const refreshing = ref(false);
/** lastLoadedAt 上次成功取到数据的时刻；0 表示还没取到过。 */
const lastLoadedAt = ref(0);
const keyword = ref("");
const units = ref<MonitorServiceUnit[]>([]);
const errorText = ref("");
/** operatingUnit 正在操作的服务名：只让对应行的按钮转圈，避免整表 loading。 */
const operatingUnit = ref("");
/** 二级详情抽屉的显隐与目标单元。 */
const detailVisible = ref(false);
const detailUnit = ref("");
/** nowMs 本地时钟，仅用于算「数据更新于 N 秒前」；抽屉不可见时停表。 */
const nowMs = ref(Date.now());
let ageTimer: number | undefined;

/**
 * openDetail 点击列表行时打开二级详情抽屉。
 *
 * 必须排除操作列：那一列的点击是在和下拉菜单交互，若同时弹出详情会互相干扰。
 * Element Plus 的 row-click 会带上被点击的列，用它判断即可。
 */
function openDetail(row: MonitorServiceUnit, column: { label?: string } | null): void {
  if (column?.label === "操作") return;
  detailUnit.value = row.unit;
  detailVisible.value = true;
}

/** filtered 按关键字过滤：单元名与描述都能搜。 */
const filtered = computed(() => {
  const text = keyword.value.trim().toLowerCase();
  if (!text) return units.value;
  return units.value.filter((item) =>
    [item.unit, item.description, item.active, item.startup].some((field) =>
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
 * 关掉再打开也因此不再需要重新等待——服务端 15 秒内的缓存会让这次请求毫秒返回。
 */
function onOpen(): void {
  void load({ silent: units.value.length > 0 });
}

/** reload 手动刷新：带 refresh 跳过服务端缓存强制重新采集（这条路径必须真的去查）。 */
function reload(): void {
  void load({ force: true });
}

/**
 * load 拉取服务清单。
 *
 * 不做轮询：后端每次查询都会新建 SSH 连接。失败原因留在抽屉里展示（拦截器已弹过提示）。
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
    units.value = await MonitorAPI.getAgentServices(props.agentId, { force: options.force });
    lastLoadedAt.value = Date.now();
  } catch (error) {
    const message = error instanceof Error ? error.message : "获取服务列表失败";
    if (units.value.length) {
      // 已有数据就不要清空：一次网络抖动不该让眼前的列表凭空消失。
      errorText.value = `刷新失败，当前显示的是上次数据：${message}`;
    } else {
      units.value = [];
      errorText.value = message;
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

/**
 * operate 执行服务操作。
 *
 * 目标机上的拦截在服务端（servicelist.go）：受保护的单元即便绕过界面直接调接口也会被拒。
 * 这里多一道 protected 判断只是为了不去发起注定失败的请求。
 */
async function operate(row: MonitorServiceUnit, action: string): Promise<void> {
  if (row.protected) return;
  const label = actionLabels[action] ?? action;

  if (destructiveActions.has(action)) {
    try {
      await ElMessageBox.confirm(
        `确认${label} ${row.unit} 吗？${impactHints[action] ?? ""}`,
        `${label}服务`,
        { type: "warning", confirmButtonText: `确认${label}`, cancelButtonText: "取消" }
      );
    } catch {
      return; // 用户取消
    }
  }

  operatingUnit.value = row.unit;
  try {
    await MonitorAPI.operateAgentService(props.agentId, row.unit, action);
    ElMessage.success(`已${label} ${row.unit}`);
    // 状态与自启都会变化，重新拉一次让列表与实际一致。
    await load();
  } catch {
    // 请求拦截器已弹出服务端返回的原因（含核心服务被拦截的说明）。
  } finally {
    operatingUnit.value = "";
  }
}
</script>

<style scoped>
.services-toolbar {
  display: flex;
  gap: 8px;
  margin-bottom: 10px;
}
.filter-input {
  flex: 1;
}
.services-freshness {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.services-error {
  padding: 8px 10px;
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--el-color-danger);
  background: var(--el-color-danger-light-9);
  border-radius: 4px;
}
.svc-state {
  color: var(--el-text-color-secondary);
}
.svc-state.active {
  color: var(--el-color-success);
}
.svc-state.failed {
  color: var(--el-color-danger);
}
</style>
