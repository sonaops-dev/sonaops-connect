<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { computed } from 'vue'
import { t } from './locale'

const props = defineProps<{ total: number }>()
const page = defineModel<number>('page', { required: true })
const pageSize = defineModel<number>('pageSize', { required: true })
const start = computed(() => (page.value - 1) * pageSize.value + 1)

const count = computed(() => Math.max(1, Math.ceil(props.total / pageSize.value)))
const numbers = computed(() => {
  if (count.value <= 5) return Array.from({ length: count.value }, (_, i) => i + 1)
  const first = Math.min(Math.max(2, page.value - 1), count.value - 3)
  return [
    1,
    ...(first > 2 ? ['start'] : []),
    first,
    first + 1,
    first + 2,
    ...(first + 2 < count.value - 1 ? ['end'] : []),
    count.value,
  ]
})

function resize(size: number) {
  const first = start.value
  pageSize.value = size
  page.value = Math.ceil(first / size)
}
</script>

<template>
  <nav
    v-if="total > 0"
    class="table-pagination"
    :aria-label="t('dataTable.pagination')"
  >
    <span aria-live="polite">{{
      t('dataTable.range', { first: start, last: Math.min(page * pageSize, props.total), total })
    }}</span>
    <div
      v-if="total > 10 || pageSize !== 10"
      class="pagination-controls"
    >
      <label>
        {{ t('dataTable.rowsPerPage') }}
        <select
          :value="pageSize"
          @change="resize(Number(($event.target as HTMLSelectElement).value))"
        >
          <option
            v-for="size in [10, 20, 50, 100]"
            :key="size"
            :value="size"
          >
            {{ size }}
          </option>
        </select>
      </label>
      <Button
        size="small"
        :aria-disabled="page <= 1"
        @click="page > 1 && page--"
        >{{ t('dataTable.previous') }}</Button
      >
      <template v-if="count > 1">
        <template
          v-for="item in numbers"
          :key="item"
        >
          <Button
            v-if="typeof item === 'number'"
            size="small"
            :type="item === page ? 'primary' : 'text'"
            :aria-current="item === page ? 'page' : undefined"
            :aria-label="t('dataTable.pageNumber', { page: item })"
            @click="page = item"
            >{{ item }}</Button
          >
          <span
            v-else
            aria-hidden="true"
            >…</span
          >
        </template>
      </template>
      <Button
        size="small"
        :aria-disabled="page >= count"
        @click="page < count && page++"
        >{{ t('dataTable.next') }}</Button
      >
    </div>
  </nav>
</template>

<style scoped>
.table-pagination {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  padding: 12px 16px;
  border-top: 1px solid var(--line);
  color: var(--color-text-2);
  font-size: 13px;
}
.pagination-controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}
.pagination-controls select {
  margin-inline: 4px;
  padding: 3px 6px;
  background: var(--color-bg-2);
  color: var(--color-text-1);
  border: 1px solid var(--line);
  border-radius: 4px;
}
.pagination-controls :deep([aria-disabled='true']) {
  opacity: 0.5;
}
</style>
