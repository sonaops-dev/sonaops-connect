<script setup lang="ts">
import { Empty } from '@arco-design/web-vue'
import emptyDataImage from './assets/empty-data.png'

defineProps<{ title?: string; detail?: string }>()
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
    <template
      v-if="title || detail || $slots.default"
      #default
    >
      <p
        v-if="title"
        class="empty-title"
      >
        {{ title }}
      </p>
      <p
        v-if="detail"
        class="empty-detail"
      >
        {{ detail }}
      </p>
      <slot />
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
  margin: 0;
}
.empty-detail {
  margin: 4px 0 8px;
}
</style>
