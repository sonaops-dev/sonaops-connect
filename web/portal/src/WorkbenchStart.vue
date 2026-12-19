<script setup lang="ts">
import { computed, ref } from 'vue'
import { Alert, Button, Select, Step, Steps } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import CatalogCallExample from './CatalogCallExample.vue'
import type { PublishedAPI, WorkbenchApplication } from './workbench'

const props = defineProps<{
  applications: WorkbenchApplication[]
  catalog: PublishedAPI[]
  supportEmail: string
  connected: boolean
  ready: boolean
}>()
const emit = defineEmits<{
  navigate: [name: string, params?: URLSearchParams]
}>()
const enabled = computed(() =>
  props.applications
    .filter((app) => app.enabled)
    .sort((a, b) => Number(b.has_credentials) - Number(a.has_credentials)),
)
const scoped = computed(() => {
  const ids = new Set(enabled.value.flatMap((app) => app.api_ids))
  return props.catalog.filter((api) => ids.has(api.id))
})
const state = computed(() => {
  if (!props.catalog.length) return 'unavailable'
  if (!props.applications.length) return 'create'
  if (!enabled.value.length) return 'disabled'
  if (!scoped.value.length) return 'scope'
  return 'request'
})
const blocked = computed(() => state.value === 'unavailable' || state.value === 'disabled')
const firstCallUnconfirmed = computed(
  () => !props.connected && state.value === 'request' && !!app.value?.has_credentials,
)
const help = computed(() => {
  if (state.value === 'unavailable') return t('workbenchStart.noApisAvailableForThisAccount')
  if (state.value === 'disabled') return t('workbenchStart.applicationsDisabled')
  if (state.value === 'scope') return t('workbenchStart.chooseApisForYourApplication')
  if (state.value === 'request' && !app.value?.has_credentials)
    return t('workbenchStart.createApplicationCredentials')
  if (firstCallUnconfirmed.value) return t('workbenchStart.firstCallUnconfirmed')
  return props.connected ? t('portal.gettingStarted') : t('portal.onboardingTitle')
})
const choices = computed(() => (state.value === 'create' ? props.catalog : scoped.value))
const selection = ref('')
const example = computed(() => {
  const selected = choices.value.find((api) => api.id === selection.value)
  if (selected) return selected
  const ready = new Set(
    enabled.value.filter((item) => item.has_credentials).flatMap((item) => item.api_ids),
  )
  return choices.value.find((api) => ready.has(api.id)) ?? choices.value[0]
})
const app = computed(() =>
  enabled.value.find((item) => example.value && item.api_ids.includes(example.value.id)),
)
function go(page: 'debug' | 'catalog') {
  const api = example.value
  if (!api || (page === 'debug' && (!props.ready || !app.value))) return
  const query = new URLSearchParams({ api: api.id })
  if (app.value) query.set('application_id', app.value.id)
  emit('navigate', page, query)
}
function configure(tab: 'scope' | 'credentials') {
  const target = tab === 'scope' ? enabled.value[0] : app.value
  if (target)
    emit('navigate', 'applications', new URLSearchParams({ application_id: target.id, tab }))
}
function openRequestLogs() {
  if (app.value) emit('navigate', 'logs', new URLSearchParams({ application_id: app.value.id }))
}
</script>

<template>
  <section
    class="start"
    :class="{ guide: !connected && example }"
  >
    <div
      v-if="!connected || !example || !app?.has_credentials"
      class="guidance"
    >
      <h2>{{ help }}</h2>
      <template v-if="blocked">
        <p>
          {{
            state === 'disabled'
              ? t('workbenchStart.enableAppHelp')
              : t('workbenchStart.publishApiHelp')
          }}
        </p>
        <a
          v-if="supportEmail"
          :href="'mailto:' + supportEmail"
          >{{ supportEmail }}</a
        >
      </template>
      <template v-else>
        <p v-if="firstCallUnconfirmed">{{ t('workbenchStart.firstCallNext') }}</p>
        <Steps
          v-if="!connected"
          direction="vertical"
          size="small"
          :current="state === 'create' ? 1 : state === 'scope' ? 2 : app?.has_credentials ? 4 : 3"
        >
          <Step :title="t('applications.createApplication')" />
          <Step :title="t('workbenchStart.chooseAllowedApis')" />
          <Step :title="t('workbenchStart.credentialsStep')" />
          <Step
            :title="t('workbenchStart.getTokenSendYourFirstRequest')"
            :description="t('workbenchStart.tokenHelp')"
          />
        </Steps>
        <div class="action-row">
          <Button
            v-if="state === 'create'"
            type="primary"
            :disabled="!ready"
            @click="emit('navigate', 'create-application')"
            >{{ t('applications.createApplication') }}</Button
          >
          <Button
            v-else-if="state === 'scope'"
            type="primary"
            :disabled="!ready"
            @click="configure('scope')"
            >{{ t('portalCreate.editScope') }}</Button
          >
          <Button
            v-else
            :type="app?.has_credentials ? 'secondary' : 'primary'"
            :disabled="!ready"
            @click="configure('credentials')"
            >{{ t('credentialsDialog.applicationCredentials') }}</Button
          >
          <Button
            v-if="firstCallUnconfirmed"
            type="text"
            @click="openRequestLogs"
            >{{ t('overviewConsole.viewLogs') }}</Button
          >
          <Button
            type="text"
            @click="emit('navigate', 'help')"
            >{{ t('workbenchStart.tokenGuide') }}</Button
          >
        </div>
      </template>
    </div>
    <div
      v-if="example"
      class="sample"
    >
      <div class="sample-title">
        <h2>{{ t('workbenchStart.exampleRequest') }}</h2>
        <Button
          type="text"
          @click="go('catalog')"
          >{{ t('portal.apiDocumentation') }}</Button
        >
      </div>
      <Select
        v-if="choices.length > 1"
        :model-value="example.id"
        allow-search
        aria-label="API"
        :options="
          choices.map((api) => ({
            value: api.id,
            label: api.name + ' · ' + api.method + ' ' + api.path,
          }))
        "
        @change="selection = String($event)"
      />
      <span v-else>{{ example.name }}</span>
      <CatalogCallExample
        :api="example"
        :compact="connected"
      />
      <Alert
        v-if="!['GET', 'HEAD'].includes(example.method)"
        type="warning"
      >
        {{ t('workbenchStart.mutationWarning') }}
      </Alert>
      <div
        v-if="app"
        class="action-row"
      >
        <Button
          v-if="app.has_credentials"
          :type="connected ? 'secondary' : 'primary'"
          :disabled="!ready"
          @click="go('debug')"
          >{{ t('catalog.openDebugger') }}</Button
        >
        <span class="context">{{ t('common.application') }} · {{ app.name }}</span>
      </div>
    </div>
  </section>
</template>

<style scoped>
.start {
  display: grid;
  gap: var(--overview-gap);
  align-content: start;
  min-width: 0;
  background: var(--color-bg-2);
  border-radius: var(--overview-radius);
  padding: var(--overview-padding);
  overflow-wrap: anywhere;
}
.guidance,
.sample {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-content: start;
  gap: 12px;
  min-width: 0;
}
.guidance {
  gap: 8px;
}
.sample-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
p,
.context {
  color: var(--color-text-2);
  line-height: 22px;
  margin: 0;
}
@container overview (min-width: 840px) {
  .guide {
    grid-template-columns: minmax(280px, 2fr) minmax(0, 3fr);
  }
}
</style>
