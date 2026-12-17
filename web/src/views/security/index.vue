<template>
  <div class="flex flex-col gap-4 p-5">
    <!-- 总览 -->
    <el-card shadow="never">
      <template #header>
        <div class="flex items-center justify-between">
          <span>安全总览</span>
          <el-button
            v-hasPerm="'security:scan'"
            type="primary"
            size="small"
            :loading="scanning"
            @click="runScan"
          >
            立即体检
          </el-button>
        </div>
      </template>

      <div v-loading="overviewLoading" class="flex flex-wrap items-center gap-8">
        <div class="flex flex-y-center gap-4">
          <el-progress
            type="dashboard"
            :percentage="overview.total"
            :width="120"
            :color="scoreColor"
            :stroke-width="10"
          >
            <div class="score-box">
              <div class="score-num">{{ overview.total }}</div>
              <div class="score-unit">综合得分</div>
            </div>
          </el-progress>
          <div class="flex flex-col gap-2">
            <el-tag :type="gradeTagType" size="large">{{ overview.grade || "暂无评分" }}</el-tag>
            <span class="text-xs text-[var(--el-text-color-secondary)]">
              {{ formatTime(overview.scoredAt) || "尚未评分" }}
            </span>
          </div>
        </div>

        <div class="min-w-[280px] flex-1">
          <div v-for="m in moduleScores" :key="m.key" class="mb-2 flex flex-y-center gap-3">
            <span class="w-20 shrink-0 text-sm">{{ m.label }}</span>
            <el-progress
              class="flex-1"
              :percentage="m.percent"
              :stroke-width="10"
              :color="scoreColor"
              :show-text="false"
            />
            <span class="w-14 shrink-0 text-right text-sm text-[var(--el-text-color-secondary)]">
              {{ m.value }} / {{ m.max }}
            </span>
          </div>
        </div>

        <div class="w-full">
          <div
            v-for="(text, key) in overview.modules"
            :key="key"
            class="text-xs leading-6 text-[var(--el-text-color-secondary)]"
          >
            <span class="font-medium text-[var(--el-text-color-regular)]">
              {{ moduleLabel(String(key)) }}：
            </span>
            {{ text }}
          </div>
        </div>
      </div>
    </el-card>

    <el-card shadow="never">
      <el-tabs v-model="activeTab" @tab-change="onTabChange">
        <!-- 基线体检 -->
        <el-tab-pane label="基线体检" name="baseline">
          <div class="mb-3 flex justify-end">
            <el-button
              v-hasPerm="'security:scan'"
              type="primary"
              size="small"
              :loading="scanning"
              @click="runScan"
            >
              开始体检
            </el-button>
          </div>
          <el-table v-loading="baselineLoading" :data="baselineList" stripe size="small">
            <el-table-column prop="category" label="分类" width="110" show-overflow-tooltip />
            <el-table-column prop="title" label="检查项" min-width="180" show-overflow-tooltip />
            <el-table-column label="状态" width="90">
              <template #default="{ row }">
                <el-tag :type="baselineTagType(row as BaselineResult)" size="small">
                  {{ baselineLabel(row as BaselineResult) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="detail" label="明细" min-width="240" show-overflow-tooltip />
            <el-table-column
              prop="suggestion"
              label="修复建议"
              min-width="220"
              show-overflow-tooltip
            />
            <el-table-column prop="weight" label="权重" width="70" />
          </el-table>
        </el-tab-pane>

        <!-- 登录安全 -->
        <el-tab-pane label="登录安全" name="login">
          <div v-loading="loginLoading">
            <el-alert
              v-if="loginReport.message"
              type="info"
              :closable="false"
              show-icon
              :title="loginReport.message"
              class="mb-3"
            />
            <div class="mb-3 flex flex-wrap items-center gap-6">
              <el-statistic title="24h 失败登录" :value="loginReport.failedCount" />
              <el-statistic title="24h 成功登录" :value="loginReport.successCount" />
              <span class="text-xs text-[var(--el-text-color-secondary)]">
                数据源：{{ loginReport.logFile || "—" }}
              </span>
            </div>

            <div class="login-block">
              <div class="block-title">疑似暴力破解目标（同账户失败 ≥ 5 次）</div>
              <el-table :data="loginReport.bruteForce" stripe size="small">
                <el-table-column prop="user" label="账户" min-width="140" />
                <el-table-column prop="count" label="失败次数" width="110" />
                <el-table-column label="来源 IP" min-width="240">
                  <template #default="{ row }">
                    <span>{{ (row as BruteTarget).ips.join("、") }}</span>
                  </template>
                </el-table-column>
              </el-table>
            </div>

            <div class="login-block">
              <div class="block-title">失败次数最多的来源 IP（前 10）</div>
              <el-table :data="loginReport.topFailedIps" stripe size="small">
                <el-table-column prop="ip" label="IP" min-width="180" />
                <el-table-column prop="count" label="失败次数" width="110" />
              </el-table>
            </div>

            <div class="login-block">
              <div class="block-title">异常登录</div>
              <el-table :data="loginReport.anomalies" stripe size="small">
                <el-table-column prop="time" label="时间" min-width="160" />
                <el-table-column prop="user" label="账户" min-width="120" />
                <el-table-column prop="ip" label="来源 IP" min-width="140" />
                <el-table-column
                  prop="reason"
                  label="判定原因"
                  min-width="200"
                  show-overflow-tooltip
                />
              </el-table>
            </div>
          </div>
        </el-tab-pane>

        <!-- 防火墙 -->
        <el-tab-pane label="防火墙" name="firewall">
          <div v-loading="firewallLoading">
            <div class="mb-3 flex flex-y-center gap-3">
              <span>
                后端：
                <el-tag size="small" type="info">{{ firewallState.backend || "未知" }}</el-tag>
              </span>
              <span>
                状态：
                <el-tag size="small" :type="firewallState.enabled ? 'success' : 'danger'">
                  {{ firewallState.enabled ? "已启用" : "未启用" }}
                </el-tag>
              </span>
              <el-button
                v-hasPerm="'security:firewall'"
                type="primary"
                size="small"
                :disabled="firewallState.enabled"
                @click="toggleFirewall(true)"
              >
                启用
              </el-button>
              <el-tooltip
                :disabled="firewallState.backend !== 'iptables'"
                content="iptables 后端不支持停用，请改用 firewalld / ufw"
                placement="top"
              >
                <span>
                  <el-button
                    v-hasPerm="'security:firewall'"
                    type="danger"
                    plain
                    size="small"
                    :disabled="!firewallState.enabled || firewallState.backend === 'iptables'"
                    @click="toggleFirewall(false)"
                  >
                    停用
                  </el-button>
                </span>
              </el-tooltip>
            </div>

            <el-form inline class="mb-3">
              <el-form-item label="端口">
                <el-input-number
                  v-model="fwForm.port"
                  :min="1"
                  :max="65535"
                  controls-position="right"
                  style="width: 130px"
                />
              </el-form-item>
              <el-form-item label="协议">
                <el-select v-model="fwForm.proto" style="width: 90px">
                  <el-option label="TCP" value="tcp" />
                  <el-option label="UDP" value="udp" />
                </el-select>
              </el-form-item>
              <el-form-item label="动作">
                <el-radio-group v-model="fwForm.action">
                  <el-radio-button value="allow">放行</el-radio-button>
                  <el-radio-button value="block">封禁</el-radio-button>
                </el-radio-group>
              </el-form-item>
              <el-form-item>
                <el-button
                  v-hasPerm="'security:firewall'"
                  type="primary"
                  :loading="fwSubmitting"
                  @click="submitFwPort"
                >
                  应用
                </el-button>
              </el-form-item>
            </el-form>

            <el-table :data="firewallState.rules" stripe size="small">
              <el-table-column prop="proto" label="协议" width="80">
                <template #default="{ row }">
                  <span>{{ (row as FirewallRule).proto || "—" }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="port" label="端口" min-width="120" show-overflow-tooltip />
              <el-table-column label="动作" width="90">
                <template #default="{ row }">
                  <el-tag
                    :type="(row as FirewallRule).action === 'allow' ? 'success' : 'danger'"
                    size="small"
                  >
                    {{ (row as FirewallRule).action === "allow" ? "放行" : "拒绝" }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column label="来源" width="100">
                <template #default="{ row }">
                  <el-tag v-if="(row as FirewallRule).managed" size="small" type="primary">
                    面板创建
                  </el-tag>
                  <span v-else class="text-xs text-[var(--el-text-color-secondary)]">系统已有</span>
                </template>
              </el-table-column>
              <el-table-column prop="raw" label="原始规则" min-width="220" show-overflow-tooltip />
              <el-table-column label="操作" width="90">
                <template #default="{ row }">
                  <el-button
                    v-if="(row as FirewallRule).managed"
                    v-hasPerm="'security:firewall'"
                    type="danger"
                    size="small"
                    link
                    @click="deleteRule(row as FirewallRule)"
                  >
                    删除
                  </el-button>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </el-tab-pane>

        <!-- 文件完整性 -->
        <el-tab-pane label="文件完整性" name="fim">
          <div v-loading="fimLoading">
            <div class="mb-3 flex justify-end">
              <el-button
                v-hasPerm="'security:fim'"
                type="danger"
                plain
                size="small"
                :loading="fimRebuilding"
                @click="rebuildBaseline"
              >
                重建基线
              </el-button>
            </div>

            <div class="login-block">
              <div class="block-title">监控基线（{{ fimBaselines.length }} 个路径）</div>
              <el-table :data="fimBaselines" stripe size="small">
                <el-table-column prop="path" label="路径" min-width="260" show-overflow-tooltip />
                <el-table-column label="SHA256" min-width="160">
                  <template #default="{ row }">
                    <span class="font-mono">{{ (row as FimBaseline).sha256.slice(0, 12) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="启用" width="80">
                  <template #default="{ row }">
                    <el-tag :type="(row as FimBaseline).enabled ? 'success' : 'info'" size="small">
                      {{ (row as FimBaseline).enabled ? "是" : "否" }}
                    </el-tag>
                  </template>
                </el-table-column>
                <el-table-column label="修改时间" min-width="160">
                  <template #default="{ row }">
                    <span>{{ formatTime((row as FimBaseline).modTime) }}</span>
                  </template>
                </el-table-column>
              </el-table>
            </div>

            <div class="login-block">
              <div class="block-title">变更事件</div>
              <el-table :data="fimChanges" stripe size="small">
                <el-table-column prop="path" label="路径" min-width="240" show-overflow-tooltip />
                <el-table-column label="级别" width="90">
                  <template #default="{ row }">
                    <el-tag
                      :type="(row as FimChange).level === 'critical' ? 'danger' : 'warning'"
                      size="small"
                    >
                      {{ (row as FimChange).level === "critical" ? "严重" : "警告" }}
                    </el-tag>
                  </template>
                </el-table-column>
                <el-table-column
                  prop="message"
                  label="说明"
                  min-width="220"
                  show-overflow-tooltip
                />
                <el-table-column label="时间" min-width="160">
                  <template #default="{ row }">
                    <span>{{ formatTime((row as FimChange).createdAt) }}</span>
                  </template>
                </el-table-column>
              </el-table>
            </div>
          </div>
        </el-tab-pane>

        <!-- 威胁检测 -->
        <el-tab-pane label="威胁检测" name="threat">
          <div v-loading="threatLoading">
            <div class="mb-3 flex justify-end">
              <el-button
                v-hasPerm="'security:threat'"
                type="primary"
                size="small"
                :loading="threatScanning"
                @click="scanThreatsNow"
              >
                立即扫描
              </el-button>
            </div>
            <el-table :data="threats" stripe size="small">
              <el-table-column prop="kind" label="类型" width="110" show-overflow-tooltip />
              <el-table-column label="严重度" width="90">
                <template #default="{ row }">
                  <el-tag :type="threatTagType(row as ThreatFinding)" size="small">
                    {{ threatLabel(row as ThreatFinding) }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column prop="name" label="名称" min-width="200" show-overflow-tooltip />
              <el-table-column prop="detail" label="详情" min-width="240" show-overflow-tooltip />
              <el-table-column label="首次发现" min-width="150">
                <template #default="{ row }">
                  <span>{{ formatTime((row as ThreatFinding).firstSeen) }}</span>
                </template>
              </el-table-column>
              <el-table-column label="最近发现" min-width="150">
                <template #default="{ row }">
                  <span>{{ formatTime((row as ThreatFinding).lastSeen) }}</span>
                </template>
              </el-table-column>
              <el-table-column label="状态" width="90">
                <template #default="{ row }">
                  <el-tag
                    :type="(row as ThreatFinding).status === 'active' ? 'danger' : 'success'"
                    size="small"
                  >
                    {{ (row as ThreatFinding).status === "active" ? "未处理" : "已处理" }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column label="操作" width="110" fixed="right">
                <template #default="{ row }">
                  <el-button
                    v-if="(row as ThreatFinding).status === 'active'"
                    v-hasPerm="'security:threat'"
                    type="primary"
                    size="small"
                    link
                    @click="resolveThreatRow(row as ThreatFinding)"
                  >
                    标记已处理
                  </el-button>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </el-tab-pane>

        <!-- 多机体检 -->
        <el-tab-pane label="多机体检" name="agents">
          <div v-loading="agentsLoading">
            <!-- 全平台基线汇总 -->
            <div class="fleet-summary">
              <div class="fleet-score">
                <span class="fleet-score-value">
                  {{ platformScanned > 0 ? platformAvgScore : "—" }}
                </span>
                <span class="fleet-score-label">全平台基线得分（已扫描主机均分 / 40）</span>
              </div>
              <div class="fleet-meta">
                <span>已扫描 {{ platformScanned }} / {{ platformTotal }} 台</span>
                <el-button
                  v-hasPerm="'security:scan'"
                  type="primary"
                  size="small"
                  :loading="batchDispatching"
                  @click="batchDispatchOnline"
                >
                  一键下发在线主机
                </el-button>
                <el-button size="small" @click="fetchAgentScans">刷新</el-button>
              </div>
            </div>
            <el-table :data="agentScans" stripe size="small">
              <el-table-column label="主机" min-width="220" show-overflow-tooltip>
                <template #default="{ row }">
                  <div class="fleet-host">
                    <span class="fleet-hostname">{{ (row as AgentScanSummary).hostname }}</span>
                    <span class="fleet-hostmeta">
                      {{ (row as AgentScanSummary).agentId }} ·
                      {{ (row as AgentScanSummary).ip || "—" }}
                    </span>
                  </div>
                </template>
              </el-table-column>
              <el-table-column label="在线状态" width="100">
                <template #default="{ row }">
                  <el-tag size="small" :type="stateTagType((row as AgentScanSummary).onlineState)">
                    {{ stateLabel((row as AgentScanSummary).onlineState) }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column label="得分" width="110">
                <template #default="{ row }">
                  <span
                    v-if="(row as AgentScanSummary).score !== null"
                    :class="Number((row as AgentScanSummary).score) < 24 ? 'score-bad' : ''"
                  >
                    {{ (row as AgentScanSummary).score }} / 40
                  </span>
                  <el-tag v-else size="small" type="info">未扫描</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="扫描时间" min-width="160">
                <template #default="{ row }">
                  <span>{{ formatScannedAt((row as AgentScanSummary).scannedAt) }}</span>
                </template>
              </el-table-column>
              <el-table-column label="操作" width="180" fixed="right">
                <template #default="{ row }">
                  <el-button
                    v-if="(row as AgentScanSummary).score !== null"
                    type="primary"
                    size="small"
                    link
                    @click="openAgentDetail(row as AgentScanSummary)"
                  >
                    查看明细
                  </el-button>
                  <el-button
                    v-hasPerm="'security:scan'"
                    type="primary"
                    size="small"
                    link
                    :loading="agentScanTriggering === (row as AgentScanSummary).agentId"
                    @click="triggerScan(row as AgentScanSummary)"
                  >
                    下发扫描
                  </el-button>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </el-tab-pane>
      </el-tabs>
    </el-card>

    <!-- 单机基线明细 -->
    <el-drawer v-model="drawerVisible" :title="`基线明细：${drawerAgentId}`" size="55%">
      <el-table v-loading="drawerLoading" :data="drawerRows" stripe size="small">
        <el-table-column prop="category" label="分类" width="100" show-overflow-tooltip />
        <el-table-column prop="title" label="检查项" min-width="170" show-overflow-tooltip />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="baselineTagType(row as BaselineResult)" size="small">
              {{ baselineLabel(row as BaselineResult) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="detail" label="明细" min-width="220" show-overflow-tooltip />
        <el-table-column prop="suggestion" label="修复建议" min-width="200" show-overflow-tooltip />
      </el-table>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import SecurityAPI from "@/api/security";
import type {
  AgentScanSummary,
  BaselineResult,
  FimBaseline,
  FimChange,
  FirewallRule,
  FirewallState,
  LoginReport,
  SecurityOverview,
  ThreatFinding,
} from "@/api/security";

defineOptions({ name: "SecurityCenter" });

/** 暴破目标行（与 LoginReport.bruteForce 元素同构）。 */
type BruteTarget = { user: string; count: number; ips: string[] };

/** ElTag 的可用 type 集合。 */
type TagType = "success" | "warning" | "danger" | "info" | "primary";

const BASELINE_TAG: Record<BaselineResult["status"], TagType> = {
  pass: "success",
  warn: "warning",
  fail: "danger",
};
const BASELINE_LABEL: Record<BaselineResult["status"], string> = {
  pass: "通过",
  warn: "警告",
  fail: "不通过",
};
const baselineTagType = (row: BaselineResult): TagType => BASELINE_TAG[row.status] ?? "info";
const baselineLabel = (row: BaselineResult): string => BASELINE_LABEL[row.status] ?? row.status;

const THREAT_TAG: Record<ThreatFinding["severity"], TagType> = {
  info: "info",
  warning: "warning",
  critical: "danger",
};
const THREAT_LABEL: Record<ThreatFinding["severity"], string> = {
  info: "提示",
  warning: "警告",
  critical: "严重",
};
const threatTagType = (row: ThreatFinding): TagType => THREAT_TAG[row.severity] ?? "info";
const threatLabel = (row: ThreatFinding): string => THREAT_LABEL[row.severity] ?? row.severity;

// ---------------- 总览 ----------------
const overviewLoading = ref(false);
const scanning = ref(false);
const overview = reactive<SecurityOverview>({
  total: 0,
  grade: "",
  baseline: 0,
  login: 0,
  firewall: 0,
  fim: 0,
  threat: 0,
  modules: {},
  scoredAt: "",
});

const scoreColor = (percentage: number): string => {
  if (percentage >= 85) return "var(--el-color-success)";
  if (percentage >= 70) return "var(--el-color-primary)";
  if (percentage >= 50) return "var(--el-color-warning)";
  return "var(--el-color-danger)";
};

const gradeTagType = computed(() => {
  const map: Record<string, "success" | "primary" | "warning" | "danger"> = {
    优秀: "success",
    良好: "primary",
    一般: "warning",
    危险: "danger",
  };
  return map[overview.grade] ?? "info";
});

/** moduleScores 五个模块的得分与满分占比。 */
const moduleScores = computed(() => {
  const defs: { key: keyof SecurityOverview; label: string; max: number }[] = [
    { key: "baseline", label: "基线体检", max: 40 },
    { key: "login", label: "登录安全", max: 20 },
    { key: "firewall", label: "防火墙", max: 15 },
    { key: "fim", label: "文件完整性", max: 15 },
    { key: "threat", label: "威胁检测", max: 10 },
  ];
  return defs.map((d) => {
    const value = Number(overview[d.key]) || 0;
    return {
      key: d.key as string,
      label: d.label,
      value,
      max: d.max,
      percent: Math.round((value / d.max) * 100),
    };
  });
});

const MODULE_LABELS: Record<string, string> = {
  baseline: "基线体检",
  login: "登录安全",
  firewall: "防火墙",
  fim: "文件完整性",
  threat: "威胁检测",
};
const moduleLabel = (key: string) => MODULE_LABELS[key] ?? key;

async function fetchOverview() {
  overviewLoading.value = true;
  try {
    const data = await SecurityAPI.getSecurityOverview();
    Object.assign(overview, data);
  } finally {
    overviewLoading.value = false;
  }
}

/** runScan 立即体检：重跑基线体检 + 登录/防火墙分析 + 重新评分（一次点击完成），
 * 完成后刷新总览与基线页签。平时页面读取的是后台周期重算的快照，不再现场计算。 */
async function runScan() {
  await ElMessageBox.confirm(
    "将重跑一轮基线体检并重新分析登录与防火墙（只读检查，约数秒），确定开始？",
    "立即体检",
    { confirmButtonText: "开始", cancelButtonText: "取消", type: "info" }
  );
  scanning.value = true;
  try {
    const fresh = await SecurityAPI.refreshSecurityOverview();
    if (fresh) {
      Object.assign(overview, fresh);
    }
    ElMessage.success("体检完成，评分已更新");
    await fetchBaseline();
    loadedTabs.add("baseline");
  } finally {
    scanning.value = false;
  }
}

/** formatTime 把 RFC3339 时间渲染为本地短格式。 */
function formatTime(value: string): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString("zh-CN", { hour12: false });
}

// ---------------- 页签懒加载 ----------------
const activeTab = ref("baseline");
const loadedTabs = new Set<string>(["baseline"]);

function onTabChange(name: string | number) {
  const tab = String(name);
  if (loadedTabs.has(tab)) return;
  loadedTabs.add(tab);
  switch (tab) {
    case "baseline":
      fetchBaseline();
      break;
    case "login":
      fetchLogin();
      break;
    case "firewall":
      fetchFirewall();
      break;
    case "fim":
      fetchFim();
      break;
    case "threat":
      fetchThreats();
      break;
    case "agents":
      fetchAgentScans();
      break;
  }
}

// ---------------- 基线体检 ----------------
const baselineLoading = ref(false);
const baselineList = ref<BaselineResult[]>([]);

async function fetchBaseline() {
  baselineLoading.value = true;
  try {
    const { list } = await SecurityAPI.getLatestBaseline();
    baselineList.value = list ?? [];
  } finally {
    baselineLoading.value = false;
  }
}

// ---------------- 登录安全 ----------------
const loginLoading = ref(false);
const loginReport = reactive<LoginReport>({
  logFile: "",
  bruteForce: [],
  topFailedIps: [],
  anomalies: [],
  failedCount: 0,
  successCount: 0,
  message: undefined,
});

async function fetchLogin() {
  loginLoading.value = true;
  try {
    const report = await SecurityAPI.getLoginReport();
    Object.assign(loginReport, report);
  } finally {
    loginLoading.value = false;
  }
}

// ---------------- 防火墙 ----------------
const firewallLoading = ref(false);
const fwSubmitting = ref(false);
const firewallState = reactive<FirewallState>({ backend: "", enabled: false, rules: [] });
const fwForm = reactive({ port: 22, proto: "tcp", action: "allow" as "allow" | "block" });

async function fetchFirewall() {
  firewallLoading.value = true;
  try {
    const state = await SecurityAPI.getFirewallState();
    firewallState.backend = state.backend;
    firewallState.enabled = state.enabled;
    firewallState.rules = state.rules ?? [];
  } finally {
    firewallLoading.value = false;
  }
}

/** toggleFirewall 启用 / 停用防火墙。 */
async function toggleFirewall(enable: boolean) {
  const tip = enable
    ? "启用前会自动放行面板端口与管理端口，防止锁死。确定启用？"
    : "停用后主机将失去防火墙保护，确定停用？";
  await ElMessageBox.confirm(tip, enable ? "启用防火墙" : "停用防火墙", {
    confirmButtonText: "确定",
    cancelButtonText: "取消",
    type: "warning",
  });
  if (enable) {
    await SecurityAPI.enableFirewall();
  } else {
    await SecurityAPI.disableFirewall();
  }
  ElMessage.success(enable ? "已启用" : "已停用");
  await fetchFirewall();
  await fetchOverview();
}

async function submitFwPort() {
  fwSubmitting.value = true;
  try {
    await SecurityAPI.changeFirewallPort({ ...fwForm });
    ElMessage.success(fwForm.action === "allow" ? "已放行" : "已封禁");
    await fetchFirewall();
    await fetchOverview();
  } finally {
    fwSubmitting.value = false;
  }
}

async function deleteRule(rule: FirewallRule) {
  const port = Number(rule.port);
  if (!Number.isInteger(port) || port <= 0) {
    ElMessage.warning("该规则的端口不是单一端口，无法在此删除，请手工核对原始规则");
    return;
  }
  await ElMessageBox.confirm(`删除端口 ${port}/${rule.proto} 的放行规则，确定？`, "删除规则", {
    confirmButtonText: "删除",
    cancelButtonText: "取消",
    type: "warning",
  });
  await SecurityAPI.deleteFirewallPort({ port, proto: rule.proto });
  ElMessage.success("已删除");
  await fetchFirewall();
}

// ---------------- 文件完整性 ----------------
const fimLoading = ref(false);
const fimRebuilding = ref(false);
const fimBaselines = ref<FimBaseline[]>([]);
const fimChanges = ref<FimChange[]>([]);

async function fetchFim() {
  fimLoading.value = true;
  try {
    const [baselines, events] = await Promise.all([
      SecurityAPI.getFimBaselines(),
      SecurityAPI.getFimEvents(),
    ]);
    fimBaselines.value = baselines.list ?? [];
    fimChanges.value = events.list ?? [];
  } finally {
    fimLoading.value = false;
  }
}

async function rebuildBaseline() {
  await ElMessageBox.confirm(
    "将以当前文件状态重建可信基线，已有的变更事件将被清空，确定重建？",
    "重建基线",
    { confirmButtonText: "重建", cancelButtonText: "取消", type: "warning" }
  );
  fimRebuilding.value = true;
  try {
    await SecurityAPI.rebuildFim();
    ElMessage.success("基线已重建");
    await fetchFim();
    await fetchOverview();
  } finally {
    fimRebuilding.value = false;
  }
}

// ---------------- 威胁检测 ----------------
const threatLoading = ref(false);
const threatScanning = ref(false);
const threats = ref<ThreatFinding[]>([]);

async function fetchThreats() {
  threatLoading.value = true;
  try {
    const { list } = await SecurityAPI.getThreats(true);
    threats.value = list ?? [];
  } finally {
    threatLoading.value = false;
  }
}

async function scanThreatsNow() {
  threatScanning.value = true;
  try {
    const { total } = await SecurityAPI.scanThreats();
    ElMessage.success(`扫描完成，本轮发现 ${total} 条`);
    await fetchThreats();
    await fetchOverview();
  } finally {
    threatScanning.value = false;
  }
}

async function resolveThreatRow(row: ThreatFinding) {
  await SecurityAPI.resolveThreat(row.id);
  ElMessage.success("已标记处理");
  await fetchThreats();
  await fetchOverview();
}

// ---------------- 多机体检 ----------------
const agentsLoading = ref(false);
const agentScans = ref<AgentScanSummary[]>([]);
const agentScanTriggering = ref("");
/** 全平台基线汇总：已扫描主机均分与扫描覆盖数。 */
const platformAvgScore = ref(0);
const platformScanned = ref(0);
const platformTotal = ref(0);
const batchDispatching = ref(false);

async function fetchAgentScans() {
  agentsLoading.value = true;
  try {
    const { list, avgScore, scanned } = await SecurityAPI.getAgentScans();
    agentScans.value = list ?? [];
    platformAvgScore.value = avgScore ?? 0;
    platformScanned.value = scanned ?? 0;
    platformTotal.value = list?.length ?? 0;
  } finally {
    agentsLoading.value = false;
  }
}

/** stateTagType 在线状态 → 标签配色。 */
function stateTagType(state: AgentScanSummary["onlineState"]) {
  if (state === "online") return "success";
  if (state === "suspect") return "warning";
  return "danger";
}

/** stateLabel 在线状态 → 中文。 */
function stateLabel(state: AgentScanSummary["onlineState"]) {
  if (state === "online") return "在线";
  if (state === "suspect") return "疑似离线";
  return "离线";
}

/** formatScannedAt 扫描时间格式化；从未扫描显示占位符。 */
function formatScannedAt(value: string | null) {
  return value ? formatTime(value) : "—";
}

/** batchDispatchOnline 顺序向全部在线主机下发扫描（间隔 500ms 防止指令堆积）。 */
async function batchDispatchOnline() {
  const online = agentScans.value.filter((row) => row.onlineState === "online");
  if (online.length === 0) {
    ElMessage.warning("当前没有在线的纳管主机");
    return;
  }
  batchDispatching.value = true;
  let failed = 0;
  try {
    for (const row of online) {
      try {
        await SecurityAPI.triggerAgentScan(row.agentId);
      } catch {
        failed += 1;
      }
      await new Promise((resolve) => setTimeout(resolve, 500));
    }
    if (failed === 0) {
      ElMessage.success(`已向 ${online.length} 台在线主机下发扫描，结果将异步回传`);
    } else {
      ElMessage.warning(
        `已下发 ${online.length - failed} 台，${failed} 台失败（Collector 或 Agent 不在线）`
      );
    }
    // 稍后自动刷新一次，让失败/成功状态尽快反映。
    window.setTimeout(fetchAgentScans, 2000);
  } finally {
    batchDispatching.value = false;
  }
}

const drawerVisible = ref(false);
const drawerLoading = ref(false);
const drawerAgentId = ref("");
const drawerRows = ref<BaselineResult[]>([]);

async function openAgentDetail(row: AgentScanSummary) {
  drawerAgentId.value = row.agentId;
  drawerVisible.value = true;
  drawerLoading.value = true;
  try {
    const { list } = await SecurityAPI.getAgentBaseline(row.agentId);
    drawerRows.value = list ?? [];
  } finally {
    drawerLoading.value = false;
  }
}

async function triggerScan(row: AgentScanSummary) {
  agentScanTriggering.value = row.agentId;
  try {
    await SecurityAPI.triggerAgentScan(row.agentId);
    ElMessage.success("已下发扫描，结果将异步回传，稍后刷新查看");
  } catch (err) {
    ElMessage.error(
      String((err as Error)?.message ?? "下发失败（Agent 可能离线或 Collector 通道未配置）")
    );
  } finally {
    agentScanTriggering.value = "";
  }
}

onMounted(async () => {
  loadedTabs.add("baseline");
  await Promise.all([fetchOverview(), fetchBaseline()]);
});
</script>

<style scoped>
/* 多机体检：全平台汇总条与主机单元格。 */
.fleet-summary {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  margin-bottom: 12px;
  background: var(--el-fill-color-light);
  border-radius: 6px;
}
.fleet-score-value {
  margin-right: 8px;
  font-size: 26px;
  font-weight: 700;
  color: var(--el-color-primary);
}
.fleet-score-label {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.fleet-meta {
  display: flex;
  gap: 12px;
  align-items: center;
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.fleet-host {
  display: flex;
  flex-direction: column;
  line-height: 1.4;
}
.fleet-hostname {
  font-weight: 600;
}
.fleet-hostmeta {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.score-box {
  text-align: center;
}

.score-num {
  font-size: 28px;
  font-weight: 700;
  line-height: 1.2;
}

.score-unit {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.login-block {
  margin-bottom: 20px;
}

.block-title {
  margin-bottom: 8px;
  font-weight: 600;
}

.score-bad {
  font-weight: 600;
  color: var(--el-color-danger);
}
</style>
