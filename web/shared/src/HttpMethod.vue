<script setup lang="ts">
defineProps<{ method: string }>()
const colors: Record<string, string> = {
  GET: 'green-8',
  POST: 'blue-8',
  PUT: 'orange-8',
  PATCH: 'purple-8',
  DELETE: 'red-7',
  HEAD: 'cyan-9',
}
</script>
<template>
  <code
    class="method"
    :style="{
      color: colors[method] ? 'rgb(var(--' + colors[method] + '))' : 'var(--color-text-2)',
    }"
    >{{ method }}</code
  >
</template>
<style scoped>
.method {
  font-size: 12px;
  font-weight: 400;
  line-height: 18px;
}
</style>
