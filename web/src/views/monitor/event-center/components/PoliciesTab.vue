<template>
  <div class="policies-tab">
    <!-- 全局降噪与额度 -->
    <el-card shadow="never" class="block-card">
      <template #header>
        <div class="card-header">
          <span>全局降噪与额度</span>
          <el-button
            v-hasPerm="'monitor:eventcenter:config'"
            type="primary"
            size="small"
            :loading="noiseSaving"
            @click="saveNoise"
          >
            保存
          </el-button>
        </div>
      </template>
      <el-form inline class="noise-form">
        <el-form-item label="维护窗口">
          <el-input v-model="noise.maintenanceStart" placeholder="02:00" style="width: 100px" />
          <span class="dash">–</span>
          <el-input v-model="noise.maintenanceEnd" placeholder="04:00" style="width: 100px" />
        </el-form-item>
        <el-form-item label="每日触发上限（每策略）">
          <el-input-number v-model="noise.dailyRuns" :min="0" :max="10000" />
        </el-form-item>
      </el-form>
      <div class="form-help">
        维护窗口该时段只记录事件、不唤起处置；留空表示不启用。每日触发上限为单个策略一天最多触发几次，0
        表示不限。
      </div>
    </el-card>

    <!-- 策略列表 -->
    <el-card shadow="never" class="block-card">
      <template #header>
        <div class="card-header">
          <span>处置策略</span>
          <div class="header-right">
            <el-button
              v-hasPerm="'monitor:eventcenter:delete'"
              type="danger"
              plain
              size="small"
              :disabled="!hasSelection"
              @click="removeSelected"
            >
              删除所选{{ selectedCount ? `（${selectedCount}）` : "" }}
            </el-button>
            <el-button
              v-hasPerm="'monitor:eventcenter:config'"
              type="primary"
              size="small"
              @click="openEditor()"
            >
              + 新建策略
            </el-button>
          </div>
        </div>
      </template>

      <el-alert
        title="策略是数据不是代码：改模式、调阈值、加新策略都不用重启。影子=只观察不执行；协助=只读自动、写动作需人工；自主=仅白名单内的低危动作自动执行。"
        type="info"
        :closable="false"
        class="hint"
      />

      <el-table
        ref="tableRef"
        v-loading="loading"
        :data="policies"
        stripe
        @selection-change="handleSelectionChange"
      >
        <el-table-column type="selection" width="42" fixed="left" align="center" />
        <el-table-column prop="name" label="策略" width="170">
          <template #default="{ row }">
            <span class="mono">{{ row.name }}</span>
            <el-tooltip v-if="row.disabledReason" :content="row.disabledReason" placement="top">
              <el-icon class="warn-ico"><WarningFilled /></el-icon>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column prop="description" label="摘要" min-width="240" show-overflow-tooltip />
        <el-table-column label="场景" width="110">
          <template #default="{ row }">
            <el-tag size="small" type="info">{{ familyText(row.family) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="minSeverity" label="触发等级" width="90" />
        <el-table-column label="模式" width="80">
          <template #default="{ row }">
            <el-tag size="small" :type="modeTagType(row.mode)">{{ modeText(row.mode) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="冷却" width="90">
          <template #default="{ row }">{{ row.cooldownSec }}s</template>
        </el-table-column>
        <el-table-column label="启用" width="80">
          <template #default="{ row }">
            <el-switch
              v-model="row.enabled"
              :disabled="!canConfig"
              @change="
                (val: string | number | boolean) => togglePolicy(row as TriggerPolicy, Boolean(val))
              "
            />
          </template>
        </el-table-column>
        <el-table-column label="操作" width="120" fixed="right">
          <template #default="{ row }">
            <el-button
              v-hasPerm="'monitor:eventcenter:config'"
              size="small"
              link
              type="primary"
              @click="openEditor(row as TriggerPolicy)"
            >
              编辑
            </el-button>
            <el-button
              v-hasPerm="'monitor:eventcenter:delete'"
              size="small"
              link
              type="danger"
              @click="deletePolicy(row as TriggerPolicy)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <!-- 策略编辑器 -->
    <el-dialog
      v-model="editorVisible"
      :title="editingId ? '编辑策略' : '新建策略'"
      width="640px"
      top="6vh"
      append-to-body
    >
      <el-form :model="form" label-width="110px">
        <el-form-item label="策略名" required>
          <el-input v-model="form.name" :disabled="!!editingId" placeholder="例如 auth-anomaly" />
        </el-form-item>
        <el-form-item label="一句话说明">
          <el-input v-model="form.description" placeholder="这个策略管什么" />
        </el-form-item>
        <el-form-item label="适用场景" required>
          <el-select v-model="form.family" style="width: 100%">
            <el-option v-for="f in knownFamilies" :key="f" :value="f" :label="familyText(f)" />
          </el-select>
        </el-form-item>
        <el-form-item label="触发等级">
          <el-select v-model="form.minSeverity" style="width: 100%">
            <el-option v-for="s in severityOptions" :key="s" :value="s" :label="s" />
          </el-select>
        </el-form-item>
        <el-form-item label="运行模式">
          <el-radio-group v-model="form.mode">
            <el-radio-button value="shadow">影子 shadow</el-radio-button>
            <el-radio-button value="assist">协助 assist</el-radio-button>
            <el-radio-button value="auto">自主 auto</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="冷却（秒）">
          <el-input-number v-model="form.cooldownSec" :min="0" :max="86400" :step="300" />
        </el-form-item>
        <el-form-item label="写动作上限">
          <el-input-number v-model="form.maxWrites" :min="0" :max="20" />
        </el-form-item>
        <el-form-item label="最大步数">
          <el-input-number v-model="form.maxSteps" :min="1" :max="50" />
        </el-form-item>
        <el-form-item label="最长时长（秒）">
          <el-input-number v-model="form.maxSeconds" :min="30" :max="3600" :step="30" />
        </el-form-item>
        <el-form-item label="允许的工具">
          <el-input
            v-model="form.allowTools"
            type="textarea"
            :rows="2"
            placeholder='JSON 数组，如 ["read_file","block_ip"]'
          />
        </el-form-item>
        <el-form-item label="拒绝的工具">
          <el-input v-model="form.denyTools" type="textarea" :rows="2" placeholder="JSON 数组" />
        </el-form-item>
        <el-form-item label="免确认工具">
          <el-input
            v-model="form.autoTools"
            type="textarea"
            :rows="2"
            placeholder="auto 模式下免确认执行的写工具"
          />
        </el-form-item>
        <el-form-item label="处置剧本">
          <el-input
            v-model="form.prompt"
            type="textarea"
            :rows="4"
            placeholder="交给处置执行方的剧本；{title} 引用事件标题"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editorVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitPolicy">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ElMessage, ElMessageBox, type TableInstance } from "element-plus";

import EventCenterAPI from "@/api/eventcenter";
import type { NoiseSettings, TriggerPolicy } from "@/api/eventcenter/types";
import { useTableSelection } from "@/composables";
import { familyText, modeTagType, modeText } from "./display";

const props = defineProps<{
  /** 传入则隐藏配置入口（服务器详情抽屉里只读展示）。 */
  readonly?: boolean;
}>();

const loading = ref(false);
const tableRef = ref<TableInstance>();
const policies = ref<TriggerPolicy[]>([]);
/** 多选：选中的策略 ID 用于批量删除。 */
const { selectedIds, selectedCount, hasSelection, handleSelectionChange, clearSelection } =
  useTableSelection<TriggerPolicy>();
const noise = ref<NoiseSettings>({ maintenanceStart: "", maintenanceEnd: "", dailyRuns: 0 });
const noiseSaving = ref(false);
const saving = ref(false);
const knownFamilies = ref<string[]>([]);

const editorVisible = ref(false);
const editingId = ref(0);
const form = ref<Partial<TriggerPolicy>>({});

const severityOptions = ["critical", "high", "medium", "low", "info"];

const canConfig = computed(() => !props.readonly);

async function fetchData(): Promise<void> {
  loading.value = true;
  try {
    policies.value = await EventCenterAPI.getPolicies();
    clearSelection();
    tableRef.value?.clearSelection();
    const settings = await EventCenterAPI.getSettings();
    noise.value = settings.noise;
    void loadFamilies().then((families) => {
      knownFamilies.value = families;
    });
  } finally {
    loading.value = false;
  }
}

async function loadFamilies(): Promise<string[]> {
  try {
    const facets = await EventCenterAPI.getFacets();
    return facets.knownFamilies || [];
  } catch {
    return [];
  }
}

async function saveNoise(): Promise<void> {
  noiseSaving.value = true;
  try {
    await EventCenterAPI.updateNoiseSettings(noise.value);
    ElMessage.success("已保存");
  } catch {
    // 拦截器已提示
  } finally {
    noiseSaving.value = false;
  }
}

async function togglePolicy(row: TriggerPolicy, enabled: boolean): Promise<void> {
  try {
    await EventCenterAPI.updatePolicy(row.id, { ...row, enabled });
    ElMessage.success(enabled ? "已启用" : "已禁用");
  } catch {
    row.enabled = !enabled;
  }
}

function openEditor(row?: TriggerPolicy): void {
  editingId.value = row?.id ?? 0;
  form.value = row
    ? { ...row }
    : {
        name: "",
        description: "",
        family: "",
        minSeverity: "high",
        mode: "shadow",
        cooldownSec: 1800,
        maxWrites: 1,
        maxSteps: 12,
        maxSeconds: 300,
        allowTools: "",
        denyTools: "",
        autoTools: "",
        prompt: "",
        enabled: true,
      };
  editorVisible.value = true;
}

async function submitPolicy(): Promise<void> {
  if (!form.value.name?.trim()) {
    ElMessage.warning("请填写策略名");
    return;
  }
  saving.value = true;
  try {
    if (editingId.value) {
      await EventCenterAPI.updatePolicy(editingId.value, form.value);
      ElMessage.success("已更新");
    } else {
      await EventCenterAPI.createPolicy(form.value);
      ElMessage.success("已创建");
    }
    editorVisible.value = false;
    void fetchData();
  } catch {
    // 拦截器已提示
  } finally {
    saving.value = false;
  }
}

async function deletePolicy(row: TriggerPolicy): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确认删除策略「${row.name}」？已产生的事件记录会保留，只是不再按它自动处置。`,
      "删除确认",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    await EventCenterAPI.deletePolicy(row.id);
    ElMessage.success("已删除");
    void fetchData();
  } catch {
    // 拦截器已提示
  }
}

/** removeSelected 批量删除选中的策略（已产生的事件记录保留）。 */
async function removeSelected(): Promise<void> {
  const ids = selectedIds.value.map(Number);
  if (!ids.length) return;
  try {
    await ElMessageBox.confirm(
      `确认删除选中的 ${ids.length} 条策略？已产生的事件记录会保留，只是不再按它们自动处置。`,
      "删除策略",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" }
    );
  } catch {
    return;
  }
  try {
    const res = await EventCenterAPI.deletePolicies(ids);
    ElMessage.success(`已删除 ${res.removed} 条策略`);
    void fetchData();
  } catch {
    // 拦截器已提示
  }
}

defineExpose({
  refresh: fetchData,
});

onMounted(fetchData);
</script>

<style scoped>
.block-card {
  margin-bottom: 14px;
}
.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.header-right {
  display: flex;
  gap: 8px;
  align-items: center;
}
.dash {
  margin: 0 6px;
  color: var(--el-text-color-secondary);
}
/* 降噪表单：去掉 inline form-item 自带的底边距，让说明文字接在表单下方
   且无论如何都不会叠到输入行上（此前用负 margin 上拉导致重叠）。 */
.noise-form :deep(.el-form-item) {
  margin-right: 28px;
  margin-bottom: 0;
}
.form-help {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}
.hint {
  margin-bottom: 10px;
}
.mono {
  font-family: "JetBrains Mono", Consolas, monospace;
  font-size: 12px;
}
.warn-ico {
  margin-left: 4px;
  color: var(--el-color-warning);
}
</style>
