<script setup lang="ts">
defineProps<{ method: string }>()
const colors: Record<string, string> = {
  GET: 'green',
  POST: 'blue',
  PUT: 'orange',
  PATCH: 'purple',
  DELETE: 'red',
  HEAD: 'cyan',
}
</script>
<template>
  <code
    class="method"
    :style="{
      color: colors[method] ? 'rgb(var(--' + colors[method] + '-7))' : 'var(--color-text-2)',
    }"
    >{{ method }}</code
  >
</template>
<style scoped>
.method {
  font-size: 12px;
  font-weight: 600;
  line-height: 18px;
}
</style>
