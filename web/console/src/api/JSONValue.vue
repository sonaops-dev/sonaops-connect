<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { ref, watch } from 'vue'
import { Textarea } from '@arco-design/web-vue'

const props = defineProps<{ label: string; fallback?: unknown }>()
const value = defineModel<unknown>()
const text = ref('')
const input = ref<InstanceType<typeof Textarea>>()
watch(value, (data) => {
  if (document.activeElement !== input.value?.textareaRef) text.value = data === undefined ? '' : JSON.stringify(data)
}, { immediate: true })

function parse() {
  try {
    value.value = text.value.trim() ? JSON.parse(text.value) : props.fallback
    input.value?.textareaRef?.setCustomValidity('')
  } catch {
    input.value?.textareaRef?.setCustomValidity(t('jsonValue.enterValidJson'))
  }
}
</script>

<template>
  <label>
    {{ label }}
    <Textarea ref="input" v-model="text" :textarea-attrs="{ 'aria-label': label, rows: 1 }" :placeholder="t('jsonValue.jsonValue')" @input="parse" />
  </label>
</template>
