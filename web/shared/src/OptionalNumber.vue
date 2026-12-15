<script setup lang="ts">
defineProps<{ min: number; max: number }>()
const value = defineModel<number>({ required: true })

function update(event: Event) {
  const input = event.target as HTMLInputElement
  value.value = Number.isNaN(input.valueAsNumber) ? 0 : input.valueAsNumber
}
</script>

<template>
  <input :value="value || ''" type="number" :min="min" :max="max" placeholder="Use platform default" @input="update" />
</template>
