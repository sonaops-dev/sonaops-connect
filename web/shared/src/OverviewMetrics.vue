<script setup lang="ts">
import { computed } from 'vue'
import { locale } from './locale'
import type { Metric } from './overview'
defineProps<{ items: Metric[] }>()
const zh = computed(() => locale.value === 'zh-CN')
function change({ current, previous, points }: Metric) {
  if (current == null || previous == null || (!points && !previous)) return ''
  const delta = points ? current - previous : ((current - previous) / previous) * 100
  return (
    delta.toLocaleString(locale.value, { maximumFractionDigits: 2, signDisplay: 'exceptZero' }) +
    (points ? (zh ? ' 个百分点' : ' pp') : '%')
  )
}
</script>
<template>
  <dl class="metrics">
    <div
      v-for="item in items"
      :key="item.label"
    >
      <dt>{{ item.label }}</dt>
      <dd :class="{ danger: item.kind === 'errors' && item.current }">
        {{ item.value.toLocaleString(locale) }}
      </dd>
      <dd
        v-if="change(item)"
        class="delta"
      >
        {{ zh ? '较上期' : 'vs previous' }} <span>{{ change(item) }}</span>
      </dd>
    </div>
  </dl>
</template>
<style scoped>
.metrics {
  margin: 0;
  border-radius: var(--overview-radius);
  background: var(--color-bg-2);
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  padding: var(--overview-padding) 0;
  row-gap: 8px;
  font-variant-numeric: tabular-nums;
}
.metrics > div {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  align-content: start;
  column-gap: 8px;
  padding: 0 var(--overview-padding);
  min-width: 0;
  border-inline-start: 1px solid var(--color-border-2);
}
.metrics > div:first-child {
  border: 0;
}
dt {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  color: var(--color-text-2);
  line-height: 22px;
}
dd {
  margin: 4px 0 0;
  color: var(--color-text-1);
  font-size: 28px;
  line-height: 36px;
  overflow-wrap: anywhere;
}
.danger {
  color: rgb(var(--red-6));
}
dd:first-of-type {
  font-weight: 500;
}
.delta {
  font-size: 12px;
  line-height: 20px;
  font-weight: 400;
  color: var(--color-neutral-7);
}
.delta span {
  color: var(--color-text-2);
}
@container overview (max-width:959px) {
  .metrics {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .metrics > div:nth-child(odd) {
    border: 0;
  }
}
</style>
