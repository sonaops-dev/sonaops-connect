<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { Checkbox, Input } from '@arco-design/web-vue'
import type { Predicate } from '../../../shared/src/api'
import JSONValue from './JSONValue.vue'

defineProps<{ label: string }>()
const predicate = defineModel<Predicate>()
</script>

<template>
  <div class="predicate">
    <Checkbox :model-value="!!predicate" @change="predicate = $event ? { path: '', equals: true } : undefined">{{ label }}</Checkbox>
    <div v-if="predicate" class="form-grid">
      <label>{{ t('predicateEditor.relativePath') }}<Input v-model.trim="predicate.path" :input-attrs="{ 'aria-label': t('predicateEditor.relativePath'), required: true }" placeholder="status.code" /></label>
      <JSONValue v-model="predicate.equals" :label="t('predicateEditor.equalsJsonScalar')" />
    </div>
  </div>
</template>
