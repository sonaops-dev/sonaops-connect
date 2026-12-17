<script setup lang="ts">
import { Card, Skeleton, SkeletonLine } from '@arco-design/web-vue'
import { onScopeDispose } from 'vue'
import { t } from './locale'
import { beginWorkspaceLoad } from './workspaceLoading'

onScopeDispose(beginWorkspaceLoad())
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
        :rows="5"
        :line-height="16"
        :line-spacing="18"
      />
    </Skeleton>
  </Card>
</template>

<style scoped>
.page-skeleton {
  animation: show-page-skeleton 120ms ease-out 180ms both;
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
