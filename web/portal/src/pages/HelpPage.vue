<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed, ref } from 'vue'
import { Select } from '@arco-design/web-vue'
import AccessCheck from '../AccessCheck.vue'
import type { PublicAPI, Application } from '../../../shared/src/api'
import { portal } from '../portalAPI'
import CatalogCallExample from '../CatalogCallExample.vue'
import { usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { request } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import type { PlatformBrand } from '../../../shared/src/usePlatform'
const { data, busy, error, refresh, status } = usePageData(
  async () => {
    const settings = await request<PlatformBrand>('/platform')
    const discovery = await request<{ token_endpoint: string }>('/.well-known/openid-configuration')
    if (typeof discovery.token_endpoint !== 'string' || !discovery.token_endpoint) {
      throw new Error(t('help.tokenEndpointUnavailable'))
    }
    const [apis, applications] = await Promise.all([
      portal.list<PublicAPI>('catalog'),
      portal.list<Application>('applications'),
    ])
    return {
      settings,
      applications,
      tokenEndpoint: discovery.token_endpoint,
      apis,
    }
  },
  {
    settings: { title: '', support_email: '' },
    tokenEndpoint: '',
    apis: [] as PublicAPI[],
    applications: [] as Application[],
  },
)
providePageVisibility(status, refresh)
const selection = ref<string>()
const selected = computed(
  () => data.value.apis.find((a) => a.id === selection.value) ?? data.value.apis[0],
)
const appID = ref<string>()
const app = computed(
  () =>
    data.value.applications.find((a) => a.id === appID.value) ??
    data.value.applications.find(
      (a) => selected.value?.id && a.api_ids?.includes(selected.value.id),
    ) ??
    data.value.applications[0],
)
const settings = computed(() => data.value.settings)
const tokenEndpoint = computed(() => data.value.tokenEndpoint)
const command = computed(() => {
  const endpoint = "'" + tokenEndpoint.value.replaceAll("'", "'\"'\"'") + "'"
  return `curl --user "$APP_KEY" \\\n  --data 'grant_type=client_credentials' \\\n  ${endpoint}`
})
</script>

<template>
  <PageView
    :title="props.heading.title"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <section class="panel padded guide">
      <h2>{{ t('help.1GetAnApplicationToken') }}</h2>
      <p>
        {{
          t('help.clientCredentials', {
            grant: 'grant_type=client_credentials',
            token: 'access_token',
          })
        }}
      </p>
      <p>{{ t('help.appKeyPrompt') }}</p>
      <pre
        v-if="status === 'ready'"
        class="code-block"
        >{{ command }}</pre
      >
      <p v-else>{{ t('help.waitForCurrentEndpoint') }}</p>
      <h2>{{ t('help.2CallAnAuthorizedApi') }}</h2>
      <p>{{ t('help.addTheHeaderBelowWithYourAccessToken') }}</p>
      <pre class="code-block">Authorization: Bearer ACCESS_TOKEN</pre>
      <template v-if="status === 'ready' && selected">
        <Select
          :model-value="selected.id"
          :aria-label="t('catalog.callExample')"
          allow-search
          :options="
            data.apis.map((api) => ({
              value: api.id,
              label: api.name + ' · ' + api.method + ' ' + api.path,
            }))
          "
          @change="(value) => (selection = String(value))"
        />
        <h3>{{ t('help.check.title') }}</h3>
        <p>{{ t('help.check.scope') }}</p>
        <template v-if="app">
          <Select
            :model-value="app.id"
            :aria-label="t('help.check.title')"
            allow-search
            :options="data.applications.map((a) => ({ label: a.name, value: a.id }))"
            @change="(value) => (appID = String(value))"
          />
          <AccessCheck
            :key="app.id"
            :app="app"
            :api="selected"
          />
        </template>
        <p v-else>{{ t('help.check.empty') }}</p>
        <CatalogCallExample :api="selected" />
      </template>
      <p v-else-if="status === 'ready'">{{ t('help.noVisibleExamples') }}</p>
      <h2>{{ t('help.3TroubleshootRequests') }}</h2>
      <p>{{ t('help.troubleshooting', { header: 'request_id' }) }}</p>
      <p v-if="settings.support_email">
        {{ t('settings.supportEmail') }}
        <a :href="'mailto:' + settings.support_email">{{ settings.support_email }}</a>
      </p>
    </section>
  </PageView>
</template>
<style scoped>
.guide {
  display: grid;
  gap: 11px;
}
.guide h2:not(:first-child) {
  margin-top: 15px;
}
</style>
