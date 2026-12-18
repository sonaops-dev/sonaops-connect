<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button, Checkbox } from '@arco-design/web-vue'
import { locale } from '../../../shared/src/locale'
const props = defineProps<{ left: string; right: string; from: string; to: string }>()
const changedOnly = ref(false)
const expanded = ref(false)
const columns = computed(() => {
  const left = props.left.split('\n')
  const right = props.right.split('\n')
  // Bound both the LCS table and the number of rendered elements for large payloads.
  if (left.length + right.length > 1200) {
    return [
      { label: props.from, lines: [{ text: props.left, changed: false }] },
      { label: props.to, lines: [{ text: props.right, changed: false }] },
    ]
  }
  const common = Array.from({ length: left.length + 1 }, () => new Uint16Array(right.length + 1))
  for (let i = left.length - 1; i >= 0; i--) {
    for (let j = right.length - 1; j >= 0; j--) {
      common[i][j] =
        left[i] === right[j]
          ? 1 + common[i + 1][j + 1]
          : Math.max(common[i + 1][j], common[i][j + 1])
    }
  }
  const before = left.map((text) => ({ text, changed: true }))
  const after = right.map((text) => ({ text, changed: true }))
  let i = 0,
    j = 0
  while (i < left.length && j < right.length) {
    if (left[i] === right[j]) {
      before[i++].changed = false
      after[j++].changed = false
    } else if (common[i + 1][j] >= common[i][j + 1]) i++
    else j++
  }
  return [
    { label: props.from, lines: before },
    { label: props.to, lines: after },
  ]
})
const hasChanges = computed(() => columns.value.some((c) => c.lines.some((l) => l.changed)))

const filtered = computed(() =>
  columns.value.map((col) => ({
    label: col.label,
    lines: col.lines.filter((line) => !changedOnly.value || !hasChanges.value || line.changed),
  })),
)
const long = computed(() =>
  filtered.value.some(
    (col) => col.lines.length > 12 || col.lines.some((line) => line.text.length > 400),
  ),
)
const visible = computed(() =>
  expanded.value
    ? filtered.value
    : filtered.value.map((col) => ({
        label: col.label,
        lines: col.lines.slice(0, 12).map((line) => ({
          ...line,
          text: line.text.length > 400 ? line.text.slice(0, 400) + '…' : line.text,
        })),
      })),
)
</script>
<template>
  <div class="comparison">
    <Checkbox
      v-if="hasChanges"
      v-model="changedOnly"
      >{{ locale === 'zh-CN' ? '只看差异行' : 'Show changed lines only' }}</Checkbox
    >
    <div class="sides">
      <section
        v-for="(col, index) in visible"
        :key="index"
      >
        <header>{{ col.label }}</header>
        <div
          class="http-lines"
          :aria-label="col.label"
        >
          <span
            v-for="(line, i) in col.lines"
            :key="i"
            :class="{ changed: line.changed }"
            >{{ (line.changed ? (index ? '+ ' : '− ') : '  ') + line.text }}</span
          >
        </div>
      </section>
    </div>
    <Button
      v-if="long"
      size="small"
      type="text"
      :aria-expanded="expanded"
      @click="expanded = !expanded"
      >{{
        locale === 'zh-CN'
          ? expanded
            ? '收起全文'
            : '展开全文'
          : expanded
            ? 'Collapse'
            : 'Show full text'
      }}</Button
    >
  </div>
</template>
<style scoped>
.comparison {
  min-width: 0;
  display: grid;
  gap: 8px;
}
.sides {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 300px), 1fr));
  gap: 12px;
}
section {
  min-width: 0;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: var(--border-radius-small);
}
header {
  padding: 8px 12px;
  font-size: 14px;
  font-weight: 500;
  background: var(--color-bg-2);
  border-bottom: 1px solid var(--color-border-2);
}
.http-lines {
  margin: 0;
  padding: 10px 0;
  overflow: visible;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  font:
    13px/21px ui-monospace,
    monospace;
  color: var(--color-text-1);
}
span {
  display: block;
  padding: 0 10px;
}
.changed {
  background: var(--color-warning-light-1);
}
section + section .changed {
  background: var(--color-primary-light-1);
}
.arco-btn {
  justify-self: start;
}
</style>
