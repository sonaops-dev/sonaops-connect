<script setup lang="ts">
import { computed } from 'vue'
import { IconDown } from '@arco-design/web-vue/es/icon'
import { Button, Dropdown, Doption, Dgroup } from '@arco-design/web-vue'
import { locale } from './locale'

const props = defineProps<{
  kind: 'ms' | 'seconds' | 'minutes' | 'days' | 'bytes' | 'count' | 'rate' | 'failures' | 'streams'
  label: string
  min?: number
  max?: number
  compact?: boolean
  units?: { value: number; label: string }[]
  factor?: number
  disabled?: boolean
}>()
const emit = defineEmits<{ unit: [number] }>()
const currentUnit = computed(() => props.units?.find((u) => u.value === props.factor)?.label)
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
const menuLabel = computed(() =>
  [props.label, currentUnit.value, locale.value === 'zh-CN' ? '常用值' : 'Presets']
    .filter(Boolean)
    .join(' · '),
)
</script>
<template>
  <Dropdown
    v-if="compact && (options.length || units?.length)"
    trigger="click"
    position="br"
    @select="typeof $event === 'number' ? (model = $event) : emit('unit', Number($event))"
  >
    <button
      type="button"
      class="preset-trigger"
      :title="menuLabel"
      :aria-label="menuLabel"
      :disabled="disabled"
    >
      <span v-if="currentUnit">{{ currentUnit }}</span
      ><IconDown />
    </button>
    <template #content
      ><Dgroup
        v-if="units && units.length > 1"
        :title="locale === 'zh-CN' ? '切换单位' : 'Display unit'"
      >
        <Doption
          v-for="unit in units"
          :key="unit.value"
          :value="String(unit.value)"
          :class="{ chosen: factor === unit.value }"
          >{{ unit.label }}</Doption
        > </Dgroup
      ><Dgroup
        v-if="options.length"
        :title="locale === 'zh-CN' ? '常用值' : 'Presets'"
        ><Doption
          v-for="n in options"
          :key="n"
          :value="n"
          :class="{ chosen: model === n }"
          >{{ display(n) }}</Doption
        ></Dgroup
      ></template
    >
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
  background: transparent;
  border: none;
  color: var(--color-text-3);
  cursor: pointer;
  display: flex;
  align-items: center;
  gap: 10px;
  justify-content: center;
  min-width: 30px;
  padding: 0 9px;
  height: 30px;
  font-size: 12px;
}
.preset-trigger span {
  font-size: 13px;
  color: var(--color-text-2);
  border-left: 1px solid var(--color-border-2);
  padding-left: 12px;
}
.preset-trigger:hover,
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
