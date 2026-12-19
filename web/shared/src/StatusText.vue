<script setup lang="ts">
import { Badge } from '@arco-design/web-vue'

defineProps<{
  status: NonNullable<InstanceType<typeof Badge>['$props']['status']>
  text: string
}>()
</script>

<template>
  <span class="status-text"
    ><Badge
      :status="status"
      aria-hidden="true"
    />{{ text }}</span
  >
</template>

<style scoped>
.status-text {
  color: var(--color-text-2);
  font-size: 14px;
  font-weight: 400;
  line-height: 22px;
}
.status-text > :first-child {
  margin-inline-end: 8px;
  vertical-align: middle;
}
</style>
