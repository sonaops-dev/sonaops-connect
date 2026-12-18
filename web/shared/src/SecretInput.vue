<script setup lang="ts">
import { Button, Input } from '@arco-design/web-vue'
import { computed, ref, useId, watch } from 'vue'
import { t } from './locale'

const props = defineProps<{
  modelValue?: string
  name: string
  readonly?: boolean
  disabled?: boolean
  inputAttrs?: Record<string, unknown>
}>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const visible = ref(false)
watch(
  () => props.modelValue,
  (value, previous) => {
    if (props.readonly && value !== previous) visible.value = false
  },
)
const generatedID = useId()
const inputID = computed(() => String(props.inputAttrs?.id || `secret-${generatedID}`))
</script>

<template>
  <div class="secret-input">
    <Input
      :model-value="modelValue"
      :readonly="readonly"
      :disabled="disabled"
      :type="visible ? 'text' : 'password'"
      :input-attrs="{ ...inputAttrs, id: inputID }"
      @update:model-value="emit('update:modelValue', $event)"
    />
    <Button
      type="text"
      :disabled="disabled"
      :aria-controls="inputID"
      :aria-label="t(visible ? 'secretInput.hideNamed' : 'secretInput.showNamed', { name })"
      @click="visible = !visible"
    >
      {{ t(visible ? 'secretInput.hide' : 'secretInput.show') }}
    </Button>
  </div>
</template>

<style scoped>
.secret-input {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.secret-input :deep(.arco-input-wrapper) {
  flex: 1 1 auto;
  min-width: 0;
}
.secret-input .arco-btn {
  flex: none;
}
</style>
