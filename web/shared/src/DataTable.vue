<script setup lang="ts" generic="Row extends object">
import { Table } from '@arco-design/web-vue'
import { computed, reactive, watch } from 'vue'
import { useDesktopColumns } from './useDesktopColumns'
import TablePagination from './TablePagination.vue'
import TableScrollRegion from './TableScrollRegion.vue'
import TableActions from './TableActions.vue'

const props = defineProps<{
  rows: Row[]
  columns: string[]
  unpaginated?: boolean
  total?: number
  scrollKey?: string | number
  columnWidths?: (number | undefined)[]
  columnMinWidths?: (number | undefined)[]
  numericColumns?: number[]
  actionColumnWidth?: number
  pinActionsOnMobile?: boolean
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
const resized = reactive<Record<string, number>>({})
function isAction(index: number) {
  return props.actionColumnWidth !== undefined && index === props.columns.length - 1
}
const slotColumns = computed(() =>
  props.columns.map((title, index) => ({
    title,
    align: props.numericColumns?.includes(index) ? ('right' as const) : undefined,
    dataIndex: String(index),
    slotName: String(index),
    width: isAction(index) ? props.actionColumnWidth : props.columnWidths?.[index],
    minWidth: isAction(index) ? props.actionColumnWidth : props.columnMinWidths?.[index],
    fixed:
      (desktopColumns.value || props.pinActionsOnMobile) && isAction(index)
        ? ('right' as const)
        : undefined,
    ellipsis: !isAction(index),
    tooltip: !isAction(index),
    headerCellClass: isAction(index) ? 'table-action-column' : undefined,
    bodyCellClass: isAction(index) ? 'table-action-column' : undefined,
  })),
)
const scroll = computed(() => ({
  x: '100%',
  minWidth: slotColumns.value.reduce(
    (total, column) =>
      total + (resized[column.dataIndex] ?? column.width ?? column.minWidth ?? 140),
    0,
  ),
}))
function resizeColumn(index: string, width: number) {
  if (!isAction(Number(index))) resized[index] = width
}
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
        :scroll="scroll"
        @column-resize="resizeColumn"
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
          <TableActions v-if="isAction(column)">
            <slot
              :row="record.row"
              :index="record.index"
              :column="column"
            />
          </TableActions>
          <slot
            v-else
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
