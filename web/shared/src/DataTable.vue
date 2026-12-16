<script setup lang="ts" generic="Row extends object">
import { Table } from '@arco-design/web-vue'
import { computed, nextTick, onBeforeUnmount, onMounted, onUpdated, ref, watch } from 'vue'
import { locale, t } from './locale'

const props = defineProps<{ rows: Row[]; columns: string[] }>()
const container = ref<HTMLElement>()
let observer: ResizeObserver | undefined
let observedContent: HTMLElement | null = null
let observedTable: HTMLElement | null = null
function updateScrollableRegion() {
  const content = container.value?.querySelector<HTMLElement>('.arco-table-content') ?? null
  const table = content?.querySelector<HTMLElement>('table') ?? null
  if (content !== observedContent || table !== observedTable) {
    observer?.disconnect()
    observedContent = content
    observedTable = table
    if (content) observer?.observe(content)
    if (table) observer?.observe(table)
  }
  if (!content) return
  if (content.scrollWidth > content.clientWidth + 1) {
    content.tabIndex = 0
    content.setAttribute('role', 'region')
    content.setAttribute('aria-label', t('dataTable.scrollRegion'))
  } else {
    content.removeAttribute('tabindex')
    content.removeAttribute('role')
    content.removeAttribute('aria-label')
  }
}
onMounted(() => {
  observer = new ResizeObserver(updateScrollableRegion)
  void nextTick(updateScrollableRegion)
})
onUpdated(() => void nextTick(updateScrollableRegion))
onBeforeUnmount(() => observer?.disconnect())
watch(locale, () => void nextTick(updateScrollableRegion))
const slotColumns = computed(() =>
  props.columns.map((title, index) => ({
    title,
    dataIndex: String(index),
    slotName: String(index),
  })),
)
const annotatedRows = computed(() =>
  props.rows.map((row, index) => {
    const key =
      'id' in row && (typeof row.id === 'string' || typeof row.id === 'number') ? row.id : index
    return { row, id: String(key) }
  }),
)

defineSlots<{
  default(props: { row: Row; index: number; column: number }): unknown
}>()
</script>

<template>
  <div ref="container">
    <Table
      :data="annotatedRows"
      :columns="slotColumns"
      row-key="id"
      :bordered="false"
      column-resizable
      :pagination="rows.length > 10 ? { pageSize: 10, showTotal: true, showPageSize: true } : false"
      :scroll="{ x: Math.max(480, columns.length * 125) }"
    >
      <template
        v-for="(_, column) in columns"
        :key="column"
        #[String(column)]="{ record, rowIndex }"
      >
        <slot
          :row="record.row"
          :index="rowIndex"
          :column="column"
        />
      </template>
    </Table>
  </div>
</template>
<style scoped>
:deep(.arco-table-content:focus-visible) {
  outline-offset: -2px;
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
