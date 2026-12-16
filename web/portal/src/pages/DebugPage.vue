<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { Alert, Button } from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; selected: string }>()
const emit = defineEmits<{ navigate: [name: string]; selectApi: [id: string] }>()
import DebugPanel from '../DebugPanel.vue'
import type { Application, PublicAPI } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const loaded = ref(false)
const hadPanel = ref(false)
const { data, busy, error, refresh } = usePageData(
  async () => {
    const [catalog, applications] = await Promise.all([
      portal.list<PublicAPI>('catalog'),
      portal.list<Application>('applications'),
    ])
    const supported = catalog.filter((api) => !api.websocket_policy)
    loaded.value = true
    if (supported.length) hadPanel.value = true
    return { catalog: supported, applications }
  },
  { catalog: [], applications: [] },
)
const panel = useTemplateRef('panel')
function canLeave() {
  return panel.value?.canLeave() ?? true
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (panel.value?.hasWork()) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy && !loaded"
    :load-error="loaded ? undefined : error"
    :error="loaded ? error : undefined"
  >
    <template #actions>
      <Button
        :aria-label="t('pageView.refresh')"
        :loading="busy"
        @click="refresh"
        ><IconRefresh
      /></Button>
    </template>
    <Alert
      v-if="
        loaded && !error && props.selected && !data.catalog.some((api) => api.id === props.selected)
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
      v-if="data.catalog.length || hadPanel"
      ref="panel"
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
