<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import PageView from '../../../shared/src/PageView.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { Alert, Button } from '@arco-design/web-vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; selected: string }>()
const emit = defineEmits<{ navigate: [name: string]; selectApi: [id: string] }>()
import DebugPanel from '../DebugPanel.vue'
import type { Application, PublicAPI } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const hadPanel = ref(false)
const { data, busy, error, status, refresh } = usePageData(
  async () => {
    const [catalog, applications] = await Promise.all([
      portal.list<PublicAPI>('catalog'),
      portal.list<Application>('applications'),
    ])
    const supported = catalog.filter((api) => !api.websocket_policy)
    return { catalog: supported, applications }
  },
  { catalog: [], applications: [] },
)
providePageVisibility(status, refresh)
watch(data, (value) => {
  if (value.catalog.length) hadPanel.value = true
})
const panel = useTemplateRef('panel')
function canLeave() {
  return panel.value?.canLeave() ?? true
}
function canChangeSelection(id: string) {
  return panel.value?.canChangeSelection(id) ?? true
}
function clearSelection() {
  if (canChangeSelection('')) emit('selectApi', '')
}
defineExpose({ canLeave, canChangeSelection })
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
    :load-status="status"
    :load-error="error"
    :reload="refresh"
    :reload-busy="busy"
  >
    <Alert
      v-if="
        status === 'ready' &&
        props.selected &&
        !data.catalog.some((api) => api.id === props.selected)
      "
      type="warning"
      class="selection-notice"
    >
      {{ t('debug.selectionUnavailable') }}
      <Button
        type="text"
        @click="clearSelection"
        >{{ t('debug.chooseAnotherApi') }}</Button
      >
    </Alert>
    <DebugPanel
      v-if="data.catalog.length || hadPanel"
      ref="panel"
      :catalog="data.catalog"
      :applications="data.applications"
      :data-ready="status === 'ready'"
      :selected="props.selected"
      @select-api="emit('selectApi', $event)"
    />
    <section
      v-else-if="status === 'ready'"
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
