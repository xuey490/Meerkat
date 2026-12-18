<template>
  <div class="page-container">
    <el-card class="page-search" shadow="never">
      <el-form ref="queryFormRef" :model="params" :inline="true">
        <el-form-item prop="keywords" label="关键字">
          <el-input
            v-model="params.keywords"
            placeholder="角色名称"
            clearable
            @keyup.enter="handleQuery"
          />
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
          <el-button type="primary" @click="handleCreateClick()">新增</el-button>
          <el-button type="danger" :disabled="!hasSelection" @click="handleBatchDelete()">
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
          <el-table-column type="selection" width="55" align="center" />
          <el-table-column label="角色名称" prop="name" min-width="100" />
          <el-table-column label="角色编码" prop="code" width="150" />

          <el-table-column label="数据权限" align="center" width="140" prop="dataScopeLabel" />

          <el-table-column label="状态" align="center" width="100">
            <template #default="scope">
              <el-tag v-if="scope.row.status === CommonStatus.ENABLED" type="success">正常</el-tag>
              <el-tag v-else type="info">禁用</el-tag>
            </template>
          </el-table-column>

          <el-table-column label="排序" align="center" width="80" prop="sort" />

          <el-table-column fixed="right" label="操作" width="180" align="center">
            <template #default="scope">
              <div>
                <el-button
                  v-hasPerm="'sys:role:assign-menu'"
                  type="primary"
                  size="small"
                  link
                  @click="handleAssignPermClick(scope.row)"
                >
                  菜单设置
                </el-button>
                <el-button type="primary" size="small" link @click="handleEditClick(scope.row.id)">
                  编辑
                </el-button>
                <el-button type="danger" size="small" link @click="handleDelete(scope.row.id)">
                  删除
                </el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <pagination
        v-if="total > 0"
        v-model:total="total"
        v-model:page="params.pageNum"
        v-model:limit="params.pageSize"
        class="page-pagination"
        @pagination="fetchData"
      />
    </el-card>

    <el-dialog
      v-model="dialogState.visible"
      :title="dialogState.title"
      width="600px"
      @close="closeDialog"
    >
      <el-form ref="roleFormRef" :model="formData" :rules="rules" label-width="100px">
        <el-form-item label="角色名称" prop="name">
          <el-input v-model="formData.name" placeholder="请输入角色名称" />
        </el-form-item>

        <el-form-item label="角色编码" prop="code">
          <el-input v-model="formData.code" placeholder="请输入角色编码" />
        </el-form-item>

        <el-form-item label="数据权限" prop="dataScope">
          <el-select v-model="formData.dataScope" placeholder="请选择数据权限" style="width: 100%">
            <el-option
              v-for="item in dataScopeOptions"
              :key="item.value"
              :label="item.label"
              :value="item.value"
            />
          </el-select>
        </el-form-item>

        <el-form-item
          v-if="formData.dataScope === DATA_SCOPE_CUSTOM"
          label="选择部门"
          prop="deptIds"
        >
          <el-tree-select
            v-model="formData.deptIds"
            :data="deptOptions"
            multiple
            :render-after-expand="false"
            check-strictly
            placeholder="请选择部门"
            style="width: 100%"
          />
        </el-form-item>

        <el-form-item label="状态" prop="status">
          <el-radio-group v-model="formData.status">
            <el-radio :value="CommonStatus.ENABLED">正常</el-radio>
            <el-radio :value="CommonStatus.DISABLED">停用</el-radio>
          </el-radio-group>
        </el-form-item>

        <el-form-item label="排序" prop="sort">
          <el-input-number
            v-model="formData.sort"
            controls-position="right"
            :min="0"
            style="width: 100px"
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

    <MenuPermissionDialog
      v-model="assignPermDialogVisible"
      :title="'【' + checkedRole.name + '】菜单设置'"
      :size="drawerSize"
      :menu-options="menuPermOptions"
      :checked-ids="assignPermCheckedIds"
      :loading="loading"
      :submitting="assignPermSubmitting"
      @submit="handleAssignPermSubmit"
    />
  </div>
</template>

<script setup lang="ts">
import { useFullscreen } from "@vueuse/core";
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from "element-plus";
import { FullScreen, Refresh } from "@element-plus/icons-vue";

import RoleAPI from "@/api/system/role";
import type { RoleForm, RoleItem, RoleQueryParams } from "@/api/system/role";
import MenuAPI from "@/api/system/menu";
import DeptAPI from "@/api/system/dept";
import type { OptionItem } from "@/api/common";
import { useAppStore } from "@/stores";
import { usePageTable, useTableSelection } from "@/composables";
import { CommonStatus, DeviceEnum } from "@/enums";

import MenuPermissionDialog from "@/components/MenuPermissionDialog/index.vue";

defineOptions({
  name: "Role",
  inheritAttrs: false,
});

const appStore = useAppStore();

const tableWrapperRef = ref<HTMLElement | null>(null);
const { toggle: toggleFullscreen } = useFullscreen(tableWrapperRef);

const queryFormRef = ref<FormInstance>();
const roleFormRef = ref<FormInstance>();

// 自定义数据权限取值
const DATA_SCOPE_CUSTOM = 5;

const dataScopeOptions = [
  { label: "全部数据", value: 1 },
  { label: "部门及子部门数据", value: 2 },
  { label: "本部门数据", value: 3 },
  { label: "本人数据", value: 4 },
  { label: "自定义部门数据", value: DATA_SCOPE_CUSTOM },
];

/** 分页表格数据管理 */
const { loading, list, total, params, fetchData, handleQuery, handleResetQuery } = usePageTable<
  RoleItem,
  RoleQueryParams
>({
  initialParams: {
    pageNum: 1,
    pageSize: 10,
    keywords: "",
  },
  request: RoleAPI.getPage,
  onBeforeReset: () => queryFormRef.value?.resetFields(),
});

const { selectedIds, hasSelection, handleSelectionChange } = useTableSelection<RoleItem>();

const dialogState = reactive({
  title: "",
  visible: false,
});

const initialFormData: RoleForm = {
  sort: 1,
  status: CommonStatus.ENABLED,
};

const formData = reactive<RoleForm>({ ...initialFormData });

const rules: FormRules<RoleForm> = {
  name: [{ required: true, message: "请输入角色名称", trigger: "blur" }],
  code: [{ required: true, message: "请输入角色编码", trigger: "blur" }],
  dataScope: [{ required: true, message: "请选择数据权限", trigger: "blur" }],
  deptIds: [{ required: true, message: "请选择部门", trigger: "blur" }],
  status: [{ required: true, message: "请选择状态", trigger: "blur" }],
};

// 部门下拉选项（懒加载，新增/编辑时才请求）
const deptOptions = ref<OptionItem[]>([]);

interface CheckedRole {
  id?: string;
  name?: string;
}
const checkedRole = ref<CheckedRole>({});
const assignPermDialogVisible = ref(false);
const menuPermOptions = ref<OptionItem[]>([]);
const assignPermCheckedIds = ref<string[]>([]);
const assignPermSubmitting = ref(false);

const drawerSize = computed(() => (appStore.device === DeviceEnum.DESKTOP ? "600px" : "90%"));

/**
 * 打开角色表单弹窗
 */
function openDialog(): void {
  dialogState.visible = true;
}

/**
 * 关闭角色表单弹窗
 *
 * 同步清理表单数据和校验状态
 */
function closeDialog(): void {
  dialogState.visible = false;
  resetForm();
}

/**
 * 重置角色表单
 */
function resetForm(): void {
  roleFormRef.value?.resetFields();
  roleFormRef.value?.clearValidate();
  Object.keys(formData).forEach((key) => {
    delete (formData as Record<string, unknown>)[key];
  });
  Object.assign(formData, initialFormData);
}

/**
 * 打开新增角色弹窗
 *
 * 部门下拉首次打开时请求，之后复用缓存
 */
async function handleCreateClick(): Promise<void> {
  dialogState.title = "新增角色";
  if (deptOptions.value.length === 0) {
    deptOptions.value = await DeptAPI.getOptions();
  }
  openDialog();
}

/**
 * 打开编辑角色弹窗
 *
 * @param roleId 角色 ID
 */
async function handleEditClick(roleId: string): Promise<void> {
  dialogState.title = "修改角色";
  if (deptOptions.value.length === 0) {
    deptOptions.value = await DeptAPI.getOptions();
  }
  const data = await RoleAPI.getFormData(roleId);
  Object.assign(formData, data);
  openDialog();
}

/**
 * 校验并提交角色表单
 *
 * 非自定义数据权限时丢弃部门 ID
 */
async function handleSubmit(): Promise<void> {
  const valid = await roleFormRef.value?.validate().then(
    () => true,
    () => false
  );
  if (!valid) return;

  const submitData: RoleForm = { ...formData };
  if (submitData.dataScope !== DATA_SCOPE_CUSTOM) {
    submitData.deptIds = undefined;
  }

  loading.value = true;
  try {
    const roleId = formData.id;
    if (roleId) {
      await RoleAPI.update(roleId, submitData);
      ElMessage.success("修改成功");
    } else {
      await RoleAPI.create(submitData);
      ElMessage.success("新增成功");
    }
    closeDialog();
    handleResetQuery();
  } finally {
    loading.value = false;
  }
}

/**
 * 删除单个或批量角色
 *
 * @param roleId 指定时删除单个角色；不指定时删除表格勾选项
 */
async function handleDelete(roleId?: string): Promise<void> {
  const roleIds = roleId ?? selectedIds.value.join(",");
  if (!roleIds) {
    ElMessage.warning("请勾选删除项");
    return;
  }

  try {
    await ElMessageBox.confirm("确认删除已选中的数据项?", "警告", {
      confirmButtonText: "确定",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    ElMessage.info("已取消删除");
    return;
  }

  loading.value = true;
  try {
    await RoleAPI.deleteByIds(roleIds);
    ElMessage.success("删除成功");
    handleResetQuery();
  } finally {
    loading.value = false;
  }
}

/**
 * 批量删除当前勾选角色
 */
function handleBatchDelete(): void {
  handleDelete();
}

/**
 * 打开「菜单设置」抽屉并回显角色已授权的菜单
 *
 * @param row 当前角色行
 */
async function handleAssignPermClick(row: RoleItem): Promise<void> {
  const roleId = row.id;
  if (!roleId) return;

  assignPermDialogVisible.value = true;
  checkedRole.value = {
    id: roleId,
    name: row.name,
  };
  assignPermCheckedIds.value = [];

  loading.value = true;
  try {
    const [menuOptions, checkedMenuIds] = await Promise.all([
      MenuAPI.getOptions(),
      RoleAPI.getRoleMenuIds(roleId),
    ]);

    menuPermOptions.value = menuOptions;
    assignPermCheckedIds.value = checkedMenuIds ?? [];
  } finally {
    loading.value = false;
  }
}

/**
 * 提交当前角色的菜单配置
 *
 * @param menuIds 勾选的菜单ID（含半选父节点，由弹窗组件计算）
 */
async function handleAssignPermSubmit(menuIds: number[]): Promise<void> {
  const roleId = checkedRole.value.id;
  if (!roleId) return;

  assignPermSubmitting.value = true;
  try {
    await RoleAPI.updateRoleMenus(roleId, menuIds);
    ElMessage.success("菜单设置成功");
    assignPermDialogVisible.value = false;
    handleResetQuery();
  } finally {
    assignPermSubmitting.value = false;
  }
}

onMounted(() => {
  handleQuery();
});
</script>
