<template>
  <div ref="editorRef" class="code-editor" />
</template>

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount, watch } from "vue";
import { EditorView, keymap, lineNumbers, highlightActiveLineGutter } from "@codemirror/view";
import { EditorState, type Extension } from "@codemirror/state";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { oneDark } from "@codemirror/theme-one-dark";
import { syntaxHighlighting, defaultHighlightStyle, bracketMatching } from "@codemirror/language";
import { searchKeymap, highlightSelectionMatches } from "@codemirror/search";
import { javascript } from "@codemirror/lang-javascript";
import { json } from "@codemirror/lang-json";
import { yaml } from "@codemirror/lang-yaml";
import { python } from "@codemirror/lang-python";
import { go } from "@codemirror/lang-go";
import { sql } from "@codemirror/lang-sql";
import { xml } from "@codemirror/lang-xml";

const props = defineProps<{
  modelValue: string;
  language?: string;
  readonly?: boolean;
}>();

const emit = defineEmits<{
  (_e: "update:modelValue", _val: string): void;
}>();

const editorRef = ref<HTMLElement>();
let view: EditorView | undefined;

function getLanguageExtension(lang?: string): Extension {
  switch (lang) {
    case "javascript":
    case "js":
    case "typescript":
    case "ts":
      return javascript();
    case "json":
      return json();
    case "yaml":
    case "yml":
      return yaml();
    case "python":
    case "py":
      return python();
    case "go":
    case "golang":
      return go();
    case "sql":
      return sql();
    case "xml":
    case "html":
      return xml();
    default:
      return [];
  }
}

function createExtensions(): Extension[] {
  return [
    lineNumbers(),
    highlightActiveLineGutter(),
    history(),
    bracketMatching(),
    highlightSelectionMatches(),
    syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
    oneDark,
    keymap.of([...defaultKeymap, ...historyKeymap, ...searchKeymap]),
    getLanguageExtension(props.language),
    EditorView.updateListener.of((update) => {
      if (update.docChanged) {
        emit("update:modelValue", update.state.doc.toString());
      }
    }),
    EditorView.theme({
      "&.cm-editor": { height: "100%" },
      ".cm-scroller": { overflow: "auto" },
    }),
    EditorState.readOnly.of(props.readonly ?? false),
  ];
}

onMounted(() => {
  if (!editorRef.value) return;
  view = new EditorView({
    state: EditorState.create({
      doc: props.modelValue,
      extensions: createExtensions(),
    }),
    parent: editorRef.value,
  });
});

watch(
  () => props.modelValue,
  (val) => {
    if (!view) return;
    const current = view.state.doc.toString();
    if (val !== current) {
      view.dispatch({
        changes: { from: 0, to: current.length, insert: val },
      });
    }
  }
);

watch(
  () => props.language,
  () => {
    if (!view) return;
    view.dispatch({
      effects: StateEffect.reconfigure.of(createExtensions()),
    });
  }
);

onBeforeUnmount(() => {
  view?.destroy();
});
</script>

<script lang="ts">
import { StateEffect } from "@codemirror/state";
</script>

<style scoped>
.code-editor {
  height: 100%;
  min-height: 200px;
  overflow: hidden;
  border-radius: 4px;
  font-family: "JetBrains Mono", "Fira Code", Consolas, Monaco, monospace;
  font-size: 13px;
}
</style>
