<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, onUpdated, ref, useId, watch } from 'vue'
import { Button } from '@arco-design/web-vue'
import { locale, t } from './locale'
import { scrollBehavior } from './motion'

const props = defineProps<{ name?: string; bounded?: boolean; scrollKey?: number | string }>()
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
  if (overflow.value || content.scrollHeight > content.clientHeight + 1) {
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
watch(
  () => props.scrollKey,
  () => {
    if (observedContent) observedContent.scrollTop = 0
  },
  { flush: 'post' },
)

function scroll(direction: number) {
  if ((direction < 0 && !canScrollBack.value) || (direction > 0 && !canScrollForward.value)) return
  observedContent?.scrollBy({
    left: direction * Math.max(150, observedContent.clientWidth * 0.8),
    behavior: scrollBehavior(),
  })
}
</script>

<template>
  <div
    ref="container"
    class="table-scroll-region"
    :class="{ 'table-scroll-region--bounded': bounded }"
  >
    <div
      v-if="overflow"
      class="table-scroll-controls"
    >
      <span>{{ t('dataTable.moreColumns') }}</span>
      <Button
        type="text"
        size="small"
        :aria-label="name ? t('dataTable.scrollBackFor', { name }) : undefined"
        :aria-controls="scrollID"
        :aria-disabled="!canScrollBack"
        @click="scroll(-1)"
      >
        {{ t('dataTable.scrollBack') }}
      </Button>
      <Button
        type="text"
        size="small"
        :aria-label="name ? t('dataTable.scrollForwardFor', { name }) : undefined"
        :aria-controls="scrollID"
        :aria-disabled="!canScrollForward"
        @click="scroll(1)"
      >
        {{ t('dataTable.scrollForward') }}
      </Button>
    </div>
    <slot />
  </div>
</template>

<style scoped>
@media (hover: hover) and (pointer: fine) {
  .table-scroll-controls:not(:focus-within) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    padding: 0;
  }
}
.table-scroll-controls {
  flex: none;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 8px 12px;
  color: var(--color-text-2);
  font-size: 13px;
}
:deep(.table-action-column .arco-table-column-handle) {
  display: none;
}
:deep(.arco-table-content:focus-visible) {
  outline-offset: -2px;
}
</style>
