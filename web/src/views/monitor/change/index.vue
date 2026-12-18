<template>
  <div class="monitor-page">
    <!-- 采集状态：记录数 + 存储用量 + 各源存活 -->
    <el-card v-loading="statsLoading" shadow="never" class="status-card">
      <template #header>
        <div class="card-header">
          <span>采集状态</span>
          <el-tag v-if="stats?.chain" size="small" :type="stats.chain.ok ? 'success' : 'danger'">
            {{ stats.chain.ok ? "变更链完整" : "变更链异常" }}
          </el-tag>
          <span v-if="stats?.chain" class="dim">{{ stats.chain.checked }} 条记录</span>
          <el-tag v-if="stats" size="small" type="info">已记录 {{ stats.stats.total }} 条</el-tag>
          <el-tag v-if="stats" size="small" effect="plain">
            {{ formatBytes(stats.stats.usage.diffBytes + stats.stats.usage.snapshotBytes) }}
          </el-tag>
          <div class="header-actions">
            <el-button size="small" :loading="verifying" @click="handleVerify">校验链</el-button>
            <el-button size="small" @click="ignoreVisible = true">忽略规则</el-button>
            <el-button size="small" :loading="loading" @click="reload">刷新</el-button>
          </div>
        </div>
      </template>

      <div class="health-row">
        <div v-for="item in stats?.health ?? []" :key="item.kind" class="health-item">
          <span
            class="dot"
            :class="{ alive: item.runningKnown ? item.running : item.alive }"
          ></span>
          <span>{{ item.label }}</span>
          <span class="dim">{{ item.count }} 条</span>
          <el-tooltip v-if="item.lastAt" placement="top" :content="`最近：${item.lastAt}`">
            <span class="dim">{{ sourceStatusText(item) }}</span>
          </el-tooltip>
        </div>
      </div>
      <div class="status-hint dim">
        变更记录只用于提供线索，永远不会触发自动处置 —— 这是防止攻击者通过修改配置诱导 Agent
        的安全设计。敏感文件（shadow、私钥、命令历史）不采集内容；配置里的密码在入库前已脱敏。
      </div>
    </el-card>

    <!-- 时间轴：尖峰可诊断（按类型拆分 + 可疑标记） -->
    <el-card shadow="never" class="timeline-card">
      <template #header>
        <div class="card-header">
          <span>变更时间轴</span>
          <div class="range-switch">
            <el-radio-group v-model="rangeHours" size="small" @change="loadTimeline">
              <el-radio-button :value="24">24h</el-radio-button>
              <el-radio-button :value="72">72h</el-radio-button>
              <el-radio-button :value="168">168h</el-radio-button>
            </el-radio-group>
          </div>
        </div>
      </template>
      <ECharts v-if="timelineOption" :options="timelineOption" height="220px" />
      <el-empty v-else description="该时间范围内没有变更" :image-size="60" />
    </el-card>

    <!-- 过滤：类型 + 判定 -->
    <div class="filter-bar">
      <el-select
        v-model="agentId"
        placeholder="全部主机"
        clearable
        class="agent-select"
        @change="reloadAll"
      >
        <el-option
          v-for="agent in agents"
          :key="agent.id"
          :label="agent.hostname || agent.id"
          :value="agent.id"
        />
      </el-select>

      <el-radio-group v-model="kindFilter" size="small" @change="reloadList">
        <el-radio-button value="">全部</el-radio-button>
        <el-radio-button v-for="(label, key) in KIND_LABELS" :key="key" :value="key">
          {{ label }}
        </el-radio-button>
      </el-radio-group>

      <el-radio-group v-model="verdictFilter" size="small" @change="reloadList">
        <el-radio-button value="">全部判定</el-radio-button>
        <el-radio-button value="suspicious">可疑</el-radio-button>
        <el-radio-button value="unclear">待观察</el-radio-button>
        <el-radio-button value="normal">正常</el-radio-button>
      </el-radio-group>

      <el-input
        v-model="keyword"
        placeholder="搜索对象 / 消息"
        clearable
        class="keyword-input"
        @keyup.enter="reloadList"
        @clear="reloadList"
      />
    </div>

    <!-- 列表 -->
    <el-card shadow="never">
      <div class="table-toolbar">
        <el-button
          v-hasPerm="'monitor:change:delete'"
          type="danger"
          plain
          :disabled="!hasSelection"
          @click="removeSelected"
        >
          删除所选{{ selectedCount ? `（${selectedCount}）` : "" }}
        </el-button>
      </div>
      <el-table
        ref="tableRef"
        v-loading="loading"
        :data="page.list"
        stripe
        @row-click="handleRowClick"
        @selection-change="handleSelectionChange"
      >
        <el-table-column type="selection" width="42" fixed="left" align="center" />
        <el-table-column label="时间" width="170">
          <template #default="{ row }">
            <div class="time-cell">
              <span>{{ formatTime(row.observedAt) }}</span>
              <span class="dim">{{ formatDate(row.observedAt) }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="主机" min-width="150" show-overflow-tooltip>
          <template #default="{ row }">
            <span>{{ agentName(row.agentId) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="kindTag(row.kind)">
              {{ row.kindLabel || KIND_LABELS[row.kind] || row.kind }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="对象" min-width="260" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="mono">{{ row.objectKey }}</span>
          </template>
        </el-table-column>
        <el-table-column label="变化" width="110">
          <template #default="{ row }">
            <span v-if="row.added || row.removed">
              <span class="add">+{{ row.added }}</span>
              <span class="del">−{{ row.removed }}</span>
            </span>
            <span v-else class="dim">—</span>
          </template>
        </el-table-column>
        <el-table-column label="操作者" width="140">
          <template #default="{ row }">
            <span v-if="row.actorUser">{{ row.actorUser }}</span>
            <span v-else class="dim">未知</span>
            <el-tag
              v-if="row.confidence === 'inferred'"
              size="small"
              type="warning"
              class="inferred-tag"
            >
              推测
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="判定" width="240">
          <template #default="{ row }">
            <el-tag size="small" :type="verdictTag(row.review?.verdict)" effect="plain">
              {{ row.verdictLabel || "正常" }}
              <span v-if="row.review" class="score">{{ row.review.score.toFixed(2) }}</span>
            </el-tag>
            <span v-if="row.incidentId" class="dim analysis-state">
              · {{ analysisStateText(row.incidentState?.status) }}
            </span>
            <el-tooltip
              v-if="row.campaignId"
              placement="top"
              :content="
                row.campaign?.title || '该变更已被判定为攻击链的持久化环节，并入同一条攻击链'
              "
            >
              <el-tag
                size="small"
                type="danger"
                effect="plain"
                class="campaign-tag"
                @click.stop="openCampaign(row.campaignId)"
              >
                已并入攻击链
              </el-tag>
            </el-tooltip>
            <el-tooltip
              v-if="row.reasons && row.reasons.length"
              placement="top"
              :content="row.reasons.join('；')"
            >
              <el-button
                link
                type="primary"
                size="small"
                class="reason-btn"
                :disabled="!row.incidentId"
                @click.stop="openAnalysis(row as ChangeEvent)"
              >
                分析
              </el-button>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="80" fixed="right">
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              size="small"
              @click.stop="openDetail(row as ChangeEvent)"
            >
              详情
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="pageNum"
          v-model:page-size="pageSize"
          :total="page.total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          @current-change="reloadList"
          @size-change="reloadList"
        />
      </div>
    </el-card>

    <ChangeDetailDrawer
      v-model="detailVisible"
      :agent-id="detailAgentId"
      :change-id="detailChangeId"
      @restored="reloadAll"
      @analysis="openAnalysisById"
      @ignore="openIgnoreFromChange"
      @campaign="openCampaign"
    />
    <ChangeIgnorePanel
      v-model="ignoreVisible"
      :agent-id="agentId"
      :prefill-pattern="ignorePrefill"
      @update:model-value="reloadAll"
    />
    <!-- 分析 = 打开该变更关联的事件中心事件（判定 / 处置 / 关联信号 / 动作链），
         与「详情」分开：「详情」看的是变更事实本身（复核理由 / diff / 回滚）。 -->
    <IncidentDetailDialog
      v-model="analysisVisible"
      :incident-id="analysisIncidentId"
      @changed="reloadAll"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import { ElMessage, ElMessageBox, type TableInstance } from "element-plus";

import ChangeAPI, { KIND_LABELS } from "@/api/change";
import type {
  ChangeEvent,
  ChangePage,
  ChangeStatsResult,
  ChangeTimeline,
  CollectHealth,
} from "@/api/change/types";
import MonitorAPI, { type MonitorAgent } from "@/api/monitor";
import { useTableSelection } from "@/composables";
import ECharts from "@/components/ECharts/index.vue";
import ChangeDetailDrawer from "./components/ChangeDetailDrawer.vue";
import ChangeIgnorePanel from "./components/ChangeIgnorePanel.vue";
import IncidentDetailDialog from "../event-center/components/IncidentDetailDialog.vue";

defineOptions({ name: "MonitorChange" });

const loading = ref(false);
const statsLoading = ref(false);
const verifying = ref(false);
const page = ref<ChangePage>({ list: [], total: 0 });
const pageNum = ref(1);
const pageSize = ref(10);
const tableRef = ref<TableInstance>();
/** 多选：选中的变更记录（agentId + id 成对定位）用于批量删除。 */
const {
  selectedCount,
  hasSelection,
  handleSelectionChange: onSelectionChange,
  clearSelection,
} = useTableSelection<ChangeEvent>();
/** 选中行数据：删除需要 agentId（事件 ID 只在单个 Agent 内唯一），不能只靠 ID 反查。 */
const selectedRows = ref<ChangeEvent[]>([]);

function handleSelectionChange(rows: ChangeEvent[]): void {
  selectedRows.value = rows;
  onSelectionChange(rows);
}

const stats = ref<ChangeStatsResult | null>(null);
const timeline = ref<ChangeTimeline | null>(null);
const rangeHours = ref(24);

const agents = ref<MonitorAgent[]>([]);
const agentId = ref("");

/** agentNames 主机 id → 主机名（列表展示关联主机用）。 */
const agentNames = computed<Record<string, string>>(() => {
  const map: Record<string, string> = {};
  for (const agent of agents.value) {
    map[agent.id] = agent.hostname || agent.id;
  }
  return map;
});

/** agentName 取变更关联的主机名，未知主机退回 agentId。 */
function agentName(id: string): string {
  if (!id) return "-";
  return agentNames.value[id] || id;
}
const kindFilter = ref("");
const verdictFilter = ref("");
const keyword = ref("");

const detailVisible = ref(false);
const detailAgentId = ref("");
const detailChangeId = ref("");
const ignoreVisible = ref(false);
const ignorePrefill = ref("");
const router = useRouter();
// 分析弹窗（事件中心事件详情）
const analysisVisible = ref(false);
const analysisIncidentId = ref("");

/** timelineOption 构造堆叠柱状图配置。
 *
 * 按类型堆叠 + 可疑单独一色：一小时内 200 条事件，是 200 次配置写入还是
 * 200 次软件包安装，含义完全不同；只有拆开才看得出尖峰是什么。
 */
const timelineOption = computed(() => {
  const buckets = timeline.value?.buckets ?? [];
  if (buckets.length === 0) return null;

  const labels = buckets.map((bucket) => formatHour(bucket.start));
  const kinds = Object.keys(KIND_LABELS);
  // 显式声明 series 元素类型：echarts 的 series 是联合类型，
  // 用 map 推导出的窄类型无法容纳后面追加的「可疑」条（字段集不同）。
  const series: Array<Record<string, unknown>> = kinds.map((kind) => ({
    name: KIND_LABELS[kind],
    type: "bar",
    stack: "total",
    barMaxWidth: 22,
    emphasis: { focus: "series" },
    data: buckets.map((bucket) => bucket.byKind[kind] ?? 0),
  }));
  // 可疑条数单独一条（不与类型堆叠混在一起），用醒目颜色压在顶部。
  series.push({
    name: "可疑",
    type: "bar",
    stack: "total",
    barMaxWidth: 22,
    itemStyle: { color: "#b91c1c" },
    data: buckets.map((bucket) => bucket.suspicious),
  });

  return {
    tooltip: { trigger: "axis", axisPointer: { type: "shadow" } },
    legend: { type: "scroll", bottom: 0, itemWidth: 10, itemHeight: 10 },
    grid: { left: 40, right: 16, top: 16, bottom: 48 },
    xAxis: { type: "category", data: labels, axisTick: { show: false } },
    yAxis: { type: "value", splitLine: { lineStyle: { type: "dashed" } } },
    series,
  };
});

/** reloadAll 重新加载统计、时间轴与列表。 */
async function reloadAll(): Promise<void> {
  await Promise.all([loadStats(), loadTimeline(), reloadList()]);
}

/** loadStats 加载统计与采集健康度。 */
async function loadStats(): Promise<void> {
  statsLoading.value = true;
  try {
    stats.value = await ChangeAPI.getChangeStats(agentId.value || undefined);
  } finally {
    statsLoading.value = false;
  }
}

/** loadTimeline 加载时间轴。 */
async function loadTimeline(): Promise<void> {
  const to = new Date();
  const from = new Date(to.getTime() - rangeHours.value * 3600 * 1000);
  timeline.value = await ChangeAPI.getChangeTimeline({
    agentId: agentId.value || undefined,
    from: from.toISOString(),
    to: to.toISOString(),
    // 24h 用 1 小时桶，72h/168h 用 6 小时桶，避免柱子过密。
    bucket: rangeHours.value <= 24 ? "1h" : "6h",
  });
}

/** reloadList 加载列表。 */
async function reloadList(): Promise<void> {
  loading.value = true;
  try {
    page.value = await ChangeAPI.getChanges({
      agentId: agentId.value || undefined,
      kind: kindFilter.value || undefined,
      verdict: verdictFilter.value || undefined,
      keyword: keyword.value.trim() || undefined,
      pageNum: pageNum.value,
      pageSize: pageSize.value,
    });
    clearSelection();
    tableRef.value?.clearSelection();
  } finally {
    loading.value = false;
  }
}

/** handleRowClick 点击行打开详情；勾选列上的点击不触发详情抽屉。 */
function handleRowClick(row: ChangeEvent, column?: { type?: string } | null): void {
  if (column?.type === "selection") return;
  openDetail(row);
}

/** removeSelected 批量删除选中的变更记录（连带差异/复核/快照，不可逆，先确认）。 */
async function removeSelected(): Promise<void> {
  const keys = selectedRows.value.map((item) => ({ agentId: item.agentId, id: item.id }));
  if (!keys.length) return;
  try {
    await ElMessageBox.confirm(
      `确认删除选中的 ${keys.length} 条变更记录？差异正文、复核结果与快照索引会一并删除，此操作不可撤销。`,
      "删除变更记录",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    const res = await ChangeAPI.deleteChanges(keys);
    ElMessage.success(`已删除 ${res.removed} 条变更记录`);
    // 整页被删空时回退一页，避免停在空页
    if (pageNum.value > 1 && res.removed >= page.value.list.length) {
      pageNum.value -= 1;
    }
    await reloadAll();
  } catch {
    // 拦截器已提示
  }
}

/** reload 刷新全部。 */
async function reload(): Promise<void> {
  await reloadAll();
}

/** handleVerify 校验哈希链。 */
async function handleVerify(): Promise<void> {
  verifying.value = true;
  try {
    const status = await ChangeAPI.verifyChain(agentId.value || undefined);
    if (status.ok) {
      ElMessage.success(`链完整（已校验 ${status.checked} 条记录）`);
      return;
    }
    await ElMessageBox.alert(
      `发现 ${status.breaks?.length ?? 0} 处断点：\n${(status.breaks ?? []).slice(0, 5).join("\n")}`,
      "哈希链校验失败",
      { type: "error" }
    );
  } finally {
    verifying.value = false;
  }
}

/** openDetail 打开详情抽屉（变更事实本身）。 */
function openDetail(row: ChangeEvent): void {
  detailAgentId.value = row.agentId;
  detailChangeId.value = row.id;
  detailVisible.value = true;
}

/** openAnalysisById 按事件 ID 打开分析弹窗（详情抽屉里点「分析」时调用）。 */
function openAnalysisById(incidentId: string): void {
  analysisIncidentId.value = incidentId;
  analysisVisible.value = true;
}

/** sourceStatusText 采集源状态文案：优先 Agent 心跳上报的真实运行态。 */
function sourceStatusText(item: CollectHealth): string {
  if (item.runningKnown) return item.running ? "运行中" : "未运行";
  return item.alive ? "运行中" : "近期无变更";
}

/** analysisStateText 事件分析状态文案（对齐 OpsMini 等待分析/分析中/已分析）。 */
function analysisStateText(status?: string): string {
  if (!status) return "等待分析";
  if (["triggered", "running", "awaiting_approval"].includes(status)) return "分析中";
  if (["resolved", "failed", "resolved_unverified", "taken_over"].includes(status)) return "已分析";
  if (status === "ignored") return "已忽略";
  return "等待分析";
}

/** openIgnoreFromChange 从变更详情打开忽略规则面板并预填父目录 /*。 */
function openIgnoreFromChange(pattern: string): void {
  ignorePrefill.value = pattern;
  ignoreVisible.value = true;
}

/** openCampaign 跳转到事件中心攻击链页签并打开对应攻击链。 */
function openCampaign(campaignId?: string): void {
  if (!campaignId) return;
  detailVisible.value = false;
  router.push({ path: "/monitor/event-center", query: { tab: "campaigns", campaignId } });
}

/** openAnalysis 打开事件中心的事件详情弹窗（分析）。 */
function openAnalysis(row: ChangeEvent): void {
  if (!row.incidentId) {
    ElMessage.info("该变更的信号尚未进入事件中心，暂无关联事件可分析");
    return;
  }
  analysisIncidentId.value = row.incidentId;
  analysisVisible.value = true;
}

/** kindTag 类型标签样式。 */
function kindTag(kind: string): "info" | "success" | "warning" | "primary" | "danger" {
  switch (kind) {
    case "config":
      return "primary";
    case "package":
      return "info";
    case "service":
      return "success";
    case "account":
      return "danger";
    case "firewall":
      return "warning";
    default:
      return "info";
  }
}

/** verdictTag 判定标签样式。 */
function verdictTag(verdict?: string): "success" | "warning" | "danger" {
  if (verdict === "suspicious") return "danger";
  if (verdict === "unclear") return "warning";
  return "success";
}

/** formatTime 取时分秒。 */
function formatTime(value: string): string {
  return value.replace("T", " ").slice(11, 19);
}

/** formatDate 取日期。 */
function formatDate(value: string): string {
  return value.slice(0, 10);
}

/** formatHour 时间轴横轴标签。 */
function formatHour(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return `${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")} ${String(date.getHours()).padStart(2, "0")}:00`;
}

/** formatBytes 人类可读容量。 */
function formatBytes(bytes: number): string {
  if (!bytes) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let value = bytes;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index++;
  }
  return `${value.toFixed(index === 0 ? 0 : 1)} ${units[index]}`;
}

onMounted(async () => {
  // 主机列表用于下拉：变更列表默认看全部主机，选中某台才过滤。
  try {
    const result = await MonitorAPI.getAgents({ pageNum: 1, pageSize: 500 });
    agents.value = result.list ?? [];
  } catch {
    agents.value = [];
  }
  await reloadAll();
});
</script>

<style scoped>
.monitor-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
}
.card-header {
  display: flex;
  gap: 10px;
  align-items: center;
}
.header-actions {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
.health-row {
  display: flex;
  flex-wrap: wrap;
  gap: 18px;
}
.health-item {
  display: flex;
  gap: 6px;
  align-items: center;
  font-size: 13px;
}
.dot {
  width: 8px;
  height: 8px;
  background: var(--el-color-info-light-5);
  border-radius: 50%;
}
.dot.alive {
  background: #15803d;
}
.status-hint {
  margin-top: 10px;
  line-height: 1.6;
}
.range-switch {
  margin-left: auto;
}
.filter-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}
.agent-select {
  width: 180px;
}
.keyword-input {
  width: 200px;
  margin-left: auto;
}
.table-toolbar {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 10px;
}
.time-cell {
  display: flex;
  flex-direction: column;
  line-height: 1.4;
}
.mono {
  font-family: var(--el-font-family-mono, monospace);
  font-size: 12px;
}
.add {
  margin-right: 6px;
  color: #15803d;
}
.del {
  color: #b91c1c;
}
.dim {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.score {
  margin-left: 4px;
  font-size: 11px;
}
.reason-btn {
  margin-left: 6px;
}
.campaign-tag {
  margin-left: 6px;
  cursor: pointer;
}
.inferred-tag {
  margin-left: 4px;
}
.analysis-state {
  margin-left: 4px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
</style>
