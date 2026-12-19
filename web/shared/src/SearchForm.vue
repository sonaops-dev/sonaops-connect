<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { t } from './locale'
import ListToolbar from './ListToolbar.vue'

defineProps<{ loading?: boolean }>()
const emit = defineEmits<{ search: [] }>()
</script>

<template>
  <ListToolbar
    as="form"
    autocomplete="off"
    @submit.prevent="emit('search')"
  >
    <slot />
    <div class="list-toolbar__field search-query"><slot name="query" /></div>
    <slot name="criteria" />
    <div class="list-toolbar__actions">
      <Button
        html-type="submit"
        type="primary"
        :loading="loading"
        >{{ t('common.search') }}</Button
      >
      <slot name="query-actions" />
    </div>
    <slot name="actions" />
  </ListToolbar>
</template>
