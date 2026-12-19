<script setup lang="ts">
defineProps<{ as?: 'form' }>()
</script>
<template>
  <component
    :is="as || 'div'"
    class="toolbar list-toolbar"
  >
    <div class="list-toolbar__filters"><slot /></div>
  </component>
</template>
