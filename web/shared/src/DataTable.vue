<script setup lang="ts" generic="Row extends object">
import { Table } from '@arco-design/web-vue'
import { computed, nextTick, onBeforeUnmount, onMounted, onUpdated, ref, useId, watch } from 'vue'
import { locale, t } from './locale'
import { scrollBehavior } from './motion'

const props = defineProps<{ rows: Row[]; columns: string[] }>()
const container = ref<HTMLElement>()
const scrollID = `table-scroll-${useId()}`
const overflow = ref(false)
const canScrollBack = ref(false)
const canScrollForward = ref(false)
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
let observer: ResizeObserver | undefined
let observedContent: HTMLElement | null = null
let observedTable: HTMLElement | null = null
function updateScrollableRegion() {
  const content = container.value?.querySelector<HTMLElement>('.arco-table-content') ?? null
  const table = content?.querySelector<HTMLElement>('table') ?? null
  if (content !== observedContent || table !== observedTable) {
    observedContent?.removeEventListener('scroll', updateScrollableRegion)
    observer?.disconnect()
    observedContent = content
    observedTable = table
    if (content) observer?.observe(content)
    if (table) observer?.observe(table)
    content?.addEventListener('scroll', updateScrollableRegion, { passive: true })
  }
  if (!content) return
  overflow.value = content.scrollWidth > content.clientWidth + 1
  canScrollBack.value = content.scrollLeft > 1
  canScrollForward.value = content.scrollLeft + content.clientWidth < content.scrollWidth - 1
  content.id = scrollID
  if (overflow.value) {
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
onBeforeUnmount(() => {
  observer?.disconnect()
  observedContent?.removeEventListener('scroll', updateScrollableRegion)
})
watch(locale, () => void nextTick(updateScrollableRegion))
function scroll(direction: number) {
  if ((direction < 0 && !canScrollBack.value) || (direction > 0 && !canScrollForward.value)) return
  observedContent?.scrollBy({
    left: direction * Math.max(150, observedContent.clientWidth * 0.8),
    behavior: scrollBehavior(),
  })
}
const slotColumns = computed(() =>
  props.columns.map((title, index) => ({
    title,
    dataIndex: String(index),
    slotName: String(index),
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
  <div ref="container">
    <div
      v-if="overflow"
      class="table-scroll-controls"
    >
      <span>{{ t('dataTable.moreColumns') }}</span>
      <button
        type="button"
        :aria-controls="scrollID"
        :aria-disabled="!canScrollBack"
        @click="scroll(-1)"
      >
        {{ t('dataTable.scrollBack') }}
      </button>
      <button
        type="button"
        :aria-controls="scrollID"
        :aria-disabled="!canScrollForward"
        @click="scroll(1)"
      >
        {{ t('dataTable.scrollForward') }}
      </button>
    </div>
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
      <button
        type="button"
        :aria-disabled="page <= 1"
        @click="page > 1 && page--"
      >
        {{ t('dataTable.previous') }}
      </button>
      <button
        type="button"
        :aria-disabled="page >= pageCount"
        @click="page < pageCount && page++"
      >
        {{ t('dataTable.next') }}
      </button>
    </nav>
  </div>
</template>
<style scoped>
.table-scroll-controls,
.table-pagination {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 8px 12px;
  color: var(--color-text-2);
  font-size: 13px;
}
.table-scroll-controls button,
.table-pagination button,
.table-pagination select {
  color: var(--color-text-1);
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-3);
  border-radius: 4px;
  padding: 5px 8px;
}
.table-scroll-controls button[aria-disabled='true'],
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
