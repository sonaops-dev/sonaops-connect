<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { t } from './locale'

defineProps<{ loading?: boolean }>()
const emit = defineEmits<{ search: [] }>()
</script>

<template>
  <form @submit.prevent="emit('search')">
    <slot />
    <Button
      html-type="submit"
      type="primary"
      :loading="loading"
      >{{ t('common.search') }}</Button
    >
    <slot name="actions" />
  </form>
</template>
