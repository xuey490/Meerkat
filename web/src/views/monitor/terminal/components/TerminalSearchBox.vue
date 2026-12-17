<template>
  <div v-if="visible" class="terminal-search-box">
    <el-input
      ref="inputRef"
      v-model="keyword"
      size="small"
      placeholder="搜索..."
      class="search-input"
      @keyup.enter="findNext"
      @keyup.escape="close"
    />
    <span class="match-count">{{ matchText }}</span>
    <el-button size="small" link :icon="ArrowUp" title="上一个" @click="findPrevious" />
    <el-button size="small" link :icon="ArrowDown" title="下一个" @click="findNext" />
    <el-button size="small" link :icon="Close" title="关闭 (Esc)" @click="close" />
  </div>
</template>

<script setup lang="ts">
import { ref, watch, nextTick, computed } from "vue";
import { ArrowUp, ArrowDown, Close } from "@element-plus/icons-vue";
import type { SearchAddon } from "@xterm/addon-search";

const props = defineProps<{
  visible: boolean;
  searchAddon: SearchAddon | undefined;
}>();

const emit = defineEmits<{ close: [] }>();

const keyword = ref("");
const inputRef = ref<HTMLInputElement>();
const matchCount = ref(0);
const resultIndex = ref(0);

const matchText = computed(() => {
  if (!keyword.value) return "";
  if (matchCount.value === 0) return "0/0";
  return `${resultIndex.value + 1}/${matchCount.value}`;
});

function findNext() {
  if (!props.searchAddon || !keyword.value) return;
  props.searchAddon.findNext(keyword.value, { incremental: false });
}

function findPrevious() {
  if (!props.searchAddon || !keyword.value) return;
  props.searchAddon.findPrevious(keyword.value, { incremental: false });
}

function close() {
  keyword.value = "";
  props.searchAddon?.clearDecorations();
  emit("close");
}

watch(
  () => keyword.value,
  (val) => {
    if (!props.searchAddon) return;
    if (val) {
      props.searchAddon.findNext(val, { incremental: true });
    } else {
      props.searchAddon.clearDecorations();
      matchCount.value = 0;
      resultIndex.value = 0;
    }
  }
);

watch(
  () => props.visible,
  (val) => {
    if (val) {
      nextTick(() => {
        inputRef.value?.focus();
      });
    } else {
      keyword.value = "";
      props.searchAddon?.clearDecorations();
    }
  }
);
</script>

<style scoped>
.terminal-search-box {
  position: absolute;
  top: 8px;
  right: 8px;
  z-index: 10;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  background: #1e1e1e;
  border: 1px solid #444;
  border-radius: 6px;
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.4);
}
.search-input {
  width: 180px;
}
.match-count {
  font-size: 12px;
  color: #aaa;
  min-width: 36px;
  text-align: center;
  font-family: Consolas, monospace;
}
</style>
