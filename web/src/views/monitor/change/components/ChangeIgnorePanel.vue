<template>
  <el-drawer v-model="visible" title="忽略规则与采集设置" size="52%" @open="load">
    <div v-loading="loading" class="ignore-panel">
      <el-alert
        type="info"
        :closable="false"
        show-icon
        title="忽略规则只能「减少噪音」，不能解除安全屏蔽"
        description="shadow、私钥、/proc、/sys 等敏感路径在代码级永久屏蔽，本页的规则只能追加更多排除项。"
      />

      <!-- 忽略规则 -->
      <el-card shadow="never" class="block">
        <template #header>
          <div class="block-header">
            <span>忽略规则</span>
            <el-button
              v-hasPerm="'monitor:change:config'"
              link
              type="primary"
              size="small"
              @click="openAdd"
            >
              新增规则
            </el-button>
          </div>
        </template>
        <el-table :data="rules" size="small" border>
          <el-table-column prop="pattern" label="模式" min-width="240" show-overflow-tooltip />
          <el-table-column prop="agentId" label="范围" width="140">
            <template #default="{ row }">{{ row.agentId || "全局" }}</template>
          </el-table-column>
          <el-table-column prop="note" label="备注" min-width="160" show-overflow-tooltip />
          <el-table-column prop="createdBy" label="创建人" width="120" />
          <el-table-column label="操作" width="90">
            <template #default="{ row }">
              <el-button
                v-hasPerm="'monitor:change:config'"
                link
                type="danger"
                size="small"
                @click="removeRule(row as IgnoreRule)"
              >
                删除
              </el-button>
            </template>
          </el-table-column>
        </el-table>
        <div class="dim hint">
          支持通配：
          <code>*</code>
          匹配单个路径段，
          <code>**</code>
          跨目录匹配（Linux 如
          <code>/var/log/**</code>
          ，Windows 如
          <code>C:/ProgramData/ssh/logs/**</code>
          ）。
        </div>
        <div v-if="blocked.length" class="blocked-box">
          <div class="blocked-title">代码级硬屏蔽（不可通过配置解除）</div>
          <div v-for="(item, index) in blocked" :key="`blk-${index}`" class="dim blocked-item">
            · {{ item }}
          </div>
        </div>
      </el-card>

      <!-- 采集设置 -->
      <el-card shadow="never" class="block">
        <template #header>
          <div class="block-header">
            <span>采集设置</span>
            <div v-if="!agentId" class="platform-picker">
              <span class="dim">全局默认适用平台</span>
              <el-radio-group v-model="platform" size="small" @change="load">
                <el-radio-button value="linux">Linux</el-radio-button>
                <el-radio-button value="windows">Windows</el-radio-button>
              </el-radio-group>
            </div>
            <el-tag v-else size="small" effect="plain" class="platform-tag">
              {{ isWindows ? "Windows 主机规则" : "Linux 主机规则" }}
            </el-tag>
          </div>
        </template>
        <div v-if="!agentId" class="dim platform-hint">
          全部主机模式下按平台分别保存全局默认规则，保存后只下发给对应平台的主机；选择具体主机可查看并覆盖该主机的规则。
        </div>
        <el-form v-if="settings" :model="settings" label-width="140px" size="small">
          <el-form-item label="采集源开关">
            <div class="source-switches">
              <el-switch
                v-for="(label, key) in KIND_LABELS"
                :key="key"
                v-model="settings.sources![key]"
                :active-text="label"
                class="source-switch"
              />
            </div>
            <div class="dim switch-hint">
              关闭某类采集后，该类型的变更不再被发现；已记录的历史不受影响。
            </div>
          </el-form-item>
          <el-form-item label="监视目录">
            <el-select
              v-model="settings.watchDirs"
              multiple
              filterable
              allow-create
              default-first-option
              class="full"
              :placeholder="
                isWindows
                  ? '绝对路径，如 C:/Windows/System32/drivers/etc，回车追加'
                  : '绝对路径，如 /etc，回车追加'
              "
            />
          </el-form-item>
          <el-form-item label="排除模式">
            <el-select
              v-model="settings.excludeGlobs"
              multiple
              filterable
              allow-create
              default-first-option
              class="full"
              :placeholder="
                isWindows
                  ? 'glob，如 C:/ProgramData/ssh/logs/**，回车追加'
                  : 'glob，如 /var/log/**，回车追加'
              "
            />
          </el-form-item>
          <el-form-item label="实时监听">
            <el-switch v-model="settings.realtime" active-text="启用 fsnotify 实时通道" />
            <div class="dim switch-hint">关闭后只按周期扫描：变更发现会延迟，资源占用更低。</div>
          </el-form-item>
          <el-form-item label="周期扫描间隔">
            <el-input-number
              v-model="settings.scanIntervalSeconds"
              :min="30"
              :max="3600"
              controls-position="right"
            />
            <span class="unit">秒</span>
          </el-form-item>
          <el-form-item label="单文件上限">
            <el-input-number
              :model-value="Math.round(settings.maxFileBytes / 1024 / 1024)"
              :min="1"
              :max="64"
              controls-position="right"
              @update:model-value="
                (value) => (settings!.maxFileBytes = Number(value) * 1024 * 1024)
              "
            />
            <span class="unit">MB（超过只记存在性，不做内容对比）</span>
          </el-form-item>
          <el-form-item label="事件保留">
            <el-input-number
              v-model="settings.metaRetentionDays"
              :min="1"
              :max="3650"
              controls-position="right"
            />
            <span class="unit">天</span>
          </el-form-item>
          <el-form-item label="差异正文保留">
            <el-input-number
              v-model="settings.diffRetentionDays"
              :min="1"
              :max="3650"
              controls-position="right"
            />
            <span class="unit">天</span>
          </el-form-item>
          <el-form-item label="快照保留">
            <el-input-number
              v-model="settings.snapshotRetentionDays"
              :min="1"
              :max="3650"
              controls-position="right"
            />
            <span class="unit">天</span>
          </el-form-item>
          <el-form-item label="差异正文配额">
            <el-input-number
              :model-value="Math.round(settings.diffQuotaBytes / 1024 / 1024)"
              :min="0"
              :max="10240"
              controls-position="right"
              @update:model-value="
                (value) => (settings!.diffQuotaBytes = Number(value) * 1024 * 1024)
              "
            />
            <span class="unit">MB（0 表示不限制；配额用尽仍写元数据）</span>
          </el-form-item>
          <el-form-item>
            <el-button
              v-hasPerm="'monitor:change:config'"
              type="primary"
              :loading="saving"
              @click="saveSettings"
            >
              保存设置
            </el-button>
            <span class="dim unit">保存后立即下发给在线 Agent 并回报成功/失败数量</span>
          </el-form-item>
        </el-form>
      </el-card>
    </div>

    <el-dialog v-model="addVisible" title="新增忽略规则" width="480px" append-to-body>
      <el-form :model="addForm" label-width="90px">
        <el-form-item label="模式">
          <el-input
            v-model="addForm.pattern"
            :placeholder="isWindows ? 'C:/Windows/System32/drivers/etc/**' : '/var/log/**'"
          />
        </el-form-item>
        <el-form-item label="适用范围">
          <el-input v-model="addForm.agentId" placeholder="留空表示全局" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="addForm.note" placeholder="为什么忽略它" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="addVisible = false">取消</el-button>
        <el-button type="primary" :loading="adding" @click="submitAdd">确定</el-button>
      </template>
    </el-dialog>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";

import ChangeAPI, { KIND_LABELS } from "@/api/change";
import type { ChangeSettings, IgnoreRule } from "@/api/change/types";

defineOptions({ name: "ChangeIgnorePanel" });

const props = defineProps<{
  /** 是否显示 */
  modelValue: boolean;
  /** 当前选中的 Agent（空表示全局） */
  agentId: string;
  /** 打开时预填的忽略模式（详情页「忽略此类变更」传入） */
  prefillPattern?: string;
}>();

const emit = defineEmits<{ (event: "update:modelValue", value: boolean): void }>();

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit("update:modelValue", value),
});

const loading = ref(false);
const saving = ref(false);
const adding = ref(false);
const rules = ref<IgnoreRule[]>([]);
const blocked = ref<string[]>([]);
const settings = ref<ChangeSettings | null>(null);
// 全部主机模式下编辑的平台默认规则（指定主机时以后端解析的 agents.os 为准）。
const platform = ref<"linux" | "windows">("linux");
const isWindows = computed(() =>
  props.agentId ? settings.value?.platform === "windows" : platform.value === "windows"
);

const addVisible = ref(false);
const prefillApplied = ref(false);
watch(visible, (open) => {
  if (!open) prefillApplied.value = false;
});
const addForm = reactive({ pattern: "", agentId: "", note: "" });

/** load 加载规则与设置。 */
async function load(): Promise<void> {
  loading.value = true;
  try {
    // 两个请求独立容错：Promise.all 一个失败会让另一块也变空白，
    // 而忽略规则与采集设置是互不依赖的两块内容，没必要互相连坐。
    try {
      const result = await ChangeAPI.getIgnoreRules();
      rules.value = result.list || [];
      blocked.value = result.blocked || [];
    } catch {
      rules.value = [];
      blocked.value = [];
    }
    try {
      const loaded = await ChangeAPI.getSettings(
        props.agentId || undefined,
        props.agentId ? undefined : platform.value
      );
      // 旧版后端没有 sources 字段：前端补齐全开，避免开关渲染成 undefined。
      if (!loaded.sources) {
        loaded.sources = Object.fromEntries(Object.keys(KIND_LABELS).map((key) => [key, true]));
      }
      if (!props.agentId && (loaded.platform === "linux" || loaded.platform === "windows")) {
        platform.value = loaded.platform;
      }
      settings.value = loaded;
    } catch {
      settings.value = null;
    }
  } finally {
    loading.value = false;
  }
  // 从变更详情「忽略此类变更」打开：预填父目录通配模式并直接弹出新增框。
  if (props.prefillPattern && !prefillApplied.value) {
    prefillApplied.value = true;
    addForm.pattern = props.prefillPattern;
    addForm.agentId = props.agentId;
    addForm.note = "";
    addVisible.value = true;
  }
}

/** openAdd 打开新增弹窗。 */
function openAdd(): void {
  addForm.pattern = "";
  addForm.agentId = props.agentId;
  addForm.note = "";
  addVisible.value = true;
}

/** submitAdd 提交新增规则。 */
async function submitAdd(): Promise<void> {
  if (!addForm.pattern.trim()) {
    ElMessage.warning("请填写模式");
    return;
  }
  adding.value = true;
  try {
    await ChangeAPI.addIgnoreRule({
      pattern: addForm.pattern.trim(),
      agentId: addForm.agentId.trim(),
      note: addForm.note.trim(),
    });
    ElMessage.success("规则已添加");
    addVisible.value = false;
    await load();
  } finally {
    adding.value = false;
  }
}

/** removeRule 删除规则。 */
async function removeRule(row: IgnoreRule): Promise<void> {
  try {
    await ElMessageBox.confirm(`确认删除忽略规则「${row.pattern}」吗？`, "删除规则", {
      type: "warning",
      confirmButtonText: "删除",
      cancelButtonText: "取消",
    });
  } catch {
    return;
  }
  await ChangeAPI.deleteIgnoreRule(row.id);
  ElMessage.success("规则已删除");
  await load();
}

/** saveSettings 保存采集设置。 */
async function saveSettings(): Promise<void> {
  if (!settings.value) return;
  saving.value = true;
  try {
    const result = await ChangeAPI.saveSettings(settings.value);
    if (result.failed > 0) {
      ElMessage.warning(
        `设置已保存：成功下发 ${result.pushed} 台，失败 ${result.failed} 台（离线主机会在重连后生效）`
      );
    } else if (result.pushed > 0) {
      ElMessage.success(`设置已保存并下发到 ${result.pushed} 台在线主机`);
    } else {
      ElMessage.success("设置已保存（当前无在线主机，Agent 重连后生效）");
    }
  } finally {
    saving.value = false;
  }
}
</script>

<style scoped>
.ignore-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.block-header {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
}
.platform-picker {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-left: auto;
}
.platform-tag {
  margin-left: auto;
}
.platform-hint {
  margin-bottom: 10px;
  line-height: 1.5;
}
.dim {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.hint {
  margin-top: 8px;
}
.unit {
  margin-left: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.full {
  width: 100%;
}
.source-switches {
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
}
.source-switch {
  margin-right: 4px;
}
.switch-hint {
  width: 100%;
  margin-top: 4px;
}
.blocked-box {
  padding-top: 10px;
  margin-top: 12px;
  border-top: 1px dashed var(--el-border-color-lighter);
}
.blocked-title {
  margin-bottom: 4px;
  font-size: 12.5px;
  font-weight: 600;
}
.blocked-item {
  line-height: 1.7;
}
</style>
