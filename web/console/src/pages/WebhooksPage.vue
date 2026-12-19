<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import type { PageHeading } from '../../../shared/src/pageData'
import InboundEndpoints from '../InboundEndpoints.vue'
import EventTypes from '../EventTypes.vue'
import EventEndpoints from '../EventEndpoints.vue'
defineProps<{ heading: PageHeading; section: string }>()
const child = ref<{ canLeave: () => Promise<boolean>; hasUnsaved?: () => boolean }>()
function beforeUnload(event: BeforeUnloadEvent) {
  if (child.value?.hasUnsaved?.()) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
defineExpose({ canLeave: () => child.value?.canLeave() ?? true })
</script>
<template>
  <EventTypes
    v-if="section === 'event-types'"
    ref="child"
    :heading="heading"
  />
  <EventEndpoints
    v-else-if="section === 'event-endpoints' || section === 'event-deliveries'"
    ref="child"
    :heading="heading"
    :history="section === 'event-deliveries'"
  />
  <InboundEndpoints
    v-else
    ref="child"
    :heading="heading"
    :history="section === 'inbound-receipts'"
  />
</template>
