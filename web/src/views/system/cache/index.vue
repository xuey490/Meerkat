<!-- 缓存管理：左「缓存分组」/ 中「分组内键」/ 右「键详情」，三栏联动并支持清理 -->
<template>
  <div class="page-container cache-page">
    <!-- 左：缓存分组 -->
    <el-card class="cache-panel cache-panel--groups" shadow="never">
      <template #header>
        <div class="panel-header">
          <span class="panel-header__title">缓存分组</span>
          <div class="panel-header__extra">
            <el-tooltip content="刷新分组" placement="top">
              <el-button class="page-icon-btn" @click="refreshAll">
                <el-icon><Refresh /></el-icon>
              </el-button>
            </el-tooltip>
          </div>
        </div>
      </template>

      <div
        class="cache-status"
        :class="{ 'cache-status--error': overview.enabled && !overview.connected }"
      >
        <template v-if="overview.enabled && overview.connected">
          <span>{{ overview.addr }}</span>
          <span v-if="overview.version">v{{ overview.version }}</span>
          <span v-if="overview.usedMemory">内存 {{ overview.usedMemory }}</span>
          <span>命中率 {{ overview.hitRate }}</span>
          <span v-if="overview.keyspace.length">
            库：
            {{ overview.keyspace.map((item) => `db${item.db}(${item.keys})`).join(" ") }}
          </span>
        </template>
        <template v-else>
          {{ overview.message || "未启用 Redis，仅展示进程内缓存" }}
        </template>
      </div>

      <el-input
        v-model="groupFilter"
        class="cache-search"
        placeholder="搜索分组"
        clearable
        :prefix-icon="Search"
      />

      <el-scrollbar class="cache-panel__body">
        <el-empty v-if="filteredGroups.length === 0" description="暂无缓存分组" :image-size="60" />
        <ul v-else class="cache-group-list">
          <li
            v-for="group in filteredGroups"
            :key="group.id"
            class="cache-group"
            :class="{ 'is-active': group.id === activeGroupID }"
            @click="selectGroup(group)"
          >
            <el-icon class="cache-group__icon">
              <FolderOpened />
            </el-icon>
            <span class="cache-group__name" :title="group.name">{{ group.label }}</span>
            <span v-if="group.source === 'redis'" class="cache-group__db">db{{ group.db }}</span>
            <span class="cache-group__count">{{ group.count }}</span>
            <el-tooltip content="清理整组" placement="top">
              <el-icon
                v-hasPerm="['sys:cache:clear']"
                class="cache-group__action"
                @click.stop="handleClearGroup(group)"
              >
                <Delete />
              </el-icon>
            </el-tooltip>
          </li>
        </ul>
      </el-scrollbar>
    </el-card>

    <!-- 中：分组内缓存键 -->
    <el-card class="cache-panel cache-panel--keys" shadow="never">
      <template #header>
        <div class="panel-header">
          <span class="panel-header__title">
            {{ activeGroup ? activeGroup.label : "选择分组" }}
          </span>
          <div class="panel-header__extra">
            <el-input
              v-model="params.keywords"
              size="small"
              class="cache-key-search"
              placeholder="搜索键名"
              clearable
              :disabled="!activeGroupID"
              @keyup.enter="handleQuery"
            />
            <el-button size="small" :disabled="!activeGroupID" @click="handleQuery">
              搜索
            </el-button>
            <el-button
              v-hasPerm="['sys:cache:clear']"
              type="danger"
              plain
              size="small"
              :disabled="selectedKeys.length === 0"
              @click="handleClearKeys()"
            >
              清理所选
            </el-button>
          </div>
        </div>
      </template>

      <div class="cache-panel__body cache-panel__body--stack">
        <template v-if="activeGroupID">
          <div class="cache-table-wrapper">
            <el-table
              v-loading="loading"
              :data="list"
              height="100%"
              border
              highlight-current-row
              @selection-change="handleSelectionChange"
              @row-click="handleRowClick"
            >
              <el-table-column type="selection" width="44" align="center" />
              <el-table-column label="键名" prop="key" min-width="180" show-overflow-tooltip />
              <el-table-column label="类型" prop="type" width="90" />
              <el-table-column label="TTL" width="90" align="right">
                <template #default="{ row }">{{ ttlText(row.ttl) }}</template>
              </el-table-column>
              <el-table-column label="操作" width="80" align="center">
                <template #default="{ row }">
                  <el-button
                    v-hasPerm="['sys:cache:clear']"
                    type="danger"
                    size="small"
                    link
                    @click.stop="handleClearKeys([(row as CacheItem).key])"
                  >
                    清理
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
        </template>
        <el-empty v-else description="请选择左侧分组" />
      </div>
    </el-card>

    <!-- 右：键详情 -->
    <el-card class="cache-panel cache-panel--value" shadow="never">
      <template #header>
        <div class="panel-header">
          <span class="panel-header__title">键详情</span>
          <div class="panel-header__extra">
            <el-button v-if="detail" size="small" @click="handleCopy">复制值</el-button>
            <el-button
              v-if="detail"
              v-hasPerm="['sys:cache:clear']"
              type="danger"
              plain
              size="small"
              @click="handleClearCurrent"
            >
              清理此键
            </el-button>
          </div>
        </div>
      </template>

      <el-scrollbar class="cache-panel__body">
        <template v-if="detail">
          <el-descriptions :column="1" size="small" border>
            <el-descriptions-item label="键名">{{ detail.key }}</el-descriptions-item>
            <el-descriptions-item label="类型">{{ detail.type }}</el-descriptions-item>
            <el-descriptions-item label="TTL">{{ ttlText(detail.ttl) }}</el-descriptions-item>
            <el-descriptions-item label="大小">{{ detail.size }} B</el-descriptions-item>
          </el-descriptions>
          <div v-if="detail.truncated" class="cache-value__tip">内容过长，仅展示前 64KB</div>
          <pre class="cache-value">{{ detail.value || "(空值)" }}</pre>
        </template>
        <el-empty v-else description="请选择键查看详情" />
      </el-scrollbar>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ElMessage, ElMessageBox } from "element-plus";
import { Delete, FolderOpened, Refresh, Search } from "@element-plus/icons-vue";

import CacheAPI from "@/api/system/cache";
import type {
  CacheDetail,
  CacheGroup,
  CacheItem,
  CacheOverview,
  CacheQueryParams,
} from "@/api/system/cache";
import { usePageTable } from "@/composables";

defineOptions({
  name: "Cache",
  inheritAttrs: false,
});

const groups = ref<CacheGroup[]>([]);
const groupFilter = ref("");
const activeGroupID = ref("");
const selectedKeys = ref<string[]>([]);
const detail = ref<CacheDetail | null>(null);
const overview = ref<CacheOverview>({
  enabled: false,
  connected: false,
  addr: "",
  version: "",
  usedMemory: "",
  clients: 0,
  hitRate: "",
  totalCommands: 0,
  keyspace: [],
  memoryGroups: 0,
  message: "",
});

/** 分页表格数据管理 */
const { loading, list, total, params, fetchData, handleQuery } = usePageTable<
  CacheItem,
  CacheQueryParams
>({
  initialParams: { pageNum: 1, pageSize: 10, group: "", keywords: "" },
  request: CacheAPI.getKeys,
});

const activeGroup = computed(
  () => groups.value.find((group) => group.id === activeGroupID.value) ?? null
);

const filteredGroups = computed(() => {
  const keyword = groupFilter.value.trim().toLowerCase();
  if (!keyword) return groups.value;
  return groups.value.filter(
    (group) =>
      group.label.toLowerCase().includes(keyword) || group.name.toLowerCase().includes(keyword)
  );
});

/**
 * TTL 展示文本
 */
function ttlText(ttl: number): string {
  if (ttl === -1) return "永久";
  if (ttl === -2) return "已失效";
  return `${ttl}s`;
}

/**
 * 加载总览
 */
async function loadOverview(): Promise<void> {
  overview.value = await CacheAPI.getOverview();
}

/**
 * 加载分组列表；分组被清空后自动取消选中
 */
async function loadGroups(): Promise<void> {
  groups.value = await CacheAPI.getGroups();
  if (activeGroupID.value && !groups.value.some((group) => group.id === activeGroupID.value)) {
    activeGroupID.value = "";
    params.group = "";
    detail.value = null;
  }
}

/**
 * 刷新总览、分组与当前键列表
 */
async function refreshAll(): Promise<void> {
  await Promise.all([loadOverview(), loadGroups()]);
  if (activeGroupID.value) {
    await fetchData();
  }
}

/**
 * 选择分组：右侧展示该分组下的缓存键
 */
function selectGroup(group: CacheGroup): void {
  activeGroupID.value = group.id;
  params.group = group.id;
  params.keywords = "";
  params.pageNum = 1;
  detail.value = null;
  selectedKeys.value = [];
  fetchData();
}

/**
 * 表格勾选变化
 */
function handleSelectionChange(rows: CacheItem[]): void {
  selectedKeys.value = rows.map((row) => row.key);
}

/**
 * 点击键名查看详情
 */
async function handleRowClick(row: CacheItem): Promise<void> {
  detail.value = await CacheAPI.getValue(activeGroupID.value, row.key);
}

/**
 * 清理缓存键（不传 keys 时清理勾选项）
 */
async function handleClearKeys(keys?: string[]): Promise<void> {
  const targets = keys ?? selectedKeys.value;
  if (targets.length === 0) {
    ElMessage.warning("请选择要清理的缓存键");
    return;
  }
  await ElMessageBox.confirm(
    `确认清理 ${targets.length} 个缓存键?（${targets.slice(0, 3).join("、")}${targets.length > 3 ? " 等" : ""}）`,
    "警告",
    { confirmButtonText: "确定", cancelButtonText: "取消", type: "warning" }
  );
  const result = await CacheAPI.clearKeys(activeGroupID.value, targets);
  ElMessage.success(`已清理 ${result.deleted} 个缓存键`);
  detail.value = null;
  selectedKeys.value = [];
  await refreshAll();
}

/**
 * 清理整个分组
 */
async function handleClearGroup(group: CacheGroup): Promise<void> {
  await ElMessageBox.confirm(
    `确认清理分组「${group.label}」下的全部缓存?（当前 ${group.count} 个键）`,
    "警告",
    { confirmButtonText: "确定", cancelButtonText: "取消", type: "warning" }
  );
  const result = await CacheAPI.clearGroup(group.id);
  ElMessage.success(`已清理 ${result.deleted} 个缓存键`);
  if (group.id === activeGroupID.value) {
    detail.value = null;
  }
  await refreshAll();
}

/**
 * 清理当前查看的键
 */
async function handleClearCurrent(): Promise<void> {
  if (!detail.value) return;
  await handleClearKeys([detail.value.key]);
}

/**
 * 复制当前值
 */
async function handleCopy(): Promise<void> {
  if (!detail.value) return;
  try {
    await navigator.clipboard.writeText(detail.value.value);
    ElMessage.success("已复制到剪贴板");
  } catch {
    ElMessage.warning("浏览器不支持自动复制，请手动选择内容");
  }
}

onMounted(async () => {
  await Promise.all([loadOverview(), loadGroups()]);
});
</script>

<style scoped lang="scss">
// 注意：.page-container 本身是 flex-direction: column，这里必须显式改成 row，
// 否则三块卡片会上下堆叠。用复合选择器提高优先级，避免与全局样式发生顺序竞争。
.page-container.cache-page {
  flex-direction: row;
  align-items: stretch;
  gap: var(--page-gap);
  min-height: 560px;
  overflow: hidden;
}

.cache-panel {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;

  &--groups {
    flex: 0 0 300px;
  }

  &--keys,
  &--value {
    flex: 1 1 0;
    min-width: 0;
  }

  :deep(.el-card__body) {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
    padding: 12px;
    overflow: hidden;
  }

  .cache-panel__body {
    flex: 1;
    min-height: 0;

    // 键列表：表格占满剩余高度，分页固定在底部。
    // 必须用 grid（与 .page-content 同款）：项目自带的 <pagination> 内部是 el-scrollbar，
    // 一旦外层是 flex 列容器，它会按 height: 100% 撑满整个容器，把表格挤成 0 高，
    // 表现为「共 N 条」但列表空白。
    &--stack {
      display: grid;
      grid-template-rows: minmax(0, 1fr) auto;
    }
  }
}

.cache-table-wrapper {
  flex: 1;
  min-height: 0;
}

.panel-header {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: space-between;

  &__title {
    font-size: 14px;
    font-weight: 600;
  }

  &__extra {
    display: flex;
    gap: 8px;
    align-items: center;
  }
}

.cache-status {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);

  &--error {
    color: var(--el-color-danger);
  }
}

.cache-search {
  margin-bottom: 8px;
}

.cache-key-search {
  width: 150px;
}

.cache-group-list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.cache-group {
  display: flex;
  gap: 6px;
  align-items: center;
  padding: 8px 10px;
  font-size: 13px;
  cursor: pointer;
  border-radius: 6px;

  &:hover {
    background: var(--el-fill-color-light);

    .cache-group__action {
      display: inline-flex;
    }
  }

  &.is-active {
    color: var(--el-color-primary);
    background: var(--el-color-primary-light-9);
  }

  &__icon {
    color: var(--el-color-warning);
  }

  &__name {
    flex: 1;
    overflow: hidden;
    font-weight: 500;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__db {
    font-size: 11px;
    color: var(--el-text-color-placeholder);
  }

  &__count {
    min-width: 22px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
    text-align: right;
  }

  &__action {
    display: none;
    color: var(--el-color-danger);
  }
}

.cache-value {
  padding: 10px;
  margin: 8px 0 0;
  font-family: Consolas, Monaco, "Courier New", monospace;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
  background: var(--el-fill-color-light);
  border-radius: 6px;

  &__tip {
    margin-top: 8px;
    font-size: 12px;
    color: var(--el-color-warning);
  }
}

// ---------------------------------------------------------------------------
// 响应式：断点与项目其它页面保持一致（1200 / 992 / 768 / 520）
//   桌面宽屏：三栏并排，各占整页高
//   中小屏（<=992px）：改为纵向堆叠，各卡片固定高度、页面整体滚动
// ---------------------------------------------------------------------------
@media (width <= 1200px) {
  .cache-panel--groups {
    flex: 0 0 260px;
  }
}

@media (width <= 992px) {
  .page-container.cache-page {
    flex-direction: column;
    height: auto;
    min-height: 100%;
    overflow: visible;
  }

  .cache-panel {
    height: auto;
  }

  .cache-panel--groups,
  .cache-panel--keys,
  .cache-panel--value {
    flex: none;
    width: 100%;
  }

  // 堆叠后卡片高度不再继承页面高度，改成按内容滚动
  .cache-panel--groups .cache-panel__body {
    height: 200px;
  }

  .cache-table-wrapper {
    flex: none;
    height: 340px;
  }

  .cache-panel--value .cache-panel__body {
    min-height: 220px;
  }
}

@media (width <= 768px) {
  .page-container.cache-page {
    gap: 8px;
  }

  .panel-header {
    flex-wrap: wrap;
    row-gap: 8px;
  }

  .panel-header__extra {
    flex: 1;
    flex-wrap: wrap;
    justify-content: flex-end;
  }

  .cache-key-search {
    width: 120px;
  }

  .cache-table-wrapper {
    height: 300px;
  }
}

@media (width <= 520px) {
  .cache-key-search {
    width: 100%;
  }

  .panel-header__extra {
    justify-content: flex-start;
  }

  .cache-panel--groups .cache-panel__body {
    height: 170px;
  }

  .cache-table-wrapper {
    height: 260px;
  }
}
</style>
