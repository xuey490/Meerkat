<template>
  <div class="page-container">
    <el-card class="page-search" shadow="never">
      <el-form ref="queryFormRef" :model="params" :inline="true" label-width="auto">
        <el-form-item prop="keywords" label="关键字">
          <el-input
            v-model="params.keywords"
            placeholder="用户名/IP"
            clearable
            @keyup.enter="handleQuery"
          />
        </el-form-item>

        <el-form-item prop="status" label="状态">
          <el-select v-model="params.status" placeholder="全部" clearable style="width: 120px">
            <el-option label="成功" :value="LOGIN_STATUS_SUCCESS" />
            <el-option label="失败" :value="LOGIN_STATUS_FAILED" />
          </el-select>
        </el-form-item>

        <el-form-item prop="createTime" label="登录时间">
          <el-date-picker
            v-model="params.createTime"
            :editable="false"
            type="daterange"
            range-separator="~"
            start-placeholder="开始时间"
            end-placeholder="截止时间"
            value-format="YYYY-MM-DD"
            style="width: 260px"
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
          <el-button
            v-hasPerm="['sys:login-log:delete']"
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
          v-loading="loading"
          class="page-table"
          :data="list"
          height="100%"
          highlight-current-row
          border
          @selection-change="handleSelectionChange"
        >
          <el-table-column type="selection" width="50" align="center" />
          <el-table-column label="用户名" prop="username" width="140" />
          <el-table-column label="状态" prop="status" width="90" align="center">
            <template #default="{ row }">
              <el-tag
                :type="row.status === LOGIN_STATUS_SUCCESS ? 'success' : 'danger'"
                size="small"
              >
                {{ row.status === LOGIN_STATUS_SUCCESS ? "成功" : "失败" }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="提示消息" prop="message" min-width="120" show-overflow-tooltip />
          <el-table-column label="IP地址" prop="ip" width="140" />
          <el-table-column label="IP归属地" prop="ipLocation" width="120" />
          <el-table-column label="操作系统" prop="os" width="120" />
          <el-table-column label="浏览器" prop="browser" width="140" />
          <el-table-column label="登录时间" prop="loginTime" width="180" />
          <el-table-column label="操作" width="80" align="center" fixed="right">
            <template #default="{ row }">
              <el-button type="primary" link size="small" @click="openDetail(row as LoginLogItem)">
                详情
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

    <el-dialog v-model="detailVisible" title="登录日志详情" width="600px">
      <el-descriptions :column="1" border>
        <el-descriptions-item label="用户名">{{ detailData.username }}</el-descriptions-item>
        <el-descriptions-item label="状态">
          <el-tag
            :type="detailData.status === LOGIN_STATUS_SUCCESS ? 'success' : 'danger'"
            size="small"
          >
            {{ detailData.status === LOGIN_STATUS_SUCCESS ? "成功" : "失败" }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="提示消息">{{ detailData.message }}</el-descriptions-item>
        <el-descriptions-item label="IP地址">{{ detailData.ip }}</el-descriptions-item>
        <el-descriptions-item label="IP归属地">{{ detailData.ipLocation }}</el-descriptions-item>
        <el-descriptions-item label="操作系统">{{ detailData.os }}</el-descriptions-item>
        <el-descriptions-item label="浏览器">{{ detailData.browser }}</el-descriptions-item>
        <el-descriptions-item label="登录时间">{{ detailData.loginTime }}</el-descriptions-item>
      </el-descriptions>
      <template #footer>
        <div class="dialog-footer">
          <el-button @click="detailVisible = false">关闭</el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ElMessage, ElMessageBox, type FormInstance } from "element-plus";
import { Refresh, FullScreen } from "@element-plus/icons-vue";

import LoginLogAPI from "@/api/system/login-log";
import type { LoginLogItem, LoginLogQueryParams } from "@/api/system/login-log";
import { usePageTable } from "@/composables";

defineOptions({
  name: "LoginLog",
  inheritAttrs: false,
});

/** 登录状态（1 成功 2 失败），与后端 sa_system_login_log.status 一致 */
const LOGIN_STATUS_SUCCESS = 1;
const LOGIN_STATUS_FAILED = 2;

const tableWrapperRef = ref<HTMLElement | null>(null);
const { toggle: toggleFullscreen } = useFullscreen(tableWrapperRef);

const queryFormRef = ref<FormInstance>();

/** 分页表格数据管理 */
const { loading, list, total, params, fetchData, handleQuery, handleResetQuery } = usePageTable<
  LoginLogItem,
  LoginLogQueryParams
>({
  initialParams: {
    pageNum: 1,
    pageSize: 10,
    keywords: "",
    status: undefined,
    createTime: undefined,
  },
  request: LoginLogAPI.getPage,
  onBeforeReset: () => queryFormRef.value?.resetFields(),
});

const detailVisible = ref(false);
const detailData = ref<LoginLogItem>({} as LoginLogItem);
const selectedIds = ref<string[]>([]);

/**
 * 表格勾选变化
 */
function handleSelectionChange(selection: LoginLogItem[]): void {
  selectedIds.value = selection.map((item) => String(item.id));
}

/**
 * 打开登录日志详情
 */
function openDetail(row: LoginLogItem): void {
  detailData.value = row;
  detailVisible.value = true;
}

/**
 * 删除登录日志（未传 ID 时删除勾选项）
 */
async function handleDelete(id?: string): Promise<void> {
  const ids = id ?? selectedIds.value.join(",");
  if (!ids) {
    ElMessage.warning("请选择要删除的登录日志");
    return;
  }
  await ElMessageBox.confirm("确认删除选中的登录日志?", "警告", {
    confirmButtonText: "确定",
    cancelButtonText: "取消",
    type: "warning",
  });
  loading.value = true;
  try {
    await LoginLogAPI.deleteByIds(ids);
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
