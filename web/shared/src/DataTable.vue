<script setup lang="ts" generic="Row extends object">
import { Table } from '@arco-design/web-vue'
import { computed, watch } from 'vue'
import { t } from './locale'
import { useDesktopColumns } from './useDesktopColumns'
import TablePagination from './TablePagination.vue'
import TableScrollRegion from './TableScrollRegion.vue'

const props = defineProps<{
  rows: Row[]
  columns: string[]
  unpaginated?: boolean
  total?: number
  scrollKey?: string | number
  columnWidths?: (number | undefined)[]
}>()
const page = defineModel<number>('page', { default: 1 })
const pageSize = defineModel<number>('pageSize', { default: 10 })
const pageCount = computed(() =>
  Math.max(1, Math.ceil((props.total ?? props.rows.length) / pageSize.value)),
)
watch(pageCount, (count) => {
  page.value = Math.min(page.value, count)
})
const desktopColumns = useDesktopColumns()
const slotColumns = computed(() =>
  props.columns.map((title, index) => ({
    title,
    dataIndex: String(index),
    slotName: String(index),
    width: props.columnWidths?.[index] ?? (title === t('common.actions') ? 144 : undefined),
    fixed:
      desktopColumns.value && index === props.columns.length - 1 && title === t('common.actions')
        ? ('right' as const)
        : undefined,
    ellipsis: index !== props.columns.length - 1,
    tooltip: index !== props.columns.length - 1,
    headerCellClass: title === t('common.actions') ? 'table-action-column' : undefined,
    bodyCellClass: title === t('common.actions') ? 'table-action-column' : undefined,
  })),
)
const annotatedRows = computed(() =>
  (props.unpaginated || props.total !== undefined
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
  empty?(): unknown
  default(props: { row: Row; index: number; column: number }): unknown
}>()
</script>

<template>
  <div class="data-table">
    <TableScrollRegion
      bounded
      :scroll-key="scrollKey ?? `${page}/${pageSize}`"
    >
      <Table
        :data="annotatedRows"
        :columns="slotColumns"
        row-key="id"
        :bordered="false"
        :scrollbar="false"
        column-resizable
        :pagination="false"
        :scroll="{ x: Math.max(480, columns.length * 125) }"
      >
        <template
          v-if="$slots.empty"
          #empty
          ><slot name="empty"
        /></template>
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
      :total="total ?? rows.length"
    />
  </div>
</template>
<style scoped>
:deep(.arco-table-td .arco-btn-text) {
  padding-inline: 4px;
}
</style>
