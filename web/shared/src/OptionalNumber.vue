<script setup lang="ts">
import { InputNumber } from '@arco-design/web-vue'
import { t } from './locale'
defineProps<{ min: number; max: number }>()
const value = defineModel<number>({ required: true })
</script>

<template>
  <InputNumber
    :model-value="value || undefined"
    :min="min"
    :max="max"
    :precision="0"
    :placeholder="t('optionalNumber.usePlatformDefault')"
    @update:model-value="value = $event ?? 0"
  />
</template>
