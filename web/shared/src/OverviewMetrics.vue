<script setup lang="ts">
import { computed } from 'vue'
import {
  IconApps,
  IconBarChart,
  IconCheckCircle,
  IconClockCircle,
  IconCode,
  IconExclamationCircle,
  IconSafe,
} from '@arco-design/web-vue/es/icon'
import { locale } from './locale'
import type { Metric } from './overview'

defineProps<{ items: Metric[] }>()
const zh = computed(() => locale.value === 'zh-CN')
const icons = {
  volume: IconBarChart,
  rate: IconCheckCircle,
  latency: IconClockCircle,
  errors: IconExclamationCircle,
  apps: IconApps,
  apis: IconCode,
}
function change({ current, previous, points }: Metric) {
  if (current == null || previous == null || (!points && !previous)) return ''
  const delta = points ? current - previous : ((current - previous) / previous) * 100
  return (
    delta.toLocaleString(locale.value, { maximumFractionDigits: 2, signDisplay: 'exceptZero' }) +
    (points ? (zh.value ? ' 个百分点' : ' pp') : '%')
  )
}
</script>
<template>
  <dl class="metrics">
    <div
      v-for="item in items"
      :key="item.kind"
      :class="[item.kind, { danger: item.kind === 'errors' && item.current }]"
    >
      <dt>
        {{ item.label }}
        <span
          class="symbol"
          aria-hidden="true"
          ><component
            :is="item.kind === 'errors' && item.current === 0 ? IconSafe : icons[item.kind]"
        /></span>
      </dt>
      <dd>{{ item.value.toLocaleString(locale) }}</dd>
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
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: var(--overview-gap);
  font-variant-numeric: tabular-nums;
}
.metrics > div {
  --accent: var(--primary-6);
  container: metric / inline-size;
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
  padding: var(--overview-padding);
  border-radius: var(--overview-radius);
  background:
    linear-gradient(110deg, transparent 48%, rgba(var(--accent), 0.07)), var(--color-bg-2);
}
.metrics .rate {
  --accent: var(--cyan-6);
}
.metrics :is(.latency, .apps) {
  --accent: var(--purple-6);
}
.metrics .apis {
  --accent: var(--orange-6);
}
.metrics .errors {
  --accent: var(--green-6);
}
.metrics .danger {
  --accent: var(--red-6);
}
dt {
  color: var(--color-text-2);
  line-height: 22px;
}
.symbol {
  position: absolute;
  top: 50%;
  right: 20px;
  transform: translateY(-50%);
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  border-radius: 50%;
  font-size: 20px;
  color: rgb(var(--accent));
  background: rgba(var(--accent), 0.12);
  box-shadow: 0 0 0 7px rgba(var(--accent), 0.05);
}
dt,
dd {
  padding-right: 64px;
  overflow-wrap: anywhere;
}
dd {
  margin: 0;
  color: var(--color-text-1);
  font-size: 28px;
  line-height: 36px;
}
.danger dd:not(.delta) {
  color: var(--error-text);
}
dd:first-of-type {
  font-weight: 500;
}
.delta {
  font-size: 12px;
  line-height: 20px;
  color: var(--color-neutral-7);
}
.delta span {
  color: var(--color-text-2);
}
@container overview (max-width:719px) {
  .metrics {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@container metric (max-width:195px) {
  dt,
  dd {
    padding-right: 0;
  }
  dt {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .symbol {
    position: static;
    transform: none;
    order: -1;
    width: auto;
    height: auto;
    font-size: 14px;
    box-shadow: none;
    background: none;
  }
}
@container metric (max-width:120px) {
  .symbol {
    display: none;
  }
}
</style>
