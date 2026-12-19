<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { computed, watch } from 'vue'
import { Alert, Button, Select } from '@arco-design/web-vue'
import {
  IconRight,
  IconBook,
  IconPlayArrow,
  IconThunderbolt,
  IconHistory,
  IconApps,
} from '@arco-design/web-vue/es/icon'
import { locale, t } from '../../../shared/src/locale'
import { timestamp, type PublicAPI } from '../../../shared/src/api'
import { usePageData, type PageHeading } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { period, rate, type Metric, type Period } from '../../../shared/src/overview'
import OverviewShell from '../../../shared/src/OverviewShell.vue'
import OverviewTrend from '../../../shared/src/OverviewTrend.vue'
import OverviewMetrics from '../../../shared/src/OverviewMetrics.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import HttpMethod from '../../../shared/src/HttpMethod.vue'
import WorkbenchStart from '../WorkbenchStart.vue'
import { portal } from '../portalAPI'
import { advice, priority, type Workbench, type PublishedAPI } from '../workbench'

const props = defineProps<{ heading: PageHeading; params: URLSearchParams; supportEmail: string }>()
const emit = defineEmits<{ navigate: [name: string, params?: URLSearchParams] }>()
const query = computed(() => ({
  range: period(props.params),
  application: props.params.get('application_id') ?? '',
}))
function parameters(range: Period, app: string) {
  const params = new URLSearchParams({ range })
  if (app) params.set('application_id', app)
  return params
}
function apply(range: Period, app: string) {
  emit('navigate', 'overview', parameters(range, app))
}
const summary = usePageData(async () => {
  const filters = query.value
  const params = parameters(filters.range, filters.application)
  const overview = await portal.get<Workbench>('overview?' + params)
  return { overview, filters }
}, undefined)
const examples = usePageData(async () => {
  const apis = await portal.list<PublicAPI>('catalog')
  return apis
    .filter((api): api is PublishedAPI => !!api.id)
    .sort((a, b) => priority(a) - priority(b))
}, undefined)

const { data } = summary
const restricted = computed(() => ['unauthenticated', 'forbidden'].includes(examples.status.value))
const status = computed(() => {
  if (restricted.value) return examples.status.value
  if (
    summary.status.value === 'ready' &&
    !data.value?.overview.first_success_at &&
    examples.status.value === 'initial-loading'
  )
    return 'initial-loading'
  return summary.status.value
})
const error = computed(() => (restricted.value ? examples.error.value : summary.error.value))
const busy = computed(() => summary.busy.value || examples.busy.value)
const catalogError = computed(() => ['initial-error', 'stale'].includes(examples.status.value))
const catalogLoaded = computed(() => ['ready', 'refreshing'].includes(examples.status.value))
const ready = computed(() => status.value === 'ready' && examples.status.value === 'ready')
function refresh() {
  return Promise.all([summary.refresh(), examples.refresh()])
}
function refreshInBackground() {
  return Promise.all([summary.refreshInBackground(), examples.refreshInBackground()])
}
providePageVisibility(status, refresh)
watch(query, refresh)

const visible = computed(() => ['ready', 'refreshing', 'stale'].includes(status.value))
const overview = computed(() => (visible.value ? data.value?.overview : undefined))
const filters = computed(() => (overview.value && data.value ? data.value.filters : query.value))
const traffic = computed(() => overview.value && !overview.value.unavailable.includes('traffic'))
const connected = computed(() => !!overview.value?.first_success_at)
const apps = computed(() => overview.value?.applications ?? [])
const shownApps = computed(() =>
  filters.value.application
    ? apps.value.filter((app) => app.id === filters.value.application)
    : apps.value,
)
const hasAccess = computed(
  () =>
    connected.value &&
    shownApps.value.some((app) => app.enabled && app.has_credentials && app.api_ids.length > 0),
)
const catalog = computed(() => (catalogLoaded.value ? (examples.data.value ?? []) : []))
const metrics = computed<Metric[]>(() => {
  const info = overview.value
  if (!info) return []
  return [
    { kind: 'apps', label: t('portal.myApplications'), value: apps.value.length },
    { kind: 'apis', label: t('overview.availableApis'), value: info.apis },
    {
      kind: 'volume',
      label: t('overviewPortal.requests'),
      value: traffic.value ? info.total : '-',
      current: info.total,
      previous: traffic.value && info.comparison_complete ? info.previous.total : undefined,
    },
    {
      kind: 'rate',
      label: t('overviewConsole.successRate'),
      value: traffic.value ? rate(info.success, info.total) : '-',
      current: info.total ? (100 * info.success) / info.total : null,
      previous:
        !traffic.value || !info.comparison_complete
          ? undefined
          : info.previous.total
            ? (100 * info.previous.success) / info.previous.total
            : null,
      points: true,
    },
  ]
})
const debugActions = computed(() => {
  const byApp = new Map<string, string>()
  const byAPI = new Map<string, string>()
  const published = new Map(catalog.value.map((item, index) => [item.id, index]))
  for (const app of shownApps.value) {
    if (!app.enabled) continue
    let rank = Infinity
    for (const id of app.api_ids) {
      const position = published.get(id)
      if (position === undefined) continue
      if (position < rank) {
        byApp.set(app.id, id)
        rank = position
      }
      if (!byAPI.has(id) || app.has_credentials) byAPI.set(id, app.id)
    }
  }
  return { byApp, byAPI }
})
const recentAPIs = computed(() => {
  if (!catalogLoaded.value) return overview.value?.top_apis ?? []
  const ids = new Set(catalog.value.map((api) => api.id))
  return overview.value?.top_apis.filter((item) => ids.has(item.id)) ?? []
})
function navigate(name: string, params?: URLSearchParams) {
  emit('navigate', name, params)
}
function debug(app?: string, api?: string) {
  if (!ready.value || !app || !api) return
  navigate('debug', new URLSearchParams({ api, application_id: app }))
}
function documentAPI(api: string) {
  const params = new URLSearchParams({ api })
  const app = debugActions.value.byAPI.get(api)
  if (app) params.set('application_id', app)
  navigate('catalog', params)
}
function failureLogs(request?: { request_id: string; application_id: string; api_id: string }) {
  if (!overview.value) return
  const { from, to } = overview.value
  const params = new URLSearchParams({ from, to, result_group: 'unsuccessful' })
  const app = request?.application_id || filters.value.application
  if (app) params.set('application_id', app)
  if (request) {
    params.set('request_id', request.request_id)
    params.set('api_id', request.api_id)
  }
  navigate('logs', params)
}
const applicationColumns = computed(() => [
  t('common.application'),
  t('common.status'),
  t('overviewPortal.grantedApis'),
  t('overviewPortal.requests'),
  t('overviewConsole.successRate'),
  t('overviewPortal.lastRequest'),
  t('common.actions'),
])
</script>

<template>
  <OverviewShell
    :title="heading.title"
    :range="filters.range"
    :updated="overview?.to"
    :status="status"
    :error="error"
    :busy="busy"
    @range="apply($event, filters.application)"
    @refresh="refresh"
    @auto="refreshInBackground"
  >
    <template #filters>
      <Select
        v-if="apps.length > 1"
        class="app-select"
        allow-search
        :aria-label="t('common.application')"
        :disabled="busy"
        :model-value="filters.application"
        :options="[
          { value: '', label: t('overviewPortal.allApplications') },
          ...apps.map((app) => ({ value: app.id, label: app.name })),
        ]"
        @change="apply(filters.range, String($event))"
      />
      <Button
        v-else-if="query.application && !busy && !overview"
        @click="apply(filters.range, '')"
      >
        {{ t('overviewPortal.viewAllApplications') }}
      </Button>
    </template>
    <template v-if="overview">
      <Alert
        v-if="overview.unavailable.length"
        type="warning"
      >
        {{ t('overviewPortal.partialStatistics') }}
        <template #action
          ><Button
            type="text"
            :disabled="busy"
            @click="summary.refresh"
            >{{ t('pageView.retryPage') }}</Button
          ></template
        >
      </Alert>
      <Alert
        v-if="catalogError"
        type="warning"
      >
        {{ t('overviewPortal.catalogUnavailable') }}
        <template #action
          ><Button
            type="text"
            :disabled="busy"
            @click="examples.refresh"
            >{{ t('pageView.retryPage') }}</Button
          ></template
        >
      </Alert>
      <OverviewMetrics
        v-if="connected"
        :items="metrics"
      />
      <Alert
        v-if="connected && traffic && !overview.comparison_complete"
        type="warning"
        >{{ t('overview.retainedFrom', { available: timestamp(overview.retained_from) }) }}</Alert
      >
      <small v-if="connected && filters.application">{{
        t('overviewPortal.applicationFilterHint')
      }}</small>
      <div
        v-if="catalogLoaded || traffic"
        class="workbench"
      >
        <component
          :is="hasAccess ? 'details' : 'div'"
          v-if="catalogLoaded"
          class="start-panel"
        >
          <summary v-if="hasAccess">
            <span class="heading"><IconThunderbolt />{{ t('portal.gettingStarted') }}</span>
          </summary>
          <WorkbenchStart
            :connected="connected"
            :applications="shownApps"
            :catalog="catalog"
            :support-email="supportEmail"
            :ready="ready"
            @navigate="navigate"
          />
        </component>
        <div
          v-if="traffic && (connected || recentAPIs.length || overview.recent_failures.length)"
          class="activity"
        >
          <OverviewTrend
            v-if="connected && traffic"
            :data="overview"
          >
            <template #empty>
              <span>{{ t('overviewPortal.connectedWithoutTraffic') }}</span>
              <Button
                v-if="filters.range !== '7d'"
                @click="apply('7d', filters.application)"
                >{{ t('overviewPortal.viewLast7Days') }}</Button
              >
            </template>
          </OverviewTrend>
          <section
            v-if="traffic && overview.recent_failures.length"
            class="surface"
          >
            <header>
              <h2 class="heading">
                <IconHistory />{{ t('overviewPortal.recentUnsuccessfulRequests') }}
              </h2>
              <Button
                type="text"
                @click="failureLogs()"
                >{{ t('overviewConsole.viewLogs') }}<IconRight
              /></Button>
            </header>
            <ul class="requests">
              <li
                v-for="call in overview.recent_failures.slice(0, 3)"
                :key="call.request_id"
              >
                <header>
                  <span>{{ call.api_name || t('callLogs.unknownApi') }}</span>
                  <Button
                    type="text"
                    :aria-label="t('audit.viewRequestDetails', { id: call.request_id })"
                    @click="failureLogs(call)"
                    >{{ t('callLogs.requestDetails') }}<IconRight
                  /></Button>
                </header>
                <small>{{ call.application_name }} · {{ timestamp(call.occurred_at) }}</small>
                <div class="outcome">
                  <StatusText
                    :status="
                      call.category === 'errors'
                        ? 'danger'
                        : call.category === 'rejected'
                          ? 'warning'
                          : 'normal'
                    "
                    :text="t(`callLogs.outcome.${call.outcome}`)"
                  />
                  <span>{{ t(`callLogs.reason.${call.termination_reason}`) }}</span>
                </div>
                <code
                  >{{ call.status ? 'HTTP ' + call.status : '-' }} · {{ call.code || '-' }}</code
                >
                <span class="advice">{{ advice(call) }}</span>
              </li>
            </ul>
          </section>
          <section
            v-if="traffic && recentAPIs.length"
            class="surface favorites"
          >
            <header>
              <h2 class="heading"><IconBook />{{ t('overviewPortal.frequentlyUsedApis') }}</h2>
              <Button
                type="text"
                @click="navigate('catalog')"
                >{{ t('overviewPortal.allDocumentation') }}<IconRight
              /></Button>
            </header>
            <ul class="popular">
              <li
                v-for="item in recentAPIs"
                :key="item.id"
              >
                <div class="stack">
                  <span>{{ item.name }}</span>
                  <code><HttpMethod :method="item.method" /> {{ item.path }}</code>
                </div>
                <div class="usage">
                  <span>{{
                    t(
                      'overviewPortal.requestCount',
                      { count: item.total.toLocaleString(locale) },
                      item.total,
                    )
                  }}</span>
                  <span
                    >{{ t('overviewConsole.successRate') }}
                    {{ rate(item.success, item.total) }}</span
                  >
                </div>
                <div
                  v-if="item.total"
                  class="ratio"
                  aria-hidden="true"
                >
                  <i :style="{ width: (100 * item.success) / item.total + '%' }" />
                </div>
                <div class="action-row">
                  <Button
                    type="text"
                    :aria-label="t('portal.apiDocumentation') + ' · ' + item.name"
                    @click="documentAPI(item.id)"
                    >{{ t('overviewPortal.docs') }}</Button
                  >
                  <Button
                    v-if="debugActions.byAPI.has(item.id)"
                    type="text"
                    :disabled="!ready"
                    :aria-label="t('overviewPortal.debugApi', { name: item.name })"
                    @click="debug(debugActions.byAPI.get(item.id), item.id)"
                    ><template #icon><IconPlayArrow /></template
                    >{{ t('overviewPortal.debug') }}</Button
                  >
                </div>
              </li>
            </ul>
          </section>
        </div>
      </div>
      <section
        v-if="shownApps.length"
        class="surface"
      >
        <header>
          <h2 class="heading"><IconApps />{{ t('portal.myApplications') }}</h2>
          <Button
            type="text"
            @click="navigate('applications')"
            >{{ t('overviewPortal.manageApplications') }}</Button
          >
        </header>

        <DataTable
          :rows="shownApps"
          :columns="applicationColumns"
          :column-widths="[undefined, 108, 124, 104, 120, 202]"
          :action-column-width="100"
          :numeric-columns="[2, 3, 4]"
          :unpaginated="shownApps.length <= 10"
        >
          <template #default="{ row, column }">
            <a
              v-if="column === 0"
              :href="'#applications?application_id=' + row.id"
              >{{ row.name }}</a
            >
            <StatusText
              v-else-if="column === 1"
              :status="row.enabled ? 'success' : 'normal'"
              :text="row.enabled ? t('common.enabled') : t('common.disabled')"
            />
            <template v-else-if="column === 2">{{ row.apis }}</template>
            <template v-else-if="column === 3">{{
              traffic ? row.total.toLocaleString(locale) : '-'
            }}</template>
            <template v-else-if="column === 4">{{
              traffic ? rate(row.success, row.total) : '-'
            }}</template>
            <template v-else-if="column === 5">{{
              row.last_call_at ? timestamp(row.last_call_at) : '-'
            }}</template>
            <template v-else>
              <Button
                v-if="debugActions.byApp.has(row.id)"
                type="text"
                :disabled="!ready"
                :aria-label="t('overviewPortal.debugApi', { name: row.name })"
                @click="debug(row.id, debugActions.byApp.get(row.id))"
                >{{ t('overviewPortal.debug') }}</Button
              >
            </template>
          </template>
        </DataTable>
      </section>
    </template>
  </OverviewShell>
</template>

<style scoped>
.workbench,
.activity {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-items: start;
  gap: var(--overview-gap);
}
details.start-panel {
  order: 1;
  background: var(--color-bg-2);
  border-radius: var(--overview-radius);
}
.start-panel summary {
  cursor: pointer;
  color: rgb(var(--primary-6));
  line-height: 24px;
}
.heading,
.outcome,
.usage {
  display: flex;
  align-items: center;
  gap: 8px;
}
.heading svg {
  color: rgb(var(--primary-6));
}
.usage {
  justify-content: space-between;
  flex-wrap: wrap;
}
.ratio {
  background: var(--color-fill-3);
  border-radius: 3px;
  overflow: hidden;
  height: 6px;
}
.ratio i {
  display: block;
  background: rgb(var(--primary-6));
  height: 100%;
}
.outcome {
  flex-wrap: wrap;
  margin-top: 4px;
}
.app-select {
  width: min(220px, 100%);
}
.surface {
  border-radius: var(--overview-radius);
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  padding: var(--overview-padding);
  background: var(--color-bg-2);
}
header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
ul {
  list-style: none;
  margin: 0;
  padding: 0;
  font-variant-numeric: tabular-nums;
}
li {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-content: start;
  gap: 4px;
  overflow-wrap: anywhere;
  line-height: 22px;
}
.requests li + li {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--color-border-2);
}
.requests code {
  width: fit-content;
  max-width: 100%;
  padding: 2px 6px;
  border-radius: var(--border-radius-small);
  background: var(--color-fill-2);
}
.popular {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 320px), 1fr));
  gap: 12px;
}
.popular li {
  gap: 8px;
  padding: 12px;
  border-radius: var(--border-radius-small);
  background: var(--color-fill-1);
}
.popular .action-row {
  justify-content: end;
}
.stack {
  display: grid;
  gap: 4px;
  line-height: 22px;
}
small,
code,
.advice {
  color: var(--color-text-2);
  line-height: 20px;
  margin: 0;
}
small {
  font-size: 12px;
}
code {
  font-size: 13px;
}
@container overview (min-width: 1000px) {
  .activity {
    grid-template-columns: minmax(0, 5fr) minmax(0, 3fr);
  }
  .activity > :only-child,
  .activity > .favorites:nth-child(3) {
    grid-column: 1/-1;
  }
}
@container overview (min-width: 1440px) {
  .activity {
    grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  }
}
</style>
