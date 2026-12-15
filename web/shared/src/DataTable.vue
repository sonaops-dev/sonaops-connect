<script setup lang="ts" generic="Row extends object">
import { Table } from '@arco-design/web-vue'
import { computed } from 'vue'

const props = defineProps<{ rows: Row[]; columns: string[] }>()
const slotColumns = computed(() =>
  props.columns.map((title, index) => ({ title, dataIndex: String(index), slotName: String(index) })),
)
const annotatedRows = computed(() => props.rows.map((row, index) => {
  const key = 'id' in row && (typeof row.id === 'string' || typeof row.id === 'number') ? row.id : index
  return { row, id: String(key) }
}))

defineSlots<{
  default(props: { row: Row; index: number; column: number }): unknown
}>()
</script>

<template>
  <Table
    :data="annotatedRows"
    :columns="slotColumns"
    row-key="id"
    :bordered="false"
    column-resizable
    :pagination="rows.length > 10 ? { pageSize: 10, showTotal: true, showPageSize: true } : false"
    :scroll="{ x: Math.max(480, columns.length * 125) }"
  >
    <template v-for="(_, column) in columns" :key="column" #[String(column)]="{ record, rowIndex }">
      <slot :row="record.row" :index="rowIndex" :column="column" />
    </template>
  </Table>
</template>
