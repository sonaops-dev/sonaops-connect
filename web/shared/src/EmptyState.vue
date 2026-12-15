<script setup lang="ts">
import { Inbox } from '@lucide/vue'
defineProps<{ title: string; detail?: string }>()
</script>

<template>
  <div class="empty-state">
    <div class="empty-icon"><Inbox :size="24" :stroke-width="1.6" /></div>
    <strong>{{ title }}</strong>
    <p v-if="detail">{{ detail }}</p>
    <slot />
  </div>
</template>
