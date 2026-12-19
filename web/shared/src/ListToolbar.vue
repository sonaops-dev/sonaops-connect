<script setup lang="ts">
defineProps<{ as?: 'form' }>()
</script>
<template>
  <component
    :is="as || 'div'"
    class="list-toolbar"
  >
    <div class="list-toolbar__filters"><slot /></div>
    <div
      v-if="$slots.advanced"
      class="list-toolbar__filters"
    >
      <slot name="advanced" />
    </div>
  </component>
</template>
