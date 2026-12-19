<script setup lang="ts">
import { Empty } from '@arco-design/web-vue'
import emptyDataImage from './assets/empty-data.png'
import { t } from './locale'

defineProps<{ description?: string }>()

defineOptions({ inheritAttrs: false })
</script>

<template>
  <Empty class="empty-state">
    <template #image>
      <img
        :src="emptyDataImage"
        alt=""
        width="60"
        height="60"
      />
    </template>
    <template #default>
      <p class="empty-title">{{ description || t('common.noData') }}</p>
      <div
        v-if="$slots.default"
        class="empty-actions"
      >
        <slot />
      </div>
    </template>
  </Empty>
</template>

<style scoped>
.arco-empty.empty-state {
  padding: 36px 16px;
}
.empty-state :deep(.arco-empty-image) {
  margin-bottom: 12px;
}
.empty-state :deep(.arco-empty-image img) {
  display: block;
  width: 60px;
  height: 60px;
  margin-inline: auto;
}
.empty-title {
  color: var(--color-text-2);
  margin: 0;
}
.empty-actions {
  margin-top: 8px;
}
</style>
