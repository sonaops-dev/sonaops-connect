<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import QuickValues from './QuickValues.vue'
import { locale } from './locale'

const props = defineProps<{
  label: string
  placeholder?: string
  kind: 'bytes' | 'time' | 'count' | 'seconds' | 'rate' | 'streams'
  min: number
  max: number
}>()
const value = defineModel<number>({ required: true })
const zh = computed(() => locale.value === 'zh-CN')
const units = computed(() => {
  if (props.kind === 'rate' || props.kind === 'streams') return [{ value: 1, label: '' }]
  if (props.kind === 'seconds')
    return [
      { value: 1, label: zh.value ? '秒' : 's' },
      { value: 60, label: zh.value ? '分钟' : 'min' },
      { value: 3600, label: zh.value ? '小时' : 'h' },
      { value: 86400, label: zh.value ? '天' : 'd' },
    ].filter((u) => u.value <= props.max)
  if (props.kind === 'count') return [{ value: 1, label: zh.value ? '条' : 'messages' }]
  if (props.kind === 'bytes')
    return [
      { value: 1, label: 'B' },
      { value: 1024, label: 'KiB' },
      { value: 1048576, label: 'MiB' },
    ]
  return [
    { value: 1, label: zh.value ? '毫秒' : 'ms' },
    { value: 1000, label: zh.value ? '秒' : 's' },
    { value: 60000, label: zh.value ? '分钟' : 'min' },
  ]
})
function bestUnit(n: number) {
  if (!n && props.placeholder) return units.value[1] ?? units.value[0]
  return units.value.findLast((u) => n >= u.value && n % u.value === 0) ?? units.value[0]
}
function describe(n: number) {
  const unit = bestUnit(n)
  return n / unit.value + ' ' + unit.label
}
const factor = ref(bestUnit(value.value).value)
function format(n: number) {
  return !n && props.placeholder ? '' : String(n / factor.value)
}
const draft = ref(format(value.value))
const input = ref<HTMLInputElement>()
const scaled = computed(() => {
  const text = draft.value.trim()
  if (!text && props.placeholder) return 0
  if (!/^\d+(\.\d+)?$/.test(text)) return NaN
  const n = Number(text) * factor.value
  const rounded = Math.round(n)
  return Math.abs(n - rounded) <= Number.EPSILON * n ? rounded : NaN
})
const error = computed(() => {
  if (props.placeholder && scaled.value === 0) return ''
  if (!draft.value.trim()) return zh.value ? '请填写数值' : 'Enter a value'
  if (!Number.isSafeInteger(scaled.value) && units.value.length === 1)
    return zh.value ? '请输入整数' : 'Enter a whole number'
  if (!Number.isSafeInteger(scaled.value))
    return zh.value
      ? '换算为' + units.value[0].label + '后必须是整数'
      : 'Must resolve to whole ' + units.value[0].label
  if (scaled.value < props.min || scaled.value > props.max)
    return (
      (zh.value ? '允许范围 ' : 'Allowed range ') +
      describe(props.min) +
      ' – ' +
      describe(props.max)
    )
  return ''
})
watch([input, error], () => input.value?.setCustomValidity(error.value), { immediate: true })
function edit(event: Event) {
  draft.value = (event.target as HTMLInputElement).value
  if (Number.isSafeInteger(scaled.value)) value.value = scaled.value
}
watch(value, (n) => {
  if (n !== scaled.value) {
    factor.value = bestUnit(n).value
    draft.value = format(n)
  }
})
function choose(n: number | undefined) {
  if (n === undefined) return
  factor.value = bestUnit(n).value
  draft.value = format(n)
  value.value = n
}
function changeUnit(next: number) {
  const n = scaled.value
  factor.value = next
  if (Number.isSafeInteger(n)) draft.value = format(n)
  else if (Number.isSafeInteger(scaled.value)) value.value = scaled.value
}
</script>
<template>
  <div class="limit">
    <span
      >{{ label }}
      <span
        v-if="!placeholder"
        class="required"
        >*</span
      ></span
    >
    <div
      class="quantity"
      :class="{ invalid: error }"
    >
      <input
        ref="input"
        :aria-label="label"
        :aria-invalid="!!error"
        :required="!placeholder"
        :placeholder="placeholder"
        inputmode="decimal"
        :value="draft"
        @input="edit"
      />
      <QuickValues
        :kind="kind === 'time' ? 'ms' : kind"
        :label="label"
        :min="min"
        :max="max"
        :units="units"
        :factor="factor"
        @unit="changeUnit"
        compact
        :model-value="scaled"
        @update:model-value="choose"
      />
    </div>
    <small
      v-if="error"
      role="alert"
      >{{ error }}</small
    >
  </div>
</template>
<style scoped>
.limit {
  display: grid;
  align-content: start;
  gap: 6px;
  line-height: 20px;
  color: var(--color-text-2);
  min-width: 0;
}
.quantity {
  display: flex;
  box-sizing: border-box;
  height: 32px;
  align-items: center;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 5px;
  min-width: 0;
}
.quantity:focus-within {
  border-color: rgb(var(--primary-6));
}
.quantity.invalid {
  border-color: rgb(var(--danger-6));
}
.quantity input {
  width: 0;
  min-width: 0;
  flex: 1;
  padding: 0 12px;
  background: transparent;
  border: 0;
  color: var(--color-text-1);
  font: inherit;
  font-variant-numeric: tabular-nums;
  height: 30px;
  outline: none;
}
.required,
small {
  color: rgb(var(--danger-6));
}
</style>
