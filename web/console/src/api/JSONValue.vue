<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed, ref, useId, watch } from 'vue'
import { Textarea } from '@arco-design/web-vue'

const props = defineProps<{ label: string; fallback?: unknown; required?: boolean }>()
const value = defineModel<unknown>()
const text = ref('')
const touched = ref(false)
const parseFailed = ref(false)
const id = useId()
const input = ref<InstanceType<typeof Textarea>>()
const invalid = computed(() => (props.required && !text.value.trim()) || parseFailed.value)
watch(
  value,
  (data) => {
    if (document.activeElement !== input.value?.textareaRef) {
      text.value = data === undefined ? '' : JSON.stringify(data)
      parseFailed.value = false
      input.value?.textareaRef?.setCustomValidity('')
    }
  },
  { immediate: true },
)

function parse() {
  try {
    if (props.required && !text.value.trim()) {
      value.value = undefined
      parseFailed.value = false
      input.value?.textareaRef?.setCustomValidity(t('jsonValue.required'))
      return
    }
    value.value = text.value.trim() ? JSON.parse(text.value) : props.fallback
    parseFailed.value = false
    input.value?.textareaRef?.setCustomValidity('')
  } catch {
    parseFailed.value = true
    input.value?.textareaRef?.setCustomValidity(t('jsonValue.enterValidJson'))
  }
}
</script>

<template>
  <label>
    {{ label }}
    <Textarea
      ref="input"
      v-model="text"
      :textarea-attrs="{
        'aria-label': label,
        rows: 1,
        required,
        'data-binding-value': required ? '' : undefined,
        'aria-invalid': touched && invalid ? 'true' : undefined,
        'aria-describedby': touched && invalid ? id : undefined,
        onInvalid: () => {
          touched = true
        },
      }"
      :placeholder="t('jsonValue.jsonValue')"
      @input="parse"
      @blur="touched = true"
    />
    <span
      v-if="touched && invalid"
      :id="id"
      class="error-notice"
      role="alert"
      >{{ t(required && !text.trim() ? 'jsonValue.required' : 'jsonValue.enterValidJson') }}</span
    >
  </label>
</template>
