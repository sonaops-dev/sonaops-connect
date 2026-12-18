<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Input, Select } from '@arco-design/web-vue'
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
  if (!n && props.placeholder) return ''
  const amount = n / factor.value
  // 1 byte in MiB would otherwise be formatted in scientific notation.
  return amount > 0 && amount < 0.000001 ? amount.toFixed(20) : String(amount)
}
const draft = ref(format(value.value))
const input = ref<InstanceType<typeof Input>>()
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
watch([input, error], () => input.value?.inputRef?.setCustomValidity(error.value), {
  immediate: true,
})
function edit(text: string) {
  draft.value = text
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
function changeUnit(next: unknown) {
  const n = scaled.value
  if (typeof next !== 'number' || !Number.isSafeInteger(n)) return
  factor.value = next
  draft.value = format(n)
}
</script>
<template>
  <div class="limit">
    <div class="limit-heading">
      <span
        >{{ label
        }}<span
          v-if="!placeholder"
          class="required"
        >
          *</span
        ></span
      >
      <QuickValues
        :kind="kind === 'time' ? 'ms' : kind"
        :label="label"
        :min="min"
        :max="max"
        compact
        :model-value="scaled"
        @update:model-value="choose"
      />
    </div>
    <div class="limit-control">
      <div class="quantity">
        <Input
          ref="input"
          :error="!!error"
          :input-attrs="{
            'aria-label': label,
            'aria-invalid': !!error,
            required: !placeholder,
            inputmode: 'decimal',
          }"
          :placeholder="placeholder"
          :model-value="draft"
          @update:model-value="edit"
        >
          <template
            v-if="units.length === 1 && units[0].label"
            #suffix
            >{{ units[0].label }}</template
          >
        </Input>
        <Select
          v-if="units.length > 1"
          class="unit"
          :aria-label="label + (zh ? ' · 单位' : ' · Unit')"
          :disabled="!Number.isSafeInteger(scaled)"
          :options="units"
          :model-value="factor"
          @change="changeUnit"
        />
      </div>
      <small
        v-if="error"
        role="alert"
        >{{ error }}</small
      >
    </div>
  </div>
</template>
<style scoped>
.limit {
  display: grid;
  align-content: start;
  gap: 8px;
  min-width: 0;
  line-height: 22px;
  color: var(--color-text-2);
}
.limit-control {
  display: grid;
  min-width: 0;
  gap: 4px;
}
.limit-heading,
.quantity {
  display: flex;
  align-items: center;
  min-width: 0;
  gap: 8px;
  justify-content: space-between;
}
.quantity {
  align-items: start;
}
.quantity :deep(.arco-input-wrapper) {
  flex: 1;
  min-width: 0;
  font-variant-numeric: tabular-nums;
}
.quantity .unit {
  flex: 0 0 88px;
}
.required,
small {
  color: var(--error-text);
}
</style>
