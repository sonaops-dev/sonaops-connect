<script setup lang="ts">
import { computed, nextTick, ref, useId, watchEffect } from 'vue'
import { Input, Textarea } from '@arco-design/web-vue'
import { displayTextIssue } from './displayText'

const props = defineProps<{
  label: string
  placeholder?: string
  limit: number
  multiline?: boolean
  required?: boolean
  inactive?: boolean
  field: 'name' | 'description'
}>()
const value = defineModel<string>({ default: '' })
const root = ref<HTMLElement>()
const inputId = useId()
const issue = computed(() => displayTextIssue(value.value, props.limit))
const controlAttrs = computed(() => ({
  id: inputId,
  'aria-label': props.label,
  'aria-describedby': issue.value ? inputId + '-error' : undefined,
  'data-metadata-field': props.field,
  required: props.required,
}))
watchEffect(() => {
  const message = props.inactive ? '' : issue.value
  const container = root.value
  if (!container) return
  void nextTick(() => {
    container
      .querySelector<HTMLInputElement | HTMLTextAreaElement>('input, textarea')
      ?.setCustomValidity(message)
  })
})
</script>

<template>
  <label ref="root">
    {{ label }}
    <Textarea
      v-if="multiline"
      v-model="value"
      :placeholder="placeholder"
      :error="!!issue"
      :auto-size="{ minRows: 2, maxRows: 6 }"
      :textarea-attrs="controlAttrs"
    />
    <Input
      v-else
      v-model="value"
      :placeholder="placeholder"
      :error="!!issue"
      :input-attrs="controlAttrs"
    />
    <span
      v-if="issue"
      :id="inputId + '-error'"
      class="display-field-error"
      role="status"
      >{{ issue }}</span
    >
  </label>
</template>

<style scoped>
.display-field-error {
  color: rgb(var(--danger-6));
  font-size: 12px;
}
</style>
