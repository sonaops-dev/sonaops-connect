<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { Alert, Button } from '@arco-design/web-vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; selected: string }>()
const emit = defineEmits<{ navigate: [name: string]; selectApi: [id: string] }>()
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
    :load-error="error"
    :reload="refresh"
  >
    <Alert
      v-if="
        !busy && !error && props.selected && !data.catalog.some((api) => api.id === props.selected)
      "
      type="warning"
      class="selection-notice"
    >
      {{ t('debug.selectionUnavailable') }}
      <Button
        type="text"
        @click="emit('selectApi', '')"
        >{{ t('debug.chooseAnotherApi') }}</Button
      >
    </Alert>
    <DebugPanel
      v-if="data.catalog.length"
      :catalog="data.catalog"
      :applications="data.applications"
      :selected="props.selected"
      @select-api="emit('selectApi', $event)"
    />
    <section
      v-else-if="!busy && !error"
      class="panel"
    >
      <EmptyState
        :title="t('catalog.noAvailableApis')"
        :detail="t('debug.contactYourPlatformAdministratorToGrantAccessBefore')"
        ><Button
          type="primary"
          @click="emit('navigate', 'catalog')"
          >{{ t('portal.apiDocumentation') }}</Button
        ></EmptyState
      >
    </section>
  </PageView>
</template>

<style scoped>
.selection-notice {
  margin-bottom: 16px;
}
</style>
