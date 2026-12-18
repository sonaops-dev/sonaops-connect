<script setup lang="ts">
import { computed } from 'vue'
import { Pagination } from '@arco-design/web-vue'
import { IconLeft, IconRight } from '@arco-design/web-vue/es/icon'
import { t } from './locale'

const props = defineProps<{ total: number }>()
const page = defineModel<number>('page', { required: true })
const pageSize = defineModel<number>('pageSize', { required: true })
const pageSizeProps = computed(() => ({
  size: 'medium' as const,
  'aria-label': t('dataTable.rowsPerPage'),
}))
const lastPage = computed(() => Math.max(1, Math.ceil(props.total / pageSize.value)))

function resize(size: number) {
  pageSize.value = size
  page.value = 1
}

// Arco renders page items as clickable list items. Expose keyboard controls
// inside its documented slots without changing the release's pointer behavior.
function stepDisabled(type: string) {
  return type === 'previous' ? page.value <= 1 : page.value >= lastPage.value
}
function activate(event: KeyboardEvent) {
  if (event.currentTarget instanceof HTMLElement) event.currentTarget.click()
}
</script>

<template>
  <nav
    class="table-pagination"
    :aria-label="t('dataTable.pagination')"
  >
    <Pagination
      :current="page"
      :page-size="pageSize"
      :total="total"
      :page-size-options="[10, 20, 50, 100]"
      :page-size-props="pageSizeProps"
      show-total
      show-page-size
      :show-jumper="false"
      :simple="false"
      :hide-on-single-page="false"
      :buffer-size="1"
      @change="page = $event"
      @page-size-change="resize"
    >
      <template #page-item="{ page: item }">
        <span
          role="button"
          tabindex="0"
          :aria-label="t('dataTable.pageNumber', { page: item })"
          :aria-current="page === item ? 'page' : undefined"
          @keydown.enter.prevent="activate"
          @keydown.space.prevent="activate"
          >{{ item }}</span
        >
      </template>
      <template #page-item-step="{ type }">
        <span
          role="button"
          :tabindex="stepDisabled(type) ? -1 : 0"
          :aria-label="t(type === 'previous' ? 'dataTable.previous' : 'dataTable.next')"
          :aria-disabled="stepDisabled(type) || undefined"
          @keydown.enter.prevent="activate"
          @keydown.space.prevent="activate"
          ><IconLeft v-if="type === 'previous'" /><IconRight v-else
        /></span>
      </template>
    </Pagination>
  </nav>
</template>

<style scoped>
.table-pagination {
  flex: none;
  min-width: 0;
  display: flex;
  justify-content: flex-end;
  padding: 8px 16px;
  border-top: 1px solid var(--color-border-2);
}
.table-pagination :deep(.arco-pagination) {
  min-width: 0;
  flex-wrap: wrap;
  row-gap: 6px;
}
.table-pagination :deep(.arco-pagination-total) {
  height: auto;
}
</style>
