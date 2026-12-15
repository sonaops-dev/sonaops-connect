<script setup lang="ts">
import CallLogs from '../../../shared/src/CallLogs.vue'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
</script>

<template>
  <PageView :title="props.heading.title" :description="props.heading.description">
    <CallLogs endpoint="/manage/portal/logs" />
  </PageView>
</template>
