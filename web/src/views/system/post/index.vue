<template>
  <div class="page-container">
    <el-card class="page-search" shadow="never">
      <el-form ref="queryFormRef" :model="params" :inline="true" label-width="auto">
        <el-form-item label="关键字" prop="keywords">
          <el-input
            v-model="params.keywords"
            placeholder="请输入岗位名称/编码"
            clearable
            @keyup.enter="handleQuery"
          />
        </el-form-item>

        <el-form-item label="状态" prop="status">
          <el-select v-model="params.status" placeholder="全部" clearable style="width: 120px">
            <el-option label="正常" :value="CommonStatus.ENABLED" />
            <el-option label="停用" :value="CommonStatus.DISABLED" />
          </el-select>
        </el-form-item>

        <el-form-item>
          <el-button type="primary" @click="handleQuery">搜索</el-button>
          <el-button @click="handleResetQuery">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card ref="tableWrapperRef" class="page-content" shadow="never">
      <div class="page-toolbar">
        <div class="page-toolbar__left">
          <el-button v-hasPerm="['sys:post:create']" type="primary" @click="openDialog()">
            新增
          </el-button>
          <el-button
            v-hasPerm="['sys:post:delete']"
            type="danger"
            :disabled="selectedIds.length === 0"
            @click="handleDelete()"
          >
            删除
          </el-button>
        </div>
        <div class="page-toolbar__right">
          <el-tooltip content="刷新" placement="top">
            <el-button class="page-icon-btn" @click="fetchData">
              <el-icon><Refresh /></el-icon>
            </el-button>
          </el-tooltip>
          <el-tooltip content="全屏" placement="top">
            <el-button class="page-icon-btn" @click="toggleFullscreen">
              <el-icon><FullScreen /></el-icon>
            </el-button>
          </el-tooltip>
        </div>
      </div>

      <div class="page-table-wrapper">
        <el-table
          ref="dataTableRef"
          v-loading="loading"
          class="page-table"
          :data="list"
          height="100%"
          highlight-current-row
          border
          @selection-change="handleSelectionChange"
        >
          <el-table-column type="selection" width="50" align="center" />
          <el-table-column label="岗位名称" prop="name" min-width="140" />
          <el-table-column label="岗位编码" prop="code" min-width="140" />
          <el-table-column label="排序" prop="sort" width="80" align="center" />
          <el-table-column label="状态" prop="status" width="90" align="center">
            <template #default="{ row }">
              <el-tag
                :type="row.status === CommonStatus.ENABLED ? 'success' : 'danger'"
                size="small"
              >
                {{ row.status === CommonStatus.ENABLED ? "正常" : "停用" }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="备注" prop="remark" min-width="160" show-overflow-tooltip />
          <el-table-column label="创建时间" prop="createTime" width="180" />
          <el-table-column fixed="right" label="操作" width="160" align="center">
            <template #default="{ row }">
              <el-button
                v-hasPerm="['sys:post:update']"
                type="primary"
                size="small"
                link
                @click="openDialog(row.id)"
              >
                编辑
              </el-button>
              <el-button
                v-hasPerm="['sys:post:delete']"
                type="danger"
                size="small"
                link
                @click="handleDelete(row.id)"
              >
                删除
              </el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <pagination
        v-if="total > 0"
        v-model:total="total"
        v-model:page="params.pageNum"
        v-model:limit="params.pageSize"
        @pagination="fetchData"
      />
    </el-card>

    <el-dialog
      v-model="dialogState.visible"
      :title="dialogState.title"
      width="500px"
      @close="closeDialog"
    >
      <el-form
        ref="dataFormRef"
        :model="formData"
        :rules="rules"
        label-suffix=":"
        label-width="100px"
      >
        <el-form-item label="岗位名称" prop="name">
          <el-input v-model="formData.name" placeholder="请输入岗位名称" :maxlength="50" />
        </el-form-item>
        <el-form-item label="岗位编码" prop="code">
          <el-input v-model="formData.code" placeholder="请输入岗位编码" :maxlength="50" />
        </el-form-item>
        <el-form-item label="排序" prop="sort">
          <el-input-number v-model="formData.sort" :min="1" :max="999" controls-position="right" />
        </el-form-item>
        <el-form-item label="状态" prop="status">
          <el-radio-group v-model="formData.status">
            <el-radio :value="CommonStatus.ENABLED">正常</el-radio>
            <el-radio :value="CommonStatus.DISABLED">停用</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="备注" prop="remark">
          <el-input
            v-model="formData.remark"
            type="textarea"
            :rows="3"
            :maxlength="200"
            show-word-limit
            placeholder="请输入备注"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <div class="dialog-footer">
          <el-button type="primary" @click="handleSubmit">确定</el-button>
          <el-button @click="closeDialog">取消</el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from "element-plus";
import { Refresh, FullScreen } from "@element-plus/icons-vue";

import PostAPI from "@/api/system/post";
import type { PostItem, PostForm, PostQueryParams } from "@/api/system/post";
import { CommonStatus } from "@/enums";
import { usePageTable } from "@/composables";

defineOptions({
  name: "Post",
  inheritAttrs: false,
});

const tableWrapperRef = ref<HTMLElement | null>(null);
const { toggle: toggleFullscreen } = useFullscreen(tableWrapperRef);

const queryFormRef = ref<FormInstance>();
const dataFormRef = ref<FormInstance>();

/** 分页表格数据管理 */
const { loading, list, total, params, fetchData, handleQuery, handleResetQuery } = usePageTable<
  PostItem,
  PostQueryParams
>({
  initialParams: { pageNum: 1, pageSize: 10, keywords: "", status: undefined },
  request: PostAPI.getPage,
  onBeforeReset: () => queryFormRef.value?.resetFields(),
});

const dialogState = reactive({ title: "", visible: false });
const selectedIds = ref<string[]>([]);

const formData = reactive<PostForm>({
  id: undefined,
  name: "",
  code: "",
  sort: 1,
  status: CommonStatus.ENABLED,
  remark: "",
});

const rules: FormRules = {
  name: [{ required: true, message: "请输入岗位名称", trigger: "blur" }],
  code: [{ required: true, message: "请输入岗位编码", trigger: "blur" }],
};

/**
 * 表格勾选变化
 */
function handleSelectionChange(selection: PostItem[]): void {
  selectedIds.value = selection.map((item) => item.id);
}

/**
 * 打开新增/编辑岗位弹窗
 */
async function openDialog(id?: string): Promise<void> {
  dialogState.visible = true;
  if (id) {
    dialogState.title = "修改岗位";
    const data = await PostAPI.getFormData(id);
    Object.assign(formData, data);
  } else {
    dialogState.title = "新增岗位";
    Object.assign(formData, {
      id: undefined,
      name: "",
      code: "",
      sort: 1,
      status: CommonStatus.ENABLED,
      remark: "",
    });
  }
}

/**
 * 校验并提交岗位表单
 */
async function handleSubmit(): Promise<void> {
  const valid = await dataFormRef.value?.validate().catch(() => false);
  if (!valid) return;

  loading.value = true;
  try {
    if (formData.id) {
      await PostAPI.update(formData.id, formData);
      ElMessage.success("修改成功");
    } else {
      await PostAPI.create(formData);
      ElMessage.success("新增成功");
    }
    closeDialog();
    handleResetQuery();
  } finally {
    loading.value = false;
  }
}

/**
 * 关闭弹窗并重置表单
 */
function closeDialog(): void {
  dialogState.visible = false;
  dataFormRef.value?.resetFields();
  dataFormRef.value?.clearValidate();
  formData.id = undefined;
}

/**
 * 删除岗位（未传 ID 时删除勾选项）
 */
async function handleDelete(id?: string): Promise<void> {
  const ids = id ?? selectedIds.value.join(",");
  if (!ids) {
    ElMessage.warning("请选择要删除的岗位");
    return;
  }
  await ElMessageBox.confirm("确认删除选中的岗位?", "警告", {
    confirmButtonText: "确定",
    cancelButtonText: "取消",
    type: "warning",
  });
  loading.value = true;
  try {
    await PostAPI.deleteByIds(ids);
    ElMessage.success("删除成功");
    selectedIds.value = [];
    handleResetQuery();
  } finally {
    loading.value = false;
  }
}

onMounted(() => {
  handleQuery();
});
</script>
