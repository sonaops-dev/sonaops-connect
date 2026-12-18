<script setup lang="ts">
import { computed, ref, watch, useId } from 'vue'
import { Input, Select } from '@arco-design/web-vue'
import { trackInvalidLimit } from './limitValidation'
import QuickValues from './QuickValues.vue'
import { locale } from './locale'

const props = defineProps<{
  label: string
  placeholder?: string
  hideLabel?: boolean
  hint?: string
  kind: 'bytes' | 'time' | 'count' | 'seconds' | 'rate' | 'streams' | 'failures'
  min: number
  max: number
}>()
const value = defineModel<number>({ required: true })
const zh = computed(() => locale.value === 'zh-CN')
const units = computed(() => {
  if (props.kind === 'failures') return [{ value: 1, label: zh.value ? '次' : 'times' }]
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
  if (scaled.value < props.min)
    return (zh.value ? '不能小于 ' : 'Minimum value is ') + describe(props.min)
  if (scaled.value > props.max)
    return (zh.value ? '不能超过 ' : 'Maximum value is ') + describe(props.max)
  return ''
})
const edited = ref(false)
trackInvalidLimit(() => edited.value && !!error.value)
const errorId = useId()
const touched = ref(false)
const visibleError = computed(() => touched.value && error.value)
watch([input, error], () => input.value?.inputRef?.setCustomValidity(error.value), {
  immediate: true,
})
function edit(text: string) {
  edited.value = true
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
  if (typeof next !== 'number') return
  if (!draft.value.trim()) {
    factor.value = next
    return
  }
  if (!Number.isSafeInteger(n)) return
  factor.value = next
  draft.value = format(n)
}
</script>
<template>
  <div
    class="limit"
    @invalid.capture="touched = true"
    @reveal-field.capture="touched = true"
  >
    <span v-if="!hideLabel"
      >{{ label
      }}<span
        v-if="!placeholder"
        class="required"
        aria-hidden="true"
      >
        *</span
      ></span
    >
    <div class="limit-control">
      <div class="quantity">
        <div class="amount">
          <Input
            ref="input"
            :error="!!visibleError"
            :input-attrs="{
              'aria-label': label,
              'aria-invalid': !!visibleError,
              'aria-describedby': visibleError || hint ? errorId : undefined,
              required: !placeholder,
              inputmode: units.length === 1 ? 'numeric' : 'decimal',
            }"
            :placeholder="placeholder"
            :model-value="draft"
            @blur="touched = true"
            @update:model-value="edit"
          >
            <template #suffix>
              <span v-if="units.length === 1 && units[0].label">{{ units[0].label }}</span>
              <span class="quick"
                ><QuickValues
                  compact
                  :kind="kind === 'time' ? 'ms' : kind"
                  :label="label"
                  :min="min"
                  :max="max"
                  :model-value="scaled"
                  @update:model-value="choose"
              /></span>
            </template>
          </Input>
        </div>
        <div
          v-if="units.length > 1"
          class="unit"
        >
          <Select
            :aria-label="label + (zh ? ' · 单位' : ' · Unit')"
            :disabled="!!draft.trim() && !Number.isSafeInteger(scaled)"
            :options="units"
            :model-value="factor"
            @change="changeUnit"
          />
        </div>
      </div>
      <small
        class="invalid"
        v-if="visibleError"
        :id="errorId"
        role="alert"
        >{{ error }}</small
      >
      <small
        v-else-if="hint !== undefined"
        :id="errorId"
        class="muted"
        >{{ hint }}</small
      >
    </div>
  </div>
</template>
<style scoped>
.limit,
.limit-control {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-content: start;
  min-width: 0;
  gap: 8px;
  line-height: 22px;
  color: var(--color-text-2);
}
.limit-control {
  gap: 4px;
}
.quantity {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-items: start;
  column-gap: 4px;
}
.quantity:has(.unit) {
  grid-template-columns: minmax(0, 1fr) 84px;
}
.quick {
  display: inline-flex;
  align-items: center;
}
.amount {
  min-width: 0;
  font-variant-numeric: tabular-nums;
}
.unit {
  width: 84px;
}
@media (hover: hover) {
  .limit:not(:hover, :focus-within) .quick {
    opacity: 0;
  }
}
.limit-control small {
  min-block-size: 20px;
  line-height: 20px;
  font-size: 12px;
}
.required,
.invalid {
  color: var(--error-text);
}
</style>
