<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { Checkbox, Input } from '@arco-design/web-vue'
import type { Predicate } from '../../../shared/src/api'
import ExpressionEditor from './ExpressionEditor.vue'
import JSONValue from './JSONValue.vue'

defineProps<{ label: string }>()
const predicate = defineModel<Predicate>()
</script>

<template>
  <div class="predicate">
    <Checkbox
      :model-value="!!predicate"
      @change="predicate = $event ? { path: '', equals: true } : undefined"
      >{{ label }}</Checkbox
    >
    <Checkbox
      v-if="predicate"
      :model-value="!!predicate.expression"
      @update:model-value="
        predicate =
          $event === true ? { expression: { code: '', inputs: {} } } : { path: '', equals: true }
      "
      >CEL</Checkbox
    >
    <ExpressionEditor
      v-if="predicate?.expression"
      v-model="predicate.expression"
    />
    <div
      v-else-if="predicate"
      class="form-grid"
    >
      <label
        >{{ t('predicateEditor.relativePath')
        }}<Input
          v-model.trim="predicate.path"
          :input-attrs="{ 'aria-label': t('predicateEditor.relativePath'), required: true }"
          placeholder="status.code"
      /></label>
      <JSONValue
        v-model="predicate.equals"
        :label="t('predicateEditor.equalsJsonScalar')"
      />
    </div>
  </div>
</template>
