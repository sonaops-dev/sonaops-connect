<script setup lang="ts">
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; selected: string }>()
import DebugPanel from '../DebugPanel.vue'
import type { APIRoute } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const { data: apis, busy, error, refresh } = usePageData(() => portal.list<APIRoute>('catalog'), [])
</script>

<template>
  <PageView :title="props.heading.title" :description="props.heading.description" :busy="busy" :error="error">
    <DebugPanel :catalog="apis" :selected="props.selected" />
  </PageView>
</template>
