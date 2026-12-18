<script setup lang="ts">
import { computed } from 'vue'
import {
  IconBarChart,
  IconCheckCircle,
  IconClockCircle,
  IconExclamationCircle,
  IconApps,
  IconCode,
} from '@arco-design/web-vue/es/icon'
import { locale } from './locale'
import type { Metric } from './overview'
const icons = {
  volume: IconBarChart,
  rate: IconCheckCircle,
  latency: IconClockCircle,
  errors: IconExclamationCircle,
  apps: IconApps,
  apis: IconCode,
}
defineProps<{ items: Metric[] }>()
const zh = computed(() => locale.value === 'zh-CN')
function change({ current, previous, points }: Metric) {
  if (current == null || previous == null || (!points && !previous)) return '—'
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
      v-for="(item, index) in items"
      :key="item.label"
    >
      <dt>
        <span
          :class="[item.kind, { warning: item.kind === 'errors' && item.current }]"
          aria-hidden="true"
          ><component :is="icons[item.kind]" /></span
        >{{ item.label }}
      </dt>
      <dd>
        <slot
          name="value"
          :item="item"
          :index="index"
          >{{ item.value.toLocaleString(locale) }}</slot
        >
      </dd>
      <dd
        v-if="item.previous !== undefined"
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
  padding: 20px 0;
  row-gap: 18px;
  font-variant-numeric: tabular-nums;
}
.metrics > div {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  align-content: start;
  column-gap: 14px;
  padding: 0 20px;
  min-width: 0;
  border-inline-start: 1px solid var(--color-border-2);
}
.metrics > div:first-child {
  border: 0;
}
dt span {
  color: rgb(var(--primary-6));
  background: var(--color-primary-light-1);
  border-radius: 6px;
  display: grid;
  place-items: center;
  font-size: 16px;
  width: 28px;
  height: 28px;
}
dt .rate {
  color: rgb(var(--green-6));
  background: var(--color-success-light-1);
}
dt .latency,
dt .apis {
  color: rgb(var(--purple-6));
  background: rgb(var(--purple-1));
}
dt .errors {
  color: var(--color-text-2);
  background: var(--color-fill-2);
}
dt .warning {
  color: rgb(var(--red-6));
  background: var(--color-danger-light-1);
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
  font-size: 28px;
  line-height: 36px;
  font-weight: 500;
  overflow-wrap: anywhere;
}
.delta {
  font-size: 12px;
  line-height: 20px;
  font-weight: 400;
  color: var(--color-text-3);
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
@container overview (max-width:480px) {
  .metrics > div {
    padding: 0 12px;
  }
  dd {
    font-size: 24px;
  }
}
</style>
