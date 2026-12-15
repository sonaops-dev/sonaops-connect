<script setup lang="ts">
import { ref, watch } from 'vue'

const props = defineProps<{ label: string; fallback?: unknown }>()
const value = defineModel<unknown>()
const text = ref('')
const input = ref<HTMLTextAreaElement>()
watch(value, (data) => {
  if (document.activeElement !== input.value) text.value = data === undefined ? '' : JSON.stringify(data)
}, { immediate: true })

function parse() {
  try {
    value.value = text.value.trim() ? JSON.parse(text.value) : props.fallback
    input.value?.setCustomValidity('')
  } catch {
    input.value?.setCustomValidity('Enter valid JSON.')
  }
}
</script>

<template>
  <label>
    {{ label }}
    <textarea ref="input" v-model="text" :aria-label="label" rows="1" placeholder="JSON value" @input="parse" />
  </label>
</template>
