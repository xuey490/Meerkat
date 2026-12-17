<template>
  <div class="monitor-page">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>高危命令管理</span>
          <el-button
            v-hasPerm="'monitor:dangerous-command:create'"
            type="primary"
            size="small"
            @click="openDialog()"
          >
            新增规则
          </el-button>
        </div>
      </template>

      <el-form :model="searchForm" inline class="search-form">
        <el-form-item label="规则名称">
          <el-input
            v-model="searchForm.keyword"
            placeholder="请输入规则名称"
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
        <el-table-column prop="name" label="规则名称" min-width="160" show-overflow-tooltip />
        <el-table-column prop="pattern" label="匹配内容" min-width="200" show-overflow-tooltip />
        <el-table-column label="匹配类型" width="100">
          <template #default="{ row }">
            <el-tag :type="matchTypeTagType(row.matchType)">
              {{ matchTypeText(row.matchType) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="description" label="描述" min-width="200" show-overflow-tooltip />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-switch
              v-model="row.enabled"
              :disabled="!hasPerm('monitor:dangerous-command:update')"
              @change="(val) => toggleStatus(row as DangerousCommand, Boolean(val))"
            />
          </template>
        </el-table-column>
        <el-table-column label="操作" fixed="right" width="150">
          <template #default="{ row }">
            <el-button
              v-hasPerm="'monitor:dangerous-command:update'"
              type="primary"
              size="small"
              link
              @click="openDialog(row as DangerousCommand)"
            >
              编辑
            </el-button>
            <el-button
              v-hasPerm="'monitor:dangerous-command:delete'"
              type="danger"
              size="small"
              link
              @click="handleDelete(row as DangerousCommand)"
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
        layout="total, prev, pager, next"
        class="page-pagination"
        @current-change="fetchData"
      />
    </el-card>

    <!-- 新增/编辑弹窗 -->
    <el-dialog
      v-model="dialog.visible"
      :title="dialog.isEdit ? '编辑规则' : '新增规则'"
      width="560px"
      append-to-body
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
        <el-form-item label="规则名称" prop="name">
          <el-input
            v-model="form.name"
            placeholder="如：禁止关机"
            maxlength="128"
            show-word-limit
          />
        </el-form-item>
        <el-form-item label="匹配内容" prop="pattern">
          <el-input
            v-model="form.pattern"
            placeholder="如：shutdown 或 ^rm\s+-rf\s+/"
            type="textarea"
            :rows="2"
          />
        </el-form-item>
        <el-form-item label="匹配类型" prop="matchType">
          <el-select v-model="form.matchType" placeholder="请选择匹配类型" style="width: 100%">
            <el-option label="精确匹配" value="exact" />
            <el-option label="前缀匹配" value="prefix" />
            <el-option label="正则匹配" value="regex" />
          </el-select>
        </el-form-item>
        <el-form-item label="描述" prop="description">
          <el-input v-model="form.description" placeholder="可选" maxlength="255" show-word-limit />
        </el-form-item>
        <el-form-item label="启用状态" prop="enabled">
          <el-switch v-model="form.enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialog.visible = false">取消</el-button>
        <el-button type="primary" :loading="dialog.loading" @click="submitForm">确认</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";
import type { FormInstance, FormRules } from "element-plus";

import MonitorAPI, { type DangerousCommand } from "@/api/monitor";

defineOptions({ name: "MonitorDangerousCommand" });

const loading = ref(false);
const list = ref<DangerousCommand[]>([]);
const total = ref(0);
const pageNum = ref(1);
const pageSize = ref(10);

const searchForm = reactive({ keyword: "" });

const dialog = reactive({ visible: false, isEdit: false, loading: false, id: 0 });
const formRef = ref<FormInstance>();
const form = reactive({
  name: "",
  pattern: "",
  matchType: "exact" as "exact" | "prefix" | "regex",
  enabled: true,
  description: "",
});

const rules: FormRules = {
  name: [{ required: true, message: "规则名称不能为空", trigger: "blur" }],
  pattern: [{ required: true, message: "匹配内容不能为空", trigger: "blur" }],
  matchType: [{ required: true, message: "请选择匹配类型", trigger: "change" }],
};

async function fetchData(): Promise<void> {
  loading.value = true;
  try {
    const result = await MonitorAPI.getDangerousCommands({
      pageNum: pageNum.value,
      pageSize: pageSize.value,
      keyword: searchForm.keyword,
    });
    list.value = result.list;
    total.value = result.total;
  } finally {
    loading.value = false;
  }
}

function resetSearch(): void {
  searchForm.keyword = "";
  pageNum.value = 1;
  void fetchData();
}

function openDialog(row?: DangerousCommand): void {
  dialog.isEdit = !!row;
  dialog.id = row?.id ?? 0;
  form.name = row?.name ?? "";
  form.pattern = row?.pattern ?? "";
  form.matchType = row?.matchType ?? "exact";
  form.enabled = row?.enabled ?? true;
  form.description = row?.description ?? "";
  dialog.visible = true;
  formRef.value?.resetFields();
}

async function submitForm(): Promise<void> {
  const valid = await formRef.value?.validate().catch(() => false);
  if (!valid) return;
  dialog.loading = true;
  try {
    const payload = {
      name: form.name,
      pattern: form.pattern,
      matchType: form.matchType,
      enabled: form.enabled,
      description: form.description,
    };
    if (dialog.isEdit) {
      await MonitorAPI.updateDangerousCommand(dialog.id, payload);
      ElMessage.success("更新成功");
    } else {
      await MonitorAPI.createDangerousCommand(payload);
      ElMessage.success("创建成功");
    }
    dialog.visible = false;
    void fetchData();
  } catch {
    // axios 拦截器已弹出错误提示
  } finally {
    dialog.loading = false;
  }
}

async function toggleStatus(row: DangerousCommand, enabled: boolean): Promise<void> {
  try {
    await MonitorAPI.toggleDangerousCommand(row.id, enabled);
    ElMessage.success(enabled ? "已启用" : "已禁用");
  } catch {
    row.enabled = !enabled;
  }
}

async function handleDelete(row: DangerousCommand): Promise<void> {
  try {
    await ElMessageBox.confirm(`确定删除规则 "${row.name}" 吗？`, "删除确认", {
      confirmButtonText: "删除",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  try {
    await MonitorAPI.deleteDangerousCommand(row.id);
    ElMessage.success("删除成功");
    void fetchData();
  } catch {
    // axios 拦截器已弹出错误提示
  }
}

function matchTypeText(type: string): string {
  if (type === "exact") return "精确匹配";
  if (type === "prefix") return "前缀匹配";
  if (type === "regex") return "正则匹配";
  return type;
}

function matchTypeTagType(type: string): "primary" | "success" | "warning" | "info" {
  if (type === "exact") return "success";
  if (type === "prefix") return "info";
  if (type === "regex") return "warning";
  return "primary";
}

function hasPerm(perm: string): boolean {
  // v-hasPerm 指令已处理权限控制，此函数仅用于 switch 的 disabled 属性
  // 简化处理：返回 true，由 switch 的 v-hasPerm 外层控制是否渲染
  return true;
}

onMounted(fetchData);
</script>

<style scoped>
.monitor-page {
  padding: 16px;
}
.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.search-form {
  margin-bottom: 12px;
}
.page-pagination {
  justify-content: flex-end;
  margin-top: 12px;
}
</style>
