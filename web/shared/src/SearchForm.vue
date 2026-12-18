<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { t } from './locale'
import ListToolbar from './ListToolbar.vue'

defineProps<{ loading?: boolean; reload?: () => unknown; reloadBusy?: boolean }>()
const emit = defineEmits<{ search: [] }>()
</script>

<template>
  <ListToolbar
    as="form"
    class="search-form"
    autocomplete="off"
    :reload="reload"
    :loading="reloadBusy"
    @submit.prevent="emit('search')"
  >
    <slot />
    <div class="search-form__query">
      <slot name="query" />
      <slot name="criteria" />
      <Button
        html-type="submit"
        type="primary"
        :loading="loading"
        >{{ t('common.search') }}</Button
      >
      <slot name="query-actions" />
    </div>
    <slot name="actions" />
    <template
      v-if="$slots.tools"
      #commands
    >
      <slot name="tools" />
    </template>
  </ListToolbar>
</template>
