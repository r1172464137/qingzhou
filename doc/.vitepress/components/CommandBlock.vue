<script setup lang="ts">
import { onUnmounted, ref } from "vue";

const props = defineProps<{ command: string }>();
const output = ref<HTMLPreElement>();
const result = ref("");
let reset: number;
onUnmounted(() => clearTimeout(reset));

async function copy() {
  clearTimeout(reset);
  try {
    await navigator.clipboard.writeText(props.command);
    result.value = "已复制";
    reset = window.setTimeout(() => { result.value = ""; }, 1800);
  } catch {
    const range = document.createRange();
    range.selectNodeContents(output.value!);
    const selection = window.getSelection()!;
    selection.removeAllRanges();
    selection.addRange(range);
    result.value = "命令已选中，请手动复制";
  }
}
</script>

<template>
  <div class="command">
    <pre ref="output">{{ command }}</pre>
    <button type="button" aria-label="复制命令" title="复制命令" @click="copy">
      <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor"
           stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">
        <path v-if="result === '已复制'" d="m5 12 4 4L19 6" />
        <g v-else>
          <rect x="8" y="8" width="13" height="13" rx="2.5" />
          <path d="M15 5V4a1 1 0 0 0-1-1H5a2 2 0 0 0-2 2v9a1 1 0 0 0 1 1h1" />
        </g>
      </svg>
    </button>
    <span role="status">{{ result }}</span>
  </div>
</template>

<style scoped>
.command {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 0 12px;
  align-items: start;
  margin: 16px 0;
  padding: 7px 7px 7px 16px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 12px;
  background: var(--vp-c-bg-soft);
}
pre {
  margin: 0;
  padding: 10px 0;
  font: 13px/1.8 var(--vp-font-family-mono);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
button {
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  border-radius: 8px;
  color: var(--vp-c-brand-1);
}
button:hover { background: var(--vp-c-brand-soft); }
span {
  grid-column: 1 / -1;
  color: var(--vp-c-brand-1);
  font-size: 13px;
}
span:empty { display: none; }
</style>
