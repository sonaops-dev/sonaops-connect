<script setup lang="ts">
import { FormItem, Input } from '@arco-design/web-vue'
import type { InputInstance } from '@arco-design/web-vue'
import { computed, nextTick, ref, useId, useTemplateRef, watch } from 'vue'
import { t } from '../../shared/src/locale'

const props = defineProps<{ hint?: string; disabled?: boolean }>()
const email = defineModel<string>({ required: true })
const field = useTemplateRef<InputInstance>('field')
const id = useId()
const limit = 254
const error = ref<'developerForm.emailRequired' | 'developerForm.emailInvalid'>()
const describedBy = computed(
  () =>
    [error.value && id + '-error', props.hint && id + '-hint'].filter(Boolean).join(' ') ||
    undefined,
)

function check() {
  if (!email.value.trim()) return 'developerForm.emailRequired'
  if (
    field.value?.inputRef?.validity.typeMismatch ||
    new TextEncoder().encode(email.value).length > limit
  ) {
    return 'developerForm.emailInvalid'
  }
}

function validate() {
  error.value = check()
  if (!error.value) return true
  void nextTick(() => field.value?.focus())
  return false
}

watch(
  email,
  () => {
    if (error.value) error.value = check()
  },
  { flush: 'post' },
)

defineExpose({ validate })
</script>

<template>
  <FormItem
    :label="t('common.signInEmail')"
    :label-attrs="{ for: id }"
    :validate-status="error ? 'error' : undefined"
    required
  >
    <Input
      ref="field"
      v-model.trim="email"
      :disabled="disabled"
      placeholder="developer@example.com"
      :input-attrs="{
        id,
        type: 'email',
        autocomplete: 'off',
        required: true,
        'aria-invalid': Boolean(error) || undefined,
        'aria-describedby': describedBy,
      }"
    />
    <template
      v-if="error"
      #help
      ><span
        :id="id + '-error'"
        role="alert"
        >{{ t(error) }}</span
      ></template
    >
    <template
      v-if="hint"
      #extra
      ><span :id="id + '-hint'">{{ hint }}</span></template
    >
  </FormItem>
</template>
