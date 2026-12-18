<script setup lang="ts">
import { Card, Skeleton, SkeletonLine } from '@arco-design/web-vue'
import { t } from './locale'

defineProps<{ layout?: 'list' | 'editor' }>()
</script>

<template>
  <Card
    :bordered="false"
    class="page-skeleton"
    role="status"
    :aria-label="t('common.loading')"
  >
    <Skeleton aria-hidden="true">
      <SkeletonLine
        :rows="1"
        :line-height="32"
        :widths="['36%']" />
      <div class="skeleton-body">
        <SkeletonLine
          :rows="layout === 'list' ? 7 : 4"
          :line-height="layout === 'list' ? 20 : 32"
          :line-spacing="layout === 'list' ? 32 : 24"
          :widths="layout === 'list' ? ['100%'] : ['72%', '100%', '64%', '72%']"
        /></div
    ></Skeleton>
  </Card>
</template>

<style scoped>
.page-skeleton {
  animation: show-page-skeleton 120ms ease-out 180ms both;
}

.skeleton-body {
  margin-top: 24px;
}
@keyframes show-page-skeleton {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
  }
}
</style>
