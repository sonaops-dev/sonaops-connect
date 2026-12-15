<script setup lang="ts">
import type { Predicate } from '../../../shared/src/api'
import JSONValue from './JSONValue.vue'

defineProps<{ label: string }>()
const predicate = defineModel<Predicate>()
</script>

<template>
  <div class="predicate">
    <label class="api-checkbox">
      <input type="checkbox" :checked="!!predicate" @change="predicate = ($event.target as HTMLInputElement).checked ? { path: '', equals: true } : undefined" />
      {{ label }}
    </label>
    <div v-if="predicate" class="form-grid">
      <label>Relative path<input v-model.trim="predicate.path" placeholder="status.code" required /></label>
      <JSONValue v-model="predicate.equals" label="Equals (JSON scalar)" />
    </div>
  </div>
</template>
