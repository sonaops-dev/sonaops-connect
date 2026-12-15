<script setup lang="ts">
import { Empty } from '@arco-design/web-vue'
defineProps<{ title: string; detail?: string }>()
</script>

<template>
  <Empty class="empty-state">
    <strong>{{ title }}</strong><p v-if="detail">{{ detail }}</p>
    <slot />
  </Empty>
</template>
