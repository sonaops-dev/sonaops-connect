<script setup lang="ts" generic="Row extends object">
import { Table } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import { t } from './locale'
import TablePagination from './TablePagination.vue'
import TableScrollRegion from './TableScrollRegion.vue'

const props = defineProps<{
  rows: Row[]
  columns: string[]
  unpaginated?: boolean
  columnWidths?: (number | undefined)[]
}>()
const page = defineModel<number>('page', { default: 1 })
const pageSize = ref(10)
const pageCount = computed(() => Math.max(1, Math.ceil(props.rows.length / pageSize.value)))
watch(pageCount, (count) => {
  page.value = Math.min(page.value, count)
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
  (props.unpaginated
    ? props.rows
    : props.rows.slice((page.value - 1) * pageSize.value, page.value * pageSize.value)
  ).map((row, index) => {
    const key =
      'id' in row && (typeof row.id === 'string' || typeof row.id === 'number')
        ? row.id
        : 'cursor' in row && typeof row.cursor === 'string'
          ? row.cursor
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
    <TablePagination
      v-if="!unpaginated"
      v-model:page="page"
      v-model:page-size="pageSize"
      :total="rows.length"
    />
  </div>
</template>
<style scoped>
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
