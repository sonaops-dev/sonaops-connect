<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, onUpdated, ref, useId, watch } from 'vue'
import { locale, t } from './locale'
import { scrollBehavior } from './motion'

const props = defineProps<{ name?: string }>()
const container = ref<HTMLElement>()
const scrollID = `table-scroll-${useId()}`
const overflow = ref(false)
const canScrollBack = ref(false)
const canScrollForward = ref(false)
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
    content.setAttribute(
      'aria-label',
      props.name
        ? t('dataTable.scrollRegionFor', { name: props.name })
        : t('dataTable.scrollRegion'),
    )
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
watch([locale, () => props.name], () => void nextTick(updateScrollableRegion))

function scroll(direction: number) {
  if ((direction < 0 && !canScrollBack.value) || (direction > 0 && !canScrollForward.value)) return
  observedContent?.scrollBy({
    left: direction * Math.max(150, observedContent.clientWidth * 0.8),
    behavior: scrollBehavior(),
  })
}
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
        :aria-label="name ? t('dataTable.scrollBackFor', { name }) : undefined"
        :aria-controls="scrollID"
        :aria-disabled="!canScrollBack"
        @click="scroll(-1)"
      >
        {{ t('dataTable.scrollBack') }}
      </button>
      <button
        type="button"
        :aria-label="name ? t('dataTable.scrollForwardFor', { name }) : undefined"
        :aria-controls="scrollID"
        :aria-disabled="!canScrollForward"
        @click="scroll(1)"
      >
        {{ t('dataTable.scrollForward') }}
      </button>
    </div>
    <slot />
  </div>
</template>

<style scoped>
.table-scroll-controls {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 8px 12px;
  color: var(--color-text-2);
  font-size: 13px;
}
.table-scroll-controls button {
  color: var(--color-text-1);
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-3);
  border-radius: 4px;
  padding: 5px 8px;
}
.table-scroll-controls button[aria-disabled='true'] {
  opacity: 0.5;
}
:deep(.arco-table-th) {
  color: var(--color-text-1);
  font-weight: 600;
  border-block-end: 1px solid var(--color-border-2);
}
:deep(.table-action-column .arco-table-column-handle) {
  display: none;
}
:deep(.arco-table-content:focus-visible) {
  outline-offset: -2px;
}
</style>
