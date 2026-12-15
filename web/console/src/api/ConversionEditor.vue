<script setup lang="ts">
import type { Conversion } from '../../../shared/src/api'
import JSONValue from './JSONValue.vue'

defineProps<{ label: string }>()
const conversion = defineModel<Conversion>()
const kinds: Conversion['kind'][] = ['string', 'integer', 'number', 'boolean', 'date', 'enum', 'mask']

function change(event: Event) {
  const kind = (event.target as HTMLSelectElement).value as Conversion['kind'] | ''
  conversion.value = kind ? { kind } : undefined
}
</script>

<template>
  <label>
    {{ label }}
    <select :value="conversion?.kind ?? ''" :aria-label="label" @change="change">
      <option value="">Keep type</option>
      <option v-for="kind in kinds" :key="kind" :value="kind">{{ kind }}</option>
    </select>
  </label>
  <JSONValue
    v-if="conversion?.kind === 'enum'"
    :model-value="conversion.values"
    label="Enum mapping (JSON object)"
    @update:model-value="conversion.values = $event as Record<string, unknown>"
  />
</template>
