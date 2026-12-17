<script setup lang="ts" generic="Row extends object">
import { Button, Table } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import { t } from './locale'
import TableScrollRegion from './TableScrollRegion.vue'

const props = defineProps<{
  rows: Row[]
  columns: string[]
  columnWidths?: (number | undefined)[]
}>()
const page = ref(1)
const pageSize = ref(10)
const pageCount = computed(() => Math.max(1, Math.ceil(props.rows.length / pageSize.value)))
watch(
  () => props.rows,
  () => {
    page.value = 1
  },
)
watch(pageCount, (count) => {
  page.value = Math.min(page.value, count)
})
watch(pageSize, () => {
  page.value = 1
})
const slotColumns = computed(() =>
  props.columns.map((title, index) => ({
    title,
    dataIndex: String(index),
    slotName: String(index),
    width: props.columnWidths?.[index] ?? (title === t('common.actions') ? 220 : undefined),
    headerCellClass: title === t('common.actions') ? 'table-action-column' : undefined,
    bodyCellClass: title === t('common.actions') ? 'table-action-column' : undefined,
  })),
)
const annotatedRows = computed(() =>
  props.rows
    .slice((page.value - 1) * pageSize.value, page.value * pageSize.value)
    .map((row, index) => {
      const key =
        'id' in row && (typeof row.id === 'string' || typeof row.id === 'number')
          ? row.id
          : (page.value - 1) * pageSize.value + index
      return { row, id: String(key), index: (page.value - 1) * pageSize.value + index }
    }),
)

defineSlots<{
  default(props: { row: Row; index: number; column: number }): unknown
}>()
</script>

<template>
  <div>
    <TableScrollRegion>
      <Table
        :data="annotatedRows"
        :columns="slotColumns"
        row-key="id"
        :bordered="false"
        column-resizable
        :pagination="false"
        :scroll="{ x: Math.max(480, columns.length * 125) }"
      >
        <template
          v-for="(_, column) in columns"
          :key="column"
          #[String(column)]="{ record }"
        >
          <slot
            :row="record.row"
            :index="record.index"
            :column="column"
          />
        </template>
      </Table>
    </TableScrollRegion>
    <nav
      v-if="rows.length > 10 || pageSize !== 10"
      class="table-pagination"
      :aria-label="t('dataTable.pagination')"
    >
      <span aria-live="polite">{{
        t('dataTable.pageStatus', { page, pages: pageCount, total: rows.length })
      }}</span>
      <label
        >{{ t('dataTable.rowsPerPage') }}
        <select v-model.number="pageSize">
          <option
            v-for="size in [10, 20, 50, 100]"
            :key="size"
            :value="size"
          >
            {{ size }}
          </option>
        </select></label
      >
      <Button
        size="small"
        html-type="button"
        :aria-disabled="page <= 1"
        @click="page > 1 && page--"
      >
        {{ t('dataTable.previous') }}
      </Button>
      <Button
        size="small"
        html-type="button"
        :aria-disabled="page >= pageCount"
        @click="page < pageCount && page++"
      >
        {{ t('dataTable.next') }}
      </Button>
    </nav>
  </div>
</template>
<style scoped>
.table-pagination {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: flex-end;
  padding: 12px 16px;
  color: var(--color-text-2);
  font-size: 13px;
}
.table-pagination select {
  color: var(--color-text-1);
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-3);
  border-radius: 4px;
  padding: 5px 8px;
}
.table-pagination button[aria-disabled='true'] {
  opacity: 0.5;
}
:deep(.arco-table-td strong),
:deep(.arco-table-td small) {
  overflow-wrap: anywhere;
}
:deep(.arco-table-td) {
  word-break: normal;
  overflow-wrap: anywhere;
}
:deep(.arco-table-td .arco-tag) {
  height: auto;
  min-height: 24px;
  white-space: normal;
  overflow-wrap: anywhere;
}
:deep(.arco-table-td .arco-btn) {
  max-width: 100%;
  height: auto;
  min-height: 32px;
  white-space: normal;
  word-break: normal;
  overflow-wrap: anywhere;
}
:deep(.arco-table-td .arco-btn-text) {
  padding-inline: 4px;
}
</style>
