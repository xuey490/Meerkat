<!-- 在线用户：登录会话列表，支持按登录地址 / 用户账号检索与强制下线 -->
<template>
  <div class="page-container">
    <el-card class="page-search" shadow="never">
      <el-form ref="queryFormRef" :model="params" :inline="true" label-width="auto">
        <el-form-item label="登录地址" prop="ip">
          <el-input
            v-model="params.ip"
            placeholder="请输入登录地址"
            clearable
            style="width: 220px"
            @keyup.enter="handleQuery"
          />
        </el-form-item>
        <el-form-item label="用户账号" prop="username">
          <el-input
            v-model="params.username"
            placeholder="请输入用户账号"
            clearable
            style="width: 220px"
            @keyup.enter="handleQuery"
          />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" @click="handleQuery">查询</el-button>
          <el-button @click="handleReset">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card ref="tableWrapperRef" class="page-content" shadow="never">
      <div class="page-toolbar">
        <div class="page-toolbar__left">
          <el-tag type="success" effect="plain">
            当前在线 {{ overview.total }} 个会话 / {{ overview.userTotal }} 个用户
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
        <el-table v-loading="loading" class="page-table" :data="list" height="100%" border>
          <el-table-column type="index" label="序号" width="70" align="center" />
          <el-table-column label="会话编号" prop="id" min-width="240" show-overflow-tooltip />
          <el-table-column label="登录账号" prop="username" min-width="120" />
          <el-table-column label="所属部门" prop="deptName" min-width="120">
            <template #default="{ row }">{{ row.deptName || "-" }}</template>
          </el-table-column>
          <el-table-column label="主机" prop="ip" min-width="140" />
          <el-table-column label="登录地点" prop="ipLocation" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">{{ row.ipLocation || "-" }}</template>
          </el-table-column>
          <el-table-column label="操作系统" prop="os" min-width="120" />
          <el-table-column label="浏览器" prop="browser" min-width="140" />
          <el-table-column label="登录时间" prop="loginTime" width="170" />
          <el-table-column fixed="right" label="操作" width="90" align="center">
            <template #default="{ row }">
              <el-tooltip content="强制下线" placement="top">
                <el-button
                  v-hasPerm="['sys:online:kick']"
                  type="danger"
                  size="small"
                  link
                  @click="handleKick(row as OnlineUserItem)"
                >
                  <el-icon><SwitchButton /></el-icon>
                </el-button>
              </el-tooltip>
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
</template>

<script setup lang="ts">
import { ElMessage, ElMessageBox, type FormInstance } from "element-plus";
import { FullScreen, Refresh, SwitchButton } from "@element-plus/icons-vue";

import OnlineUserAPI from "@/api/system/online-user";
import type {
  OnlineOverview,
  OnlineUserItem,
  OnlineUserQueryParams,
} from "@/api/system/online-user";
import { usePageTable } from "@/composables";

defineOptions({
  name: "Online",
  inheritAttrs: false,
});

const tableWrapperRef = ref<HTMLElement | null>(null);
const { toggle: toggleFullscreen } = useFullscreen(tableWrapperRef);

const queryFormRef = ref<FormInstance>();

/** 分页表格数据管理 */
const { loading, list, total, params, fetchData, handleQuery, handleResetQuery } = usePageTable<
  OnlineUserItem,
  OnlineUserQueryParams
>({
  initialParams: { pageNum: 1, pageSize: 10, keywords: "", username: "", ip: "" },
  request: OnlineUserAPI.getPage,
  onBeforeReset: () => queryFormRef.value?.resetFields(),
});

const overview = ref<OnlineOverview>({ total: 0, userTotal: 0 });

/**
 * 加载在线概览
 */
async function loadOverview(): Promise<void> {
  overview.value = await OnlineUserAPI.getOverview();
}

/**
 * 刷新列表与概览
 */
async function handleRefresh(): Promise<void> {
  await Promise.all([loadOverview(), fetchData()]);
}

/**
 * 重置查询条件（同时清空表格筛选）
 */
function handleReset(): void {
  handleResetQuery();
  handleRefresh();
}

/**
 * 强制下线
 *
 * @param row 当前会话行
 */
async function handleKick(row: OnlineUserItem): Promise<void> {
  await ElMessageBox.confirm(
    `确认强制「${row.username || row.id}」下线? 该会话的访问令牌将立即失效。`,
    "警告",
    { confirmButtonText: "确定", cancelButtonText: "取消", type: "warning" }
  );
  await OnlineUserAPI.kick(row.id);
  ElMessage.success("已强制下线");
  await handleRefresh();
}

onMounted(async () => {
  await Promise.all([loadOverview(), handleQuery()]);
});
</script>
