<template>
  <el-drawer
    :model-value="modelValue"
    :title="title"
    :size="size"
    append-to-body
    @update:model-value="handleVisibleChange"
  >
    <div class="flex-x-between">
      <el-input v-model="keywords" clearable class="w-[150px]" placeholder="菜单权限名称">
        <template #prefix>
          <Search />
        </template>
      </el-input>

      <div class="flex-center ml-5">
        <el-button type="primary" size="small" plain @click="toggleExpand">
          <template #icon>
            <Switch />
          </template>
          {{ isExpanded ? "收缩" : "展开" }}
        </el-button>
        <el-checkbox v-model="parentChildLinked" class="ml-5">父子联动</el-checkbox>
        <el-tooltip placement="bottom">
          <template #content>
            如果只需勾选菜单权限，不需要勾选子菜单或者按钮权限，请关闭父子联动
          </template>
          <el-icon class="ml-1 color-[--el-color-primary] inline-block cursor-pointer">
            <QuestionFilled />
          </el-icon>
        </el-tooltip>
      </div>
    </div>

    <el-tree
      ref="treeRef"
      v-loading="loading"
      node-key="value"
      show-checkbox
      :data="menuOptions"
      :filter-node-method="handleFilter"
      :default-expand-all="true"
      :check-strictly="!parentChildLinked"
      class="mt-5"
    >
      <template #default="{ data }">
        {{ data.label }}
      </template>
    </el-tree>

    <template #footer>
      <div class="dialog-footer">
        <el-button type="primary" :loading="submitting" @click="handleSubmit">确定</el-button>
        <el-button @click="handleVisibleChange(false)">取消</el-button>
      </div>
    </template>
  </el-drawer>
</template>

<script setup lang="ts">
import { Search, Switch, QuestionFilled } from "@element-plus/icons-vue";
import type { TreeInstance, TreeNodeData } from "element-plus";

import type { OptionItem } from "@/api/common";

defineOptions({
  name: "MenuPermissionDialog",
  inheritAttrs: false,
});

const props = withDefaults(
  defineProps<{
    /** 是否显示（配合 v-model 使用） */
    modelValue: boolean;
    /** 抽屉标题 */
    title?: string;
    /** 抽屉宽度 */
    size?: string;
    /** 菜单树数据（value/label/children） */
    menuOptions: OptionItem[];
    /** 已授权的菜单 ID（用于回显） */
    checkedIds?: (string | number)[];
    /** 菜单树加载中 */
    loading?: boolean;
    /** 提交中（由父组件控制，避免重复提交） */
    submitting?: boolean;
  }>(),
  {
    title: "菜单设置",
    size: "600px",
    checkedIds: () => [],
    loading: false,
    submitting: false,
  }
);

const emit = defineEmits<{
  (e: "update:modelValue", value: boolean): void;
  (e: "submit", ids: number[]): void;
}>();

/** 树实例 */
const treeRef = ref<TreeInstance>();
/** 关键字过滤 */
const keywords = ref("");
/** 是否已展开全部节点 */
const isExpanded = ref(true);
/** 父子联动（关闭后 check-strictly 生效，可单独勾选子节点） */
const parentChildLinked = ref(true);

interface ToggleableTreeNode {
  expand: () => void;
  collapse: () => void;
}

/**
 * 关闭抽屉（同步 v-model）
 *
 * @param value 目标显示状态
 */
function handleVisibleChange(value: boolean): void {
  emit("update:modelValue", value);
}

/**
 * 回显已授权菜单。
 *
 * setChecked 的第三个参数固定为 false：回显时不做父子联动，
 * 否则勾选一个子节点会顺带把其父节点及兄弟节点全部选中。
 */
async function applyCheckedIds(): Promise<void> {
  await nextTick();
  const tree = treeRef.value;
  if (!tree) return;
  tree.setCheckedKeys([], false);
  props.checkedIds.forEach((id) => {
    tree.setChecked(id, true, false);
  });
}

/**
 * 提交勾选结果。
 *
 * 第二个参数为 true 表示**包含半选（halfChecked）的父节点**：
 * 侧边栏按「目录 → 菜单 → 按钮」渲染，父级链路必须一起入库，
 * 否则只勾按钮时整条菜单都不会出现在侧边栏。
 */
function handleSubmit(): void {
  const ids = (treeRef.value?.getCheckedNodes(false, true) ?? [])
    .map((node: TreeNodeData) => Number(node.value))
    .filter((value: number) => !Number.isNaN(value));
  emit("submit", ids);
}

/** 展开或收起全部节点 */
function toggleExpand(): void {
  isExpanded.value = !isExpanded.value;
  if (!treeRef.value) return;

  Object.values(treeRef.value.store.nodesMap).forEach((node) => {
    const treeNode = node as ToggleableTreeNode;
    if (isExpanded.value) {
      treeNode.expand();
    } else {
      treeNode.collapse();
    }
  });
}

/**
 * 树节点过滤
 *
 * @param value 输入的关键字
 * @param data 当前节点数据
 */
function handleFilter(value: string, data: TreeNodeData): boolean {
  if (!value) return true;
  return String(data.label ?? "").includes(value);
}

// 每次打开抽屉都重新回显，避免残留上一次的勾选状态。
watch(
  () => props.modelValue,
  (visible) => {
    if (!visible) return;
    keywords.value = "";
    isExpanded.value = true;
    applyCheckedIds();
  }
);

// 父组件异步取回数据后（菜单树或已选 ID）再次回显。
watch(
  () => [props.menuOptions, props.checkedIds],
  () => {
    if (props.modelValue) {
      applyCheckedIds();
    }
  }
);

watch(keywords, (value) => {
  treeRef.value?.filter(value);
});
</script>
