<script setup lang="ts">
import { Card, Skeleton, SkeletonLine } from '@arco-design/web-vue'
import { t } from './locale'
</script>

<template>
  <Card
    :bordered="false"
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
