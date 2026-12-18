<script setup lang="ts">
import CallLogs from '../../../shared/src/CallLogs.vue'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
</script>

<template>
  <PageView
    layout="list"
    :title="props.heading.title"
    :description="props.heading.description"
  >
    <CallLogs
      :key="props.params.toString()"
      :params="props.params"
      endpoint="/manage/portal/logs"
    />
  </PageView>
</template>
