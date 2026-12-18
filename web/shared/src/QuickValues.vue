<script setup lang="ts">
import { computed } from 'vue'
import { Button, Dropdown, Doption } from '@arco-design/web-vue'
import { IconThunderbolt } from '@arco-design/web-vue/es/icon'
import { locale } from './locale'

const props = defineProps<{
  kind: 'ms' | 'seconds' | 'minutes' | 'days' | 'bytes' | 'count' | 'rate' | 'failures' | 'streams'
  label: string
  min?: number
  max?: number
  compact?: boolean
  disabled?: boolean
}>()
const model = defineModel<number>()
const choices = {
  ms: [100, 500, 1000, 3000, 5000, 10000, 30000, 60000, 300000, 900000, 3600000],
  seconds: [30, 60, 120, 300, 600, 900, 3600, 86400, 604800, 2592000],
  minutes: [15, 60, 240, 480, 720, 1440],
  days: [7, 30, 90, 180, 365],
  bytes: [16384, 65536, 262144, 1048576, 4194304, 16777216, 67108864, 268435456, 1073741824],
  count: [100, 1000, 10000, 100000],
  rate: [60, 300, 600, 1200, 6000],
  failures: [3, 5, 10, 20],
  streams: [10, 50, 100, 500, 1000],
}
const options = computed(() => {
  const items = choices[props.kind].filter(
    (n) => n >= (props.min ?? 1) && n <= (props.max ?? Infinity),
  )
  if (props.compact) return items
  const priorities = {
    ms: (props.max ?? 0) >= 300000 ? [5000, 30000, 60000, 300000] : [1000, 3000, 5000, 10000],
    seconds:
      (props.max ?? Infinity) >= 86400 ? [3600, 86400, 604800, 2592000] : [60, 300, 600, 900],
    minutes: [60, 240, 480, 1440],
    bytes: [65536, 1048576, 16777216, 67108864],
    days: [7, 30, 90, 365],
    rate: [60, 600, 1200, 6000],
    streams: [10, 100, 500, 1000],
    count: choices.count,
    failures: choices.failures,
  }
  const visible = [
    ...new Set([...priorities[props.kind].filter((n) => items.includes(n)), ...items]),
  ]
    .slice(0, 4)
    .sort((a, b) => a - b)
  return visible
})
function display(n: number) {
  const zh = locale.value === 'zh-CN'
  if (props.kind === 'bytes') return n >= 1048576 ? n / 1048576 + ' MiB' : n / 1024 + ' KiB'
  if (props.kind === 'days') return n + (zh ? ' 天' : ' d')
  if (props.kind === 'ms' || props.kind === 'seconds' || props.kind === 'minutes') {
    const s = props.kind === 'ms' ? n / 1000 : props.kind === 'seconds' ? n : n * 60
    if (s % 86400 === 0) return s / 86400 + (zh ? ' 天' : ' d')
    if (s % 3600 === 0) return s / 3600 + (zh ? ' 小时' : ' h')
    if (s % 60 === 0) return s / 60 + (zh ? ' 分钟' : ' min')
    return s < 1 ? n + ' ms' : s + (zh ? ' 秒' : ' s')
  }
  return n
}
const menuLabel = computed(() => (locale.value === 'zh-CN' ? '常用值' : 'Presets'))
</script>
<template>
  <Dropdown
    v-if="compact && options.length"
    trigger="click"
    position="br"
    @select="model = Number($event)"
  >
    <Button
      type="text"
      shape="square"
      size="small"
      :title="menuLabel"
      class="preset-trigger"
      :aria-label="label + ' · ' + menuLabel"
      :disabled="disabled"
      @click.stop
      ><template #icon><IconThunderbolt /></template
    ></Button>
    <template #content>
      <Doption
        v-for="n in options"
        :key="n"
        :value="n"
        :class="{ chosen: model === n }"
      >
        <span class="preset-value">{{ display(n) }}</span>
      </Doption>
    </template>
  </Dropdown>
  <div
    v-else-if="options.length"
    class="quick-values"
    role="group"
    :aria-label="label"
  >
    <Button
      v-for="n in options"
      :key="n"
      type="text"
      size="mini"
      :disabled="disabled"
      :aria-pressed="model === n"
      @click="model = n"
      >{{ display(n) }}</Button
    >
  </div>
</template>
<style scoped>
.preset-trigger {
  flex: none;
  font-size: 16px;
  color: var(--color-text-2);
}
.preset-trigger:is(:hover, :focus-visible) {
  color: rgb(var(--primary-6));
}
.preset-value {
  display: block;
  min-width: 104px;
  font-variant-numeric: tabular-nums;
}
.chosen {
  color: rgb(var(--primary-6));
  background: var(--color-primary-light-1);
}
.quick-values {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  margin-top: 4px;
}
.quick-values button {
  padding: 0 7px;
  border-radius: 4px;
  color: var(--color-text-2);
  background: var(--color-fill-1);
}
.quick-values button:hover,
.quick-values button[aria-pressed='true'] {
  background: var(--color-primary-light-1);
  color: rgb(var(--primary-6));
}
</style>
