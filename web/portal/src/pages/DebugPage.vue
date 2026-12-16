<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; selected: string }>()
import DebugPanel from '../DebugPanel.vue'
import type { Application, PublicAPI } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const { data, busy, error, refresh } = usePageData(
  async () => {
    const [catalog, applications] = await Promise.all([
      portal.list<PublicAPI>('catalog'),
      portal.list<Application>('applications'),
    ])
    return { catalog: catalog.filter((api) => !api.websocket_policy), applications }
  },
  { catalog: [], applications: [] },
)
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <DebugPanel
      v-if="data.catalog.length"
      :catalog="data.catalog"
      :applications="data.applications"
      :selected="props.selected"
    />
    <section
      v-else
      class="panel"
    >
      <EmptyState
        :title="t('catalog.noAvailableApis')"
        :detail="t('debug.contactYourPlatformAdministratorToGrantAccessBefore')"
      />
    </section>
  </PageView>
</template>
