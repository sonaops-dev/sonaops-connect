<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { computed, inject, ref, watch } from 'vue'
import { t } from './locale'
import { pageRefreshKey } from './pageVisibility'

const props = defineProps<{ disabled?: boolean }>()
const context = inject(pageRefreshKey, undefined)
const button = ref<InstanceType<typeof Button>>()
const visible = computed(() => !!context && context.status.value !== 'ready')
const waiting = computed(
  () => context?.status.value === 'refreshing' || context?.status.value === 'initial-loading',
)
function retry() {
  if (!context || waiting.value || props.disabled) return
  void context.retry()
}
watch(
  () => context?.status.value,
  (next) => {
    if (next !== 'ready') return
    const element = button.value?.$el as HTMLElement | undefined
    if (element && document.activeElement === element)
      element.closest<HTMLElement>('[role="dialog"]')?.focus()
  },
  { flush: 'sync' },
)
</script>

<template>
  <div
    v-if="visible"
    class="page-refresh-notice"
    role="status"
  >
    <span>{{ t(waiting ? 'pageView.refreshing' : 'pageView.retryPageHelp') }}</span>
    <Button
      ref="button"
      html-type="button"
      :aria-disabled="waiting || disabled"
      @click="retry"
    >
      {{ t('pageView.retryPage') }}
    </Button>
  </div>
</template>

<style scoped>
.page-refresh-notice {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
  color: var(--color-text-1);
  background: var(--color-fill-1);
}
.page-refresh-notice .arco-btn[aria-disabled='true'] {
  opacity: 0.55;
  cursor: default;
}
</style>
