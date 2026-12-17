<!-- 附件管理：左侧附件分类树，右侧当前分类下的附件列表 -->
<template>
  <div class="page-container page-container--split attachment-page">
    <aside class="page-aside">
      <div class="page-aside__inner">
        <div class="category-panel">
          <div class="category-panel__header">
            <span class="category-panel__title">附件分类</span>
            <el-tooltip content="新增分类" placement="top">
              <el-button
                v-hasPerm="['sys:attachment:category:create']"
                class="page-icon-btn"
                circle
                size="small"
                @click="openCategoryDialog()"
              >
                <el-icon><Plus /></el-icon>
              </el-button>
            </el-tooltip>
          </div>

          <el-input
            v-model="categoryFilter"
            class="category-panel__search"
            placeholder="搜索分类名称"
            clearable
            :prefix-icon="Search"
          />

          <el-scrollbar class="category-panel__body">
            <el-tree
              ref="categoryTreeRef"
              :data="categoryTree"
              :props="{ children: 'children', label: 'name' }"
              node-key="id"
              highlight-current
              default-expand-all
              :expand-on-click-node="false"
              :filter-node-method="filterCategory"
              @node-click="handleCategoryClick"
            >
              <template #default="{ data }">
                <div class="category-node">
                  <span class="category-node__label" :title="data.name">
                    <el-icon class="category-node__icon">
                      <FolderOpened />
                    </el-icon>
                    {{ data.name }}
                  </span>
                  <span class="category-node__actions" @click.stop>
                    <el-tooltip content="新增子分类" placement="top">
                      <el-icon
                        v-hasPerm="['sys:attachment:category:create']"
                        class="category-node__action"
                        @click="openCategoryDialog(undefined, data.id)"
                      >
                        <Plus />
                      </el-icon>
                    </el-tooltip>
                    <el-tooltip content="编辑分类" placement="top">
                      <el-icon
                        v-hasPerm="['sys:attachment:category:update']"
                        class="category-node__action"
                        @click="openCategoryDialog(data)"
                      >
                        <Edit />
                      </el-icon>
                    </el-tooltip>
                    <el-tooltip content="删除分类" placement="top">
                      <el-icon
                        v-hasPerm="['sys:attachment:category:delete']"
                        class="category-node__action category-node__action--danger"
                        @click="handleDeleteCategory(data)"
                      >
                        <Delete />
                      </el-icon>
                    </el-tooltip>
                  </span>
                </div>
              </template>
            </el-tree>
          </el-scrollbar>
        </div>
      </div>
    </aside>

    <div class="page-main">
      <el-card class="page-search" shadow="never">
        <el-form ref="queryFormRef" :model="params" :inline="true" label-width="auto">
          <el-form-item label="文件名" prop="keywords">
            <el-input
              v-model="params.keywords"
              placeholder="请输入文件名 / 备注"
              clearable
              @keyup.enter="handleQuery"
            />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" @click="handleQuery">搜索</el-button>
            <el-button @click="handleReset">重置</el-button>
          </el-form-item>
        </el-form>
      </el-card>

      <el-card ref="tableWrapperRef" class="page-content" shadow="never">
        <div class="page-toolbar">
          <div class="page-toolbar__left">
            <el-upload
              :show-file-list="false"
              :multiple="true"
              :http-request="handleUpload"
              :before-upload="beforeUpload"
            >
              <el-button
                v-hasPerm="['sys:attachment:upload']"
                type="primary"
                :loading="uploading"
              >
                <el-icon><UploadFilled /></el-icon>
                上传附件
              </el-button>
            </el-upload>
            <el-tag type="info" effect="plain" class="category-hint">
              当前分类：{{ currentCategoryName }}
            </el-tag>
          </div>
          <div class="page-toolbar__right">
            <el-tooltip content="刷新" placement="top">
              <el-button class="page-icon-btn" @click="handleRefresh">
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
            v-loading="loading"
            class="page-table"
            :data="list"
            height="100%"
            border
          >
            <el-table-column label="预览" width="90" align="center">
              <template #default="{ row }">
                <el-image
                  v-if="row.isImage"
                  class="attachment-thumb"
                  :src="row.url"
                  :preview-src-list="[row.url]"
                  preview-teleported
                  fit="cover"
                />
                <el-icon v-else class="attachment-thumb-icon">
                  <Document />
                </el-icon>
              </template>
            </el-table-column>
            <el-table-column label="文件名" min-width="220" show-overflow-tooltip>
              <template #default="{ row }">
                <el-link
                  type="primary"
                  :underline="false"
                  @click="handleView(row as AttachmentItem)"
                >
                  {{ row.originName || row.objectName }}
                </el-link>
              </template>
            </el-table-column>
            <el-table-column label="分类" prop="categoryName" width="130">
              <template #default="{ row }">
                {{ row.categoryName || "未分类" }}
              </template>
            </el-table-column>
            <el-table-column label="大小" prop="sizeInfo" width="110" align="right" />
            <el-table-column
              label="类型"
              prop="mimeType"
              min-width="160"
              show-overflow-tooltip
            />
            <el-table-column label="上传时间" prop="createTime" width="170" />
            <el-table-column fixed="right" label="操作" width="240" align="center">
              <template #default="{ row }">
                <el-button
                  type="primary"
                  size="small"
                  link
                  @click="handleView(row as AttachmentItem)"
                >
                  查看
                </el-button>
                <el-button
                  v-hasPerm="['sys:attachment:update']"
                  type="primary"
                  size="small"
                  link
                  @click="openAttachmentDialog(row as AttachmentItem)"
                >
                  重命名
                </el-button>
                <el-button
                  type="primary"
                  size="small"
                  link
                  @click="handleDownload(row as AttachmentItem)"
                >
                  下载
                </el-button>
                <el-button
                  v-hasPerm="['sys:attachment:delete']"
                  type="danger"
                  size="small"
                  link
                  @click="handleDeleteAttachment(row as AttachmentItem)"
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
    </div>

    <!-- 分类新增 / 编辑 -->
    <el-dialog
      v-model="categoryDialog.visible"
      :title="categoryDialog.title"
      width="480px"
      @close="closeCategoryDialog"
    >
      <el-form
        ref="categoryFormRef"
        :model="categoryForm"
        :rules="categoryRules"
        label-suffix=":"
        label-width="90px"
      >
        <el-form-item label="上级分类" prop="parentId">
          <el-tree-select
            v-model="categoryForm.parentId"
            :data="categoryTreeOptions"
            check-strictly
            clearable
            filterable
            placeholder="不选表示根分类"
            :render-after-expand="false"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item label="分类名称" prop="name">
          <el-input v-model="categoryForm.name" placeholder="请输入分类名称" :maxlength="50" />
        </el-form-item>
        <el-form-item label="排序" prop="sort">
          <el-input-number
            v-model="categoryForm.sort"
            :min="1"
            :max="9999"
            controls-position="right"
          />
        </el-form-item>
        <el-form-item label="状态" prop="status">
          <el-radio-group v-model="categoryForm.status">
            <el-radio :value="CommonStatus.ENABLED">启用</el-radio>
            <el-radio :value="CommonStatus.DISABLED">禁用</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="备注" prop="remark">
          <el-input
            v-model="categoryForm.remark"
            type="textarea"
            :rows="2"
            :maxlength="200"
            show-word-limit
            placeholder="请输入备注"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <div class="dialog-footer">
          <el-button type="primary" @click="handleCategorySubmit">确定</el-button>
          <el-button @click="closeCategoryDialog">取消</el-button>
        </div>
      </template>
    </el-dialog>

    <!-- 附件修改：重命名 / 调整分类 / 备注 -->
    <el-dialog
      v-model="attachmentDialog.visible"
      title="修改附件"
      width="480px"
      @close="closeAttachmentDialog"
    >
      <el-form
        ref="attachmentFormRef"
        :model="attachmentForm"
        :rules="attachmentRules"
        label-suffix=":"
        label-width="90px"
      >
        <el-form-item label="文件名" prop="originName">
          <el-input
            v-model="attachmentForm.originName"
            placeholder="请输入文件名"
            :maxlength="200"
          />
        </el-form-item>
        <el-form-item label="所属分类" prop="categoryId">
          <el-tree-select
            v-model="attachmentForm.categoryId"
            :data="categoryTreeOptions"
            check-strictly
            clearable
            filterable
            placeholder="不选表示未分类"
            :render-after-expand="false"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item label="备注" prop="remark">
          <el-input
            v-model="attachmentForm.remark"
            type="textarea"
            :rows="2"
            :maxlength="200"
            show-word-limit
            placeholder="请输入备注"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <div class="dialog-footer">
          <el-button type="primary" @click="handleAttachmentSubmit">确定</el-button>
          <el-button @click="closeAttachmentDialog">取消</el-button>
        </div>
      </template>
    </el-dialog>

    <!-- 图片预览 -->
    <el-dialog
      v-model="previewDialog.visible"
      :title="previewDialog.title"
      width="720px"
      align-center
    >
      <div class="attachment-preview">
        <el-image
          v-if="previewDialog.isImage"
          :src="previewDialog.url"
          fit="contain"
          style="max-width: 100%; max-height: 60vh"
        />
        <el-empty v-else description="该类型附件不支持在线预览，请下载后查看" />
      </div>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import {
  ElMessage,
  ElMessageBox,
  type FormInstance,
  type FormRules,
  type TreeNodeData,
  type UploadRawFile,
  type UploadRequestOptions,
} from "element-plus";
import {
  Delete,
  Document,
  Edit,
  FolderOpened,
  FullScreen,
  Plus,
  Refresh,
  Search,
  UploadFilled,
} from "@element-plus/icons-vue";

import AttachmentAPI from "@/api/system/attachment";
import type {
  AttachmentForm,
  AttachmentItem,
  AttachmentQueryParams,
  CategoryForm,
  CategoryItem,
} from "@/api/system/attachment";
import type { OptionItem } from "@/api/common";
import { CommonStatus } from "@/enums";
import { usePageTable } from "@/composables";

defineOptions({
  name: "Attachment",
  inheritAttrs: false,
});

/** 单文件大小上限（MB），与后端 upload.max_size_mb 保持一致 */
const MAX_UPLOAD_MB = 50;
/** 根分类：点击它表示查看全部附件 */
const ROOT_CATEGORY_ID = "0";

const tableWrapperRef = ref<HTMLElement | null>(null);
const { toggle: toggleFullscreen } = useFullscreen(tableWrapperRef);

const queryFormRef = ref<FormInstance>();
const categoryFormRef = ref<FormInstance>();
const attachmentFormRef = ref<FormInstance>();
const categoryTreeRef = ref();

/** 分页表格数据管理 */
const { loading, list, total, params, fetchData, handleQuery, handleResetQuery } = usePageTable<
  AttachmentItem,
  AttachmentQueryParams
>({
  initialParams: { pageNum: 1, pageSize: 10, categoryId: undefined, keywords: "" },
  request: AttachmentAPI.getPage,
});

const uploading = ref(false);
const categoryTree = ref<CategoryItem[]>([]);
const categoryFilter = ref("");
const currentCategoryId = ref<string | undefined>(undefined);
const currentCategoryName = ref("全部附件");

const categoryDialog = reactive({ visible: false, title: "" });
const attachmentDialog = reactive({ visible: false });
const previewDialog = reactive({ visible: false, title: "", url: "", isImage: false });

const categoryForm = reactive<CategoryForm>({
  id: undefined,
  parentId: undefined,
  name: "",
  sort: 100,
  status: CommonStatus.ENABLED,
  remark: "",
});

const attachmentForm = reactive<AttachmentForm>({
  id: undefined,
  originName: "",
  categoryId: undefined,
  remark: "",
});

const categoryRules: FormRules = {
  name: [{ required: true, message: "请输入分类名称", trigger: "blur" }],
};

const attachmentRules: FormRules = {
  originName: [{ required: true, message: "请输入文件名", trigger: "blur" }],
};

/** 分类树转换为 el-tree-select 需要的选项结构 */
const categoryTreeOptions = computed<OptionItem[]>(() => toOptions(categoryTree.value));

/**
 * 把分类树转换为下拉选择需要的数据结构
 */
function toOptions(items: CategoryItem[]): OptionItem[] {
  return items.map((item) => ({
    value: item.id,
    label: item.name,
    children: item.children?.length ? toOptions(item.children) : undefined,
  }));
}

/**
 * 加载附件分类树
 */
async function loadCategories(): Promise<void> {
  categoryTree.value = await AttachmentAPI.getCategoryTree();
  // 保持当前选中节点的树内高亮
  if (currentCategoryId.value) {
    categoryTreeRef.value?.setCurrentKey(currentCategoryId.value);
  }
}

/**
 * 分类树搜索过滤
 */
function filterCategory(value: string, data: TreeNodeData): boolean {
  if (!value) return true;
  return String(data.name ?? "").includes(value);
}

watch(categoryFilter, (value) => {
  categoryTreeRef.value?.filter(value);
});

/**
 * 点击某个分类：右侧展示该分类下的附件；点击根分类表示查看全部
 */
function handleCategoryClick(data: CategoryItem): void {
  if (data.parentId === ROOT_CATEGORY_ID) {
    currentCategoryId.value = undefined;
    currentCategoryName.value = "全部附件";
  } else {
    currentCategoryId.value = data.id;
    currentCategoryName.value = data.name;
  }
  params.categoryId = currentCategoryId.value;
  handleQuery();
}

/**
 * 重置搜索条件：同时清空左侧分类选中状态，避免提示与实际列表不一致
 */
function handleReset(): void {
  handleResetQuery();
  currentCategoryId.value = undefined;
  currentCategoryName.value = "全部附件";
  params.categoryId = undefined;
  categoryTreeRef.value?.setCurrentKey(undefined);
}

/**
 * 刷新列表与分类树
 */
async function handleRefresh(): Promise<void> {
  await Promise.all([loadCategories(), fetchData()]);
}

/**
 * 上传前校验文件大小
 */
function beforeUpload(file: UploadRawFile): boolean {
  if (file.size > MAX_UPLOAD_MB * 1024 * 1024) {
    ElMessage.warning(`上传附件不能大于 ${MAX_UPLOAD_MB}MB`);
    return false;
  }
  return true;
}

/**
 * 自定义上传：上传到当前选中的分类
 */
function handleUpload(options: UploadRequestOptions) {
  uploading.value = true;
  return AttachmentAPI.upload(options.file as File, currentCategoryId.value)
    .then((data) => {
      ElMessage.success("上传成功");
      return data;
    })
    .finally(() => {
      uploading.value = false;
      fetchData();
    });
}

/**
 * 打开分类新增 / 编辑弹窗
 *
 * @param data 编辑时传入的分类节点
 * @param parentId 新增子分类时传入的父分类 ID
 */
function openCategoryDialog(data?: CategoryItem, parentId?: string): void {
  categoryDialog.visible = true;
  categoryFormRef.value?.clearValidate();
  if (data) {
    categoryDialog.title = "编辑分类";
    Object.assign(categoryForm, {
      id: data.id,
      parentId: data.parentId === ROOT_CATEGORY_ID ? undefined : data.parentId,
      name: data.name,
      sort: data.sort,
      status: data.status,
      remark: data.remark ?? "",
    });
  } else {
    categoryDialog.title = parentId ? "新增子分类" : "新增分类";
    Object.assign(categoryForm, {
      id: undefined,
      parentId: parentId ?? undefined,
      name: "",
      sort: 100,
      status: CommonStatus.ENABLED,
      remark: "",
    });
  }
}

/**
 * 关闭分类弹窗
 */
function closeCategoryDialog(): void {
  categoryDialog.visible = false;
  categoryFormRef.value?.resetFields();
  categoryFormRef.value?.clearValidate();
}

/**
 * 提交分类表单
 */
async function handleCategorySubmit(): Promise<void> {
  const valid = await categoryFormRef.value?.validate().catch(() => false);
  if (!valid) return;

  const payload: CategoryForm = {
    ...categoryForm,
    parentId: categoryForm.parentId ?? ROOT_CATEGORY_ID,
  };
  if (payload.id) {
    await AttachmentAPI.updateCategory(payload.id, payload);
    ElMessage.success("修改成功");
  } else {
    await AttachmentAPI.createCategory(payload);
    ElMessage.success("新增成功");
  }
  closeCategoryDialog();
  await loadCategories();
}

/**
 * 删除分类
 */
async function handleDeleteCategory(data: CategoryItem): Promise<void> {
  await ElMessageBox.confirm(`确认删除分类「${data.name}」?`, "警告", {
    confirmButtonText: "确定",
    cancelButtonText: "取消",
    type: "warning",
  });
  await AttachmentAPI.deleteCategory(data.id);
  ElMessage.success("删除成功");
  if (currentCategoryId.value === data.id) {
    currentCategoryId.value = undefined;
    currentCategoryName.value = "全部附件";
    params.categoryId = undefined;
  }
  await Promise.all([loadCategories(), fetchData()]);
}

/**
 * 打开附件修改弹窗
 */
function openAttachmentDialog(row: AttachmentItem): void {
  attachmentDialog.visible = true;
  attachmentFormRef.value?.clearValidate();
  Object.assign(attachmentForm, {
    id: row.id,
    originName: row.originName ?? row.objectName,
    categoryId: row.categoryId && row.categoryId !== ROOT_CATEGORY_ID ? row.categoryId : undefined,
    remark: row.remark ?? "",
  });
}

/**
 * 关闭附件修改弹窗
 */
function closeAttachmentDialog(): void {
  attachmentDialog.visible = false;
  attachmentFormRef.value?.resetFields();
  attachmentFormRef.value?.clearValidate();
}

/**
 * 提交附件修改
 */
async function handleAttachmentSubmit(): Promise<void> {
  const valid = await attachmentFormRef.value?.validate().catch(() => false);
  if (!valid || !attachmentForm.id) return;

  await AttachmentAPI.update(attachmentForm.id, {
    ...attachmentForm,
    categoryId: attachmentForm.categoryId ?? ROOT_CATEGORY_ID,
  });
  ElMessage.success("修改成功");
  closeAttachmentDialog();
  await fetchData();
}

/**
 * 查看附件：图片弹窗预览，其余直接新窗口打开
 */
function handleView(row: AttachmentItem): void {
  if (!row.url) return;
  if (row.isImage) {
    previewDialog.title = row.originName ?? "附件预览";
    previewDialog.url = row.url;
    previewDialog.isImage = true;
    previewDialog.visible = true;
    return;
  }
  window.open(row.url, "_blank");
}

/**
 * 下载附件
 */
function handleDownload(row: AttachmentItem): void {
  if (!row.url) return;
  const link = document.createElement("a");
  link.href = row.url;
  link.download = row.originName ?? row.objectName ?? "附件";
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
}

/**
 * 删除附件
 */
async function handleDeleteAttachment(row: AttachmentItem): Promise<void> {
  await ElMessageBox.confirm(
    `确认删除附件「${row.originName ?? row.objectName}」?`,
    "警告",
    { confirmButtonText: "确定", cancelButtonText: "取消", type: "warning" }
  );
  await AttachmentAPI.deleteById(row.id);
  ElMessage.success("删除成功");
  await fetchData();
}

onMounted(async () => {
  await loadCategories();
  handleQuery();
});
</script>

<style scoped lang="scss">
.attachment-page {
  .category-panel {
    display: flex;
    flex-direction: column;
    height: 100%;
    gap: 8px;

    &__header {
      display: flex;
      align-items: center;
      justify-content: space-between;
    }

    &__title {
      font-size: 14px;
      font-weight: 600;
    }

    &__body {
      flex: 1;
      min-height: 0;
    }
  }

  .category-node {
    display: flex;
    align-items: center;
    justify-content: space-between;
    width: 100%;
    padding-right: 4px;

    &__label {
      display: flex;
      gap: 4px;
      align-items: center;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    &__icon {
      color: var(--el-color-warning);
    }

    // 悬停时才出现分类操作图标
    &__actions {
      display: none;
      gap: 8px;
      align-items: center;
    }

    &:hover .category-node__actions {
      display: inline-flex;
    }

    &__action {
      font-size: 14px;
      color: var(--el-color-primary);
      cursor: pointer;

      &:hover {
        color: var(--el-color-primary-light-3);
      }

      &--danger {
        color: var(--el-color-danger);

        &:hover {
          color: var(--el-color-danger-light-3);
        }
      }
    }
  }

  .category-hint {
    margin-left: 12px;
  }

  .attachment-thumb {
    width: 40px;
    height: 40px;
    border-radius: 4px;
  }

  .attachment-thumb-icon {
    font-size: 20px;
    color: var(--el-text-color-secondary);
  }

  .attachment-preview {
    display: flex;
    align-items: center;
    justify-content: center;
    min-height: 200px;
  }
}
</style>
