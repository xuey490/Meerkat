<template>
  <div class="monitor-page">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>计划任务管理</span>
          <el-button
            v-hasPerm="'monitor:job:create'"
            type="primary"
            size="small"
            @click="openDialog()"
          >
            新增任务
          </el-button>
        </div>
      </template>

      <el-form :model="searchForm" inline class="search-form">
        <el-form-item label="任务名称">
          <el-input
            v-model="searchForm.keyword"
            placeholder="请输入任务名称"
            clearable
            style="width: 220px"
          />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" @click="fetchData">查询</el-button>
          <el-button @click="resetSearch">重置</el-button>
        </el-form-item>
      </el-form>

      <el-table v-loading="loading" :data="list" stripe>
        <el-table-column prop="id" label="ID" width="70" />
        <el-table-column prop="name" label="任务名称" min-width="160" show-overflow-tooltip />
        <el-table-column
          prop="invokeTarget"
          label="调用目标"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column prop="cronExpression" label="Cron 表达式" width="140" />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-switch
              :model-value="row.status"
              active-value="0"
              inactive-value="1"
              :disabled="!hasPerm('monitor:job:update')"
              @change="(val: string | number | boolean) => toggleStatus(row as Job, val as string)"
            />
          </template>
        </el-table-column>
        <el-table-column label="最近状态" width="95">
          <template #default="{ row }">
            <el-tag v-if="(row as Job).lastStatus === 'success'" type="success" size="small">
              成功
            </el-tag>
            <el-tag v-else-if="(row as Job).lastStatus === 'failed'" type="danger" size="small">
              失败
            </el-tag>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="报告" width="120">
          <template #default="{ row }">
            <template v-if="(row as Job).lastReport">
              <el-button type="primary" size="small" link @click="openReport(row as Job)">
                打开
              </el-button>
              <el-button type="primary" size="small" link @click="downloadReport(row as Job)">
                下载
              </el-button>
            </template>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="备注" min-width="160" show-overflow-tooltip />
        <el-table-column label="操作" fixed="right" width="200">
          <template #default="{ row }">
            <el-button
              v-hasPerm="'monitor:job:update'"
              type="primary"
              size="small"
              link
              @click="openDialog(row as Job)"
            >
              编辑
            </el-button>
            <el-button
              v-hasPerm="'monitor:job:run'"
              type="primary"
              size="small"
              link
              @click="runJob(row as Job)"
            >
              执行
            </el-button>
            <el-button
              v-hasPerm="'monitor:job:delete'"
              type="danger"
              size="small"
              link
              @click="handleDelete(row as Job)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-pagination
        v-model:current-page="pageNum"
        v-model:page-size="pageSize"
        :total="total"
        :page-sizes="[10, 20, 50]"
        layout="total, sizes, prev, pager, next, jumper"
        class="pagination"
        @size-change="fetchData"
        @current-change="fetchData"
      />
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="isEdit ? '编辑任务' : '新增任务'"
      width="800px"
      destroy-on-close
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="120px">
        <el-form-item label="任务名称" prop="name">
          <el-input v-model="form.name" placeholder="请输入任务名称" />
        </el-form-item>
        <el-form-item label="任务组名" prop="group">
          <el-input v-model="form.group" placeholder="默认 DEFAULT" />
        </el-form-item>
        <el-form-item label="任务类型" prop="taskType">
          <el-radio-group v-model="form.taskType">
            <el-radio value="default">默认任务</el-radio>
            <el-radio value="aiAgent">AI 巡检任务</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="form.taskType === 'default'" label="调用目标" prop="invokeTarget">
          <el-select v-model="form.invokeTarget" placeholder="请选择内置任务" style="width: 100%">
            <el-option label="清理 InfluxDB 数据" value="cleanInfluxDB" />
            <el-option label="清理登录日志" value="cleanLoginLog" />
            <el-option label="清理操作日志" value="cleanOperLog" />
            <el-option label="清理告警数据（事件 + 已结束告警）" value="cleanAlertData" />
            <el-option label="备份 SQLite" value="backupSQLite" />
            <el-option label="备份 PostgreSQL" value="backupPostgres" />
          </el-select>
        </el-form-item>
        <template v-else>
          <el-form-item label="调用目标">
            <el-alert type="info" :closable="false" show-icon>
              <template #title>
                调用目标固定为 aiAgentTask：按提示词驱动 AI 巡检纳管服务器，运行结束自动归档 HTML
                报告（任务列表可打开/下载）。
              </template>
            </el-alert>
          </el-form-item>
          <el-form-item label="预设提示词">
            <div class="prompt-preset">
              <el-select
                v-model="selectedPreset"
                placeholder="选择预设场景"
                style="width: 220px"
                @change="previewPreset"
              >
                <el-option
                  v-for="preset in PROMPT_PRESETS"
                  :key="preset.label"
                  :label="preset.label"
                  :value="preset.label"
                />
              </el-select>
              <pre class="prompt-preset-text">{{
                previewText || "选择预设后在此预览，点右侧按钮填入。"
              }}</pre>
              <el-button
                size="small"
                type="primary"
                plain
                :disabled="!previewText"
                @click="fillPromptPreset"
              >
                填入下方提示词
              </el-button>
            </div>
          </el-form-item>
          <el-form-item label="提示词" prop="agentPrompt">
            <el-input
              v-model="form.agentPrompt"
              type="textarea"
              :rows="4"
              placeholder="例如：检查磁盘占用最高的 3 个目录与最近登录情况，给出清理建议"
            />
          </el-form-item>
          <el-form-item label="最大步数">
            <el-input-number
              v-model="form.agentMaxSteps"
              :min="1"
              :max="50"
              controls-position="right"
            />
            <div class="form-tip">单次巡检代理最多可调用工具的次数。</div>
          </el-form-item>
          <el-form-item label="超时（秒）">
            <el-input-number
              v-model="form.agentTimeoutSeconds"
              :min="60"
              :max="3600"
              controls-position="right"
            />
            <div class="form-tip">单次巡检的超时时间，超时后该次运行按失败处理。</div>
          </el-form-item>
        </template>
        <!-- 保留天数刻意不放在这里：它属于「按磁盘水位随时会调」的参数，
             放系统配置页改完立即生效，不必编辑任务再等下次调度。 -->
        <el-form-item v-if="form.invokeTarget === 'cleanAlertData'" label="保留策略">
          <el-alert type="info" :closable="false" show-icon>
            <template #title>
              保留天数在「系统管理 → 系统配置」中维护：告警事件
              <code>alert_retention_events_days</code>
              （默认 90 天）、已结束告警
              <code>alert_retention_alerts_days</code>
              （默认 180 天）；填 0 表示该项不清理。
            </template>
          </el-alert>
        </el-form-item>
        <el-form-item label="定时规则" prop="cronExpression">
          <el-space>
            <el-select
              v-model="form.taskStyle"
              :style="{ width: '100px' }"
              @change="onTaskStyleChange"
            >
              <el-option :value="1" label="每天" />
              <el-option :value="2" label="每小时" />
              <el-option :value="3" label="N小时" />
              <el-option :value="4" label="N分钟" />
              <el-option :value="5" label="N秒" />
              <el-option :value="6" label="每周" />
              <el-option :value="7" label="每月" />
              <el-option :value="8" label="每年" />
            </el-select>
            <template v-if="form.taskStyle === 8">
              <el-input-number
                v-model="form.month"
                :precision="0"
                :min="1"
                :max="12"
                controls-position="right"
                :style="{ width: '100px' }"
              />
              <span>月</span>
            </template>
            <template v-if="form.taskStyle > 6">
              <el-input-number
                v-model="form.day"
                :precision="0"
                :min="1"
                :max="31"
                controls-position="right"
                :style="{ width: '100px' }"
              />
              <span>日</span>
            </template>
            <el-select v-if="form.taskStyle === 6" v-model="form.week" :style="{ width: '100px' }">
              <el-option :value="1" label="周一" />
              <el-option :value="2" label="周二" />
              <el-option :value="3" label="周三" />
              <el-option :value="4" label="周四" />
              <el-option :value="5" label="周五" />
              <el-option :value="6" label="周六" />
              <el-option :value="0" label="周日" />
            </el-select>
            <template v-if="[1, 3, 6, 7, 8].includes(form.taskStyle)">
              <el-input-number
                v-model="form.hour"
                :precision="0"
                :min="0"
                :max="23"
                controls-position="right"
                :style="{ width: '100px' }"
              />
              <span>时</span>
            </template>
            <template v-if="form.taskStyle !== 5">
              <el-input-number
                v-model="form.minute"
                :precision="0"
                :min="0"
                :max="59"
                controls-position="right"
                :style="{ width: '100px' }"
              />
              <span>分</span>
            </template>
            <template v-if="form.taskStyle === 5">
              <el-input-number
                v-model="form.second"
                :precision="0"
                :min="0"
                :max="59"
                controls-position="right"
                :style="{ width: '100px' }"
              />
              <span>秒</span>
            </template>
          </el-space>
        </el-form-item>
        <el-form-item label="Cron 表达式" prop="cronExpression">
          <el-input v-model="form.cronExpression" readonly placeholder="由定时规则自动生成" />
        </el-form-item>
        <el-form-item label="执行策略" prop="misfirePolicy">
          <el-radio-group v-model="form.misfirePolicy">
            <el-radio label="1">立即执行</el-radio>
            <el-radio label="2">执行一次</el-radio>
            <el-radio label="3">放弃执行</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="并发执行" prop="concurrent">
          <el-radio-group v-model="form.concurrent">
            <el-radio label="0">允许</el-radio>
            <el-radio label="1">禁止</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="备注" prop="remark">
          <el-input v-model="form.remark" type="textarea" :rows="3" placeholder="请输入备注" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" @click="submitForm">确定</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import type { FormInstance, FormRules } from "element-plus";
import MonitorAPI from "@/api/monitor";
import type { Job } from "@/api/monitor";
import AiAPI from "@/api/ai";
import { hasPerm } from "@/utils/auth";

const loading = ref(false);
const list = ref<Job[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);

const searchForm = reactive({ keyword: "" });

const dialogVisible = ref(false);
const isEdit = ref(false);
const editingId = ref(0);
const formRef = ref<FormInstance>();

const form = reactive({
  name: "",
  group: "DEFAULT",
  invokeTarget: "",
  cronExpression: "",
  misfirePolicy: "3",
  concurrent: "1",
  remark: "",
  taskStyle: 1,
  month: 1,
  day: 1,
  week: 1,
  hour: 2,
  minute: 0,
  second: 0,
  /** 任务类型：default 走内置任务，aiAgent 为 AI 巡检任务（invokeTarget 固定 aiAgentTask）。 */
  taskType: "default" as "default" | "aiAgent",
  agentPrompt: "",
  agentMaxSteps: 12,
  agentTimeoutSeconds: 600,
});

/** PROMPT_PRESETS 是 AI 巡检任务的预设提示词（按巡检场景分组，可预览后一键填入）。 */
const PROMPT_PRESETS = [
  {
    label: "主机综合巡检",
    text: `对平台全部纳管服务器做一次全面巡检：
先用 list_agents 列出所有主机及其在线状态；
逐台用 host_resources 检查最近 60 分钟的 CPU/内存/磁盘/负载趋势；
用 query_alerts 查看当前活动告警；
用 agents_security 检查各主机安全基线得分与未通过项。
对异常主机给出具体证据（指标值/告警/基线项），按严重程度排序。
最后按四段结构输出：问题环节、证据（事实）、推断（置信度）、下一步与证据缺口（附可复制的整改命令）。`,
  },
  {
    label: "安全专项巡检",
    text: `做一次平台安全专项巡检：
用 security_status 读取中心本机安全评分与五模块摘要；
用 agents_security 检查各纳管主机的基线得分与未通过项；
结合 query_alerts 里的活动告警，指出安全与告警的关联风险。
对评分较低或有未通过项的主机，逐条给出整改命令。
最后按四段结构输出：问题环节、证据（事实）、推断（置信度）、下一步与证据缺口。`,
  },
  {
    label: "磁盘容量巡检",
    text: `对平台纳管服务器做一次磁盘容量专项巡检：
先用 list_agents 列出主机，再用 query_metrics（measurement=disk）逐台查看
最近 24 小时磁盘使用率趋势；对使用率最高或增长最快的主机，
用 query_alerts 确认是否已有磁盘告警，给出清理建议与可复制的命令。
最后按四段结构输出：问题环节、证据（事实）、推断（置信度）、下一步与证据缺口。`,
  },
  {
    label: "服务健康巡检",
    text: `对平台纳管服务器做一次服务健康巡检：
用 list_agents 列出在线主机，再用 query_services 逐台查看服务/端口探测状态；
对 fail 状态的服务，结合 query_metrics（measurement=cpu/mem）与 query_alerts
判断是资源耗尽还是服务本身故障，给出排查步骤与恢复命令。
最后按四段结构输出：问题环节、证据（事实）、推断（置信度）、下一步与证据缺口。`,
  },
  {
    label: "告警异常复盘",
    text: `复盘当前平台告警态势：
用 query_alerts（scope=active）列出全部活动告警，按严重程度排序；
对每条告警，用 query_metrics 拉取相关主机最近 2~6 小时的指标趋势，
判断告警是突增还是缓慢恶化、是否已接近自动恢复。
输出一份复盘结论：哪些告警需要立即人工介入、哪些可以等待自动恢复、
各自的依据与建议操作。最后按四段结构输出：问题环节、证据（事实）、推断（置信度）、下一步与证据缺口。`,
  },
];

/** selectedPreset 当前选中的预设名；previewText 对应的提示词预览。 */
const selectedPreset = ref("");
const previewText = ref("");

/** previewPreset 切换预设时更新预览文本。 */
function previewPreset(label: string): void {
  previewText.value = PROMPT_PRESETS.find((p) => p.label === label)?.text ?? "";
}

/** fillPromptPreset 把预览的提示词填入输入框（已有内容时覆盖前需确认）。 */
function fillPromptPreset() {
  const text = previewText.value;
  if (!text) return;
  if (form.agentPrompt.trim() && form.agentPrompt.trim() !== text.trim()) {
    ElMessageBox.confirm("提示词已有内容，填入预设会覆盖它，是否继续？", "确认覆盖", {
      type: "warning",
      confirmButtonText: "覆盖",
      cancelButtonText: "取消",
    })
      .then(() => {
        form.agentPrompt = text;
      })
      .catch(() => undefined);
    return;
  }
  form.agentPrompt = text;
}

/** rules 校验规则随任务类型切换：默认任务校验调用目标，AI 巡检任务校验提示词。 */
const rules = computed<FormRules>(() => ({
  name: [{ required: true, message: "任务名称不能为空", trigger: "blur" }],
  invokeTarget:
    form.taskType === "default"
      ? [{ required: true, message: "调用目标不能为空", trigger: "change" }]
      : [],
  cronExpression: [{ required: true, message: "Cron 表达式不能为空", trigger: "blur" }],
  agentPrompt:
    form.taskType === "aiAgent"
      ? [{ required: true, message: "巡检提示词不能为空", trigger: "blur" }]
      : [],
}));

// 切到 AI 巡检时调用目标固定，切回默认时清空让用户重选
watch(
  () => form.taskType,
  (type) => {
    if (type === "aiAgent") {
      form.invokeTarget = "aiAgentTask";
    } else if (form.invokeTarget === "aiAgentTask") {
      form.invokeTarget = "";
    }
  }
);

// 监听定时规则字段变化，自动生成 cron 表达式
watch(
  () => [form.taskStyle, form.month, form.day, form.week, form.hour, form.minute, form.second],
  () => {
    form.cronExpression = buildCronExpression();
  },
  { immediate: true }
);

function buildCronExpression(): string {
  const s = form.second;
  const m = form.minute;
  const h = form.hour;
  const d = form.day;
  const M = form.month;
  const w = form.week;
  switch (form.taskStyle) {
    case 1: // 每天
      return `0 ${m} ${h} * * ?`;
    case 2: // 每小时
      return `0 0 * * * ?`;
    case 3: // N小时
      return `0 0 0/${h} * * ?`;
    case 4: // N分钟
      return `0 0/${m} * * * ?`;
    case 5: // N秒
      return `0/${s} * * * * ?`;
    case 6: // 每周
      return `0 ${m} ${h} ? * ${w}`;
    case 7: // 每月
      return `0 ${m} ${h} ${d} * ?`;
    case 8: // 每年
      return `0 ${m} ${h} ${d} ${M} ?`;
    default:
      return "";
  }
}

function onTaskStyleChange() {
  // 切换规则类型时重置默认值
  switch (form.taskStyle) {
    case 1:
      form.hour = 2;
      form.minute = 0;
      break;
    case 2:
      form.hour = 0;
      form.minute = 0;
      break;
    case 3:
      form.hour = 1;
      form.minute = 0;
      break;
    case 4:
      form.minute = 5;
      break;
    case 5:
      form.second = 30;
      break;
    case 6:
      form.week = 1;
      form.hour = 2;
      form.minute = 0;
      break;
    case 7:
      form.day = 1;
      form.hour = 2;
      form.minute = 0;
      break;
    case 8:
      form.month = 1;
      form.day = 1;
      form.hour = 2;
      form.minute = 0;
      break;
  }
}

function resetSearch() {
  searchForm.keyword = "";
  pageNum.value = 1;
  fetchData();
}

async function fetchData() {
  loading.value = true;
  try {
    const res = await MonitorAPI.getJobs({
      pageNum: pageNum.value,
      pageSize: pageSize.value,
      keyword: searchForm.keyword,
    });
    list.value = res.list;
    total.value = res.total;
  } finally {
    loading.value = false;
  }
}

function openDialog(row?: Job) {
  isEdit.value = !!row;
  editingId.value = row?.id ?? 0;
  form.name = row?.name ?? "";
  form.group = row?.group ?? "DEFAULT";
  form.misfirePolicy = row?.misfirePolicy ?? "3";
  form.concurrent = row?.concurrent ?? "1";
  form.remark = row?.remark ?? "";

  // AI 巡检任务：invokeTarget 固定 aiAgentTask，回显提示词与步数/超时
  const isAiTask = row?.invokeTarget === "aiAgentTask";
  form.taskType = isAiTask ? "aiAgent" : "default";
  form.invokeTarget = isAiTask ? "aiAgentTask" : (row?.invokeTarget ?? "");
  form.agentPrompt = row?.agentPrompt ?? "";
  form.agentMaxSteps = row?.agentMaxSteps || 12;
  form.agentTimeoutSeconds = row?.agentTimeoutSeconds || 600;

  if (row?.cronExpression) {
    // 回显：解析 cron 表达式到表单
    parseCronExpression(row.cronExpression);
  } else {
    form.taskStyle = 1;
    form.month = 1;
    form.day = 1;
    form.week = 1;
    form.hour = 2;
    form.minute = 0;
    form.second = 0;
    form.cronExpression = buildCronExpression();
  }
  dialogVisible.value = true;
}

function parseCronExpression(expr: string) {
  const parts = expr.split(" ");
  if (parts.length !== 6 && parts.length !== 7) {
    form.taskStyle = 1;
    form.cronExpression = expr;
    return;
  }
  const [sec, min, hour, day, month, week] = parts;

  // 尝试识别规则类型
  if (
    sec === "0" &&
    min === "0" &&
    hour === "0/*" &&
    day === "*" &&
    month === "*" &&
    week === "?"
  ) {
    form.taskStyle = 3;
    form.hour = extractNumber(hour) || 1;
  } else if (
    sec === "0" &&
    min.startsWith("0/") &&
    hour === "*" &&
    day === "*" &&
    month === "*" &&
    week === "?"
  ) {
    form.taskStyle = 4;
    form.minute = extractNumber(min) || 5;
  } else if (
    sec.startsWith("0/") &&
    min === "*" &&
    hour === "*" &&
    day === "*" &&
    month === "*" &&
    week === "?"
  ) {
    form.taskStyle = 5;
    form.second = extractNumber(sec) || 30;
  } else if (
    sec === "0" &&
    min === "0" &&
    hour === "0" &&
    day === "?" &&
    month === "*" &&
    week !== "?" &&
    week !== "*"
  ) {
    form.taskStyle = 6;
    form.week = Number.parseInt(week) || 1;
    form.hour = 0;
    form.minute = 0;
  } else if (
    sec === "0" &&
    min === "0" &&
    hour === "0" &&
    day !== "?" &&
    day !== "*" &&
    month === "*" &&
    week === "?"
  ) {
    form.taskStyle = 7;
    form.day = Number.parseInt(day) || 1;
    form.hour = 0;
    form.minute = 0;
  } else if (
    sec === "0" &&
    min === "0" &&
    hour === "0" &&
    day !== "?" &&
    day !== "*" &&
    month !== "*" &&
    month !== "?" &&
    week === "?"
  ) {
    form.taskStyle = 8;
    form.month = Number.parseInt(month) || 1;
    form.day = Number.parseInt(day) || 1;
    form.hour = 0;
    form.minute = 0;
  } else if (
    sec === "0" &&
    min === "0" &&
    hour === "0" &&
    day === "*" &&
    month === "*" &&
    week === "?"
  ) {
    form.taskStyle = 2;
    form.hour = 0;
    form.minute = 0;
  } else {
    form.taskStyle = 1;
    form.hour = Number.parseInt(hour) || 2;
    form.minute = Number.parseInt(min) || 0;
  }
}

function extractNumber(str: string): number {
  const match = str.match(/\d+/);
  return match ? Number.parseInt(match[0]) : 0;
}

async function submitForm() {
  if (!formRef.value) return;
  await formRef.value.validate(async (valid) => {
    if (!valid) return;
    const isAiTask = form.taskType === "aiAgent";
    const payload: Omit<Job, "id" | "createdAt" | "updatedAt" | "delFlag"> = {
      name: form.name,
      group: form.group,
      invokeTarget: isAiTask ? "aiAgentTask" : form.invokeTarget,
      cronExpression: form.cronExpression,
      misfirePolicy: form.misfirePolicy,
      concurrent: form.concurrent,
      remark: form.remark,
      status: "0",
      createdBy: "",
      updatedBy: "",
    };
    if (isAiTask) {
      payload.agentPrompt = form.agentPrompt.trim();
      payload.agentMaxSteps = form.agentMaxSteps;
      payload.agentTimeoutSeconds = form.agentTimeoutSeconds;
    }
    try {
      if (isEdit.value) {
        await MonitorAPI.updateJob(editingId.value, payload);
        ElMessage.success("更新成功");
      } else {
        await MonitorAPI.createJob(payload);
        ElMessage.success("创建成功");
      }
      dialogVisible.value = false;
      fetchData();
    } catch {
      // axios 拦截器已弹出错误
    }
  });
}

async function toggleStatus(row: Job, val: string) {
  try {
    await MonitorAPI.toggleJob(row.id, val === "0");
    row.status = val;
    ElMessage.success(val === "0" ? "已启用" : "已停用");
  } catch {
    // 失败时保持原状态，无需修改 row.status
  }
}

async function runJob(row: Job) {
  try {
    await ElMessageBox.confirm(`确定立即执行任务「${row.name}」吗？`, "提示", { type: "warning" });
    const res = await MonitorAPI.runJob(row.id);
    ElMessage.success(res.message);
  } catch {
    // 取消或失败
  }
}

/** openReport 以 blob 拉取巡检报告正文，新窗口打开（走 request 封装带 Authorization）。 */
async function openReport(row: Job) {
  const name = row.lastReport ?? "";
  if (!name) return;
  const res = await AiAPI.viewAiReport(name);
  const url = URL.createObjectURL(new Blob([res.data], { type: "text/html" }));
  window.open(url, "_blank");
  // 窗口加载完成后释放；留一分钟余量兼顾慢渲染
  window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

/** downloadReport 以 blob 拉取巡检报告并触发浏览器下载。 */
async function downloadReport(row: Job) {
  const name = row.lastReport ?? "";
  if (!name) return;
  const res = await AiAPI.downloadAiReport(name);
  const url = URL.createObjectURL(new Blob([res.data]));
  const a = document.createElement("a");
  a.href = url;
  a.download = name.split(/[\\/]/).pop() || name;
  a.click();
  URL.revokeObjectURL(url);
}

async function handleDelete(row: Job) {
  try {
    await ElMessageBox.confirm(`确定删除任务「${row.name}」吗？`, "提示", { type: "warning" });
    await MonitorAPI.deleteJob(row.id);
    ElMessage.success("删除成功");
    await fetchData();
  } catch {
    // 取消或失败
  }
}

onMounted(fetchData);
</script>

<style scoped>
/* 参考提示词块：等宽小字预览 + 一键填入按钮。 */
.prompt-preset {
  width: 100%;
}
.prompt-preset-text {
  padding: 10px 12px;
  margin: 0 0 8px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--el-text-color-regular);
  word-break: break-all;
  white-space: pre-wrap;
  background: var(--el-fill-color-light);
  border-radius: 4px;
}
.monitor-page {
  padding: 20px;
}
.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.search-form {
  margin-bottom: 16px;
}
.pagination {
  justify-content: flex-end;
  margin-top: 16px;
}
.form-tip {
  width: 100%;
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}
</style>
