<script setup lang="ts">
import QuickValues from './QuickValues.vue'
import { InputNumber } from '@arco-design/web-vue'
import { t } from './locale'
defineProps<{ min: number; max: number; label: string; kind: 'rate' | 'ms' | 'failures' }>()
const value = defineModel<number>({ required: true })
</script>

<template>
  <div style="width: 100%; display: flex; align-items: center">
    <InputNumber
      hide-button
      :input-attrs="{ 'aria-label': label }"
      :model-value="value || undefined"
      :min="min"
      :max="max"
      :precision="0"
      :placeholder="t('optionalNumber.usePlatformDefault')"
      @update:model-value="value = $event ?? 0"
    />
    <QuickValues
      v-model="value"
      :kind="kind"
      :label="label"
      :min="min"
      :max="max"
      compact
    />
  </div>
</template>
