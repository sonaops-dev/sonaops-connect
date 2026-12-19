<script setup lang="ts">
import { computed, watch } from 'vue'
import { Alert, Badge, Button, Select } from '@arco-design/web-vue'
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
import {
  advice,
  priority,
  type Workbench,
  type PublishedAPI,
  type WorkbenchApplication,
} from '../workbench'

const props = defineProps<{ heading: PageHeading; params: URLSearchParams; supportEmail: string }>()
const emit = defineEmits<{ navigate: [name: string, params?: URLSearchParams] }>()
const zh = computed(() => locale.value === 'zh-CN')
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
      label: zh.value ? '请求量' : 'Requests',
      value: traffic.value ? info.total : '-',
      current: info.total,
      previous: traffic.value ? info.previous.total : undefined,
    },
    {
      kind: 'rate',
      label: t('overviewConsole.successRate'),
      value: traffic.value ? rate(info.success, info.total) : '-',
      current: info.total ? (100 * info.success) / info.total : null,
      previous: !traffic.value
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
  const published = new Map(
    catalog.value.filter((item) => !item.websocket_policy).map((item, index) => [item.id, index]),
  )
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
function applicationDetails(app: WorkbenchApplication) {
  navigate('applications', new URLSearchParams({ application_id: app.id }))
}
function logs(params: URLSearchParams) {
  if (filters.value.application) params.set('application_id', filters.value.application)
  navigate('logs', params)
}
function activityLogs(filters: Record<string, string>) {
  if (!overview.value) return
  const { from, to } = overview.value
  logs(new URLSearchParams({ from, to, ...filters }))
}
function inspectTraffic(unsuccessful: boolean, applicationID?: string) {
  const filters: Record<string, string> = {}
  if (applicationID) filters.application_id = applicationID
  if (unsuccessful) filters.result_group = 'unsuccessful'
  activityLogs(filters)
}
const inspectFailures = computed(() =>
  zh.value ? '查看未成功请求' : 'Inspect unsuccessful requests',
)
const applicationColumns = computed(() => [
  t('common.application'),
  t('common.status'),
  zh.value ? '授权 API' : 'Granted APIs',
  zh.value ? '请求量' : 'Requests',
  t('overviewConsole.successRate'),
  zh.value ? '最近调用' : 'Last request',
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
          { value: '', label: zh ? '全部应用' : 'All applications' },
          ...apps.map((app) => ({ value: app.id, label: app.name })),
        ]"
        @change="apply(filters.range, String($event))"
      />
      <Button
        v-else-if="query.application && !busy && !overview"
        @click="apply(filters.range, '')"
      >
        {{ zh ? '查看全部应用' : 'All applications' }}
      </Button>
    </template>
    <template v-if="overview">
      <Alert
        v-if="overview.unavailable.length"
        type="warning"
      >
        {{
          zh
            ? '部分统计暂不可用，未统计的数据不会计为零。'
            : 'Some statistics are unavailable. Missing data is excluded.'
        }}
        <template #action
          ><Button
            type="text"
            :disabled="busy"
            @click="refresh"
            >{{ t('pageView.retryPage') }}</Button
          ></template
        >
      </Alert>
      <Alert
        v-if="catalogError"
        type="warning"
      >
        {{
          zh
            ? 'API 目录暂不可用，无法生成请求示例或预选调试接口。'
            : 'API catalog unavailable. Request examples and debugger shortcuts are temporarily disabled.'
        }}
        <template #action
          ><Button
            type="text"
            :disabled="busy"
            @click="refresh"
            >{{ t('pageView.retryPage') }}</Button
          ></template
        >
      </Alert>
      <OverviewMetrics
        v-if="connected"
        :items="metrics"
      >
        <template #value="{ item }">
          <button
            type="button"
            class="drill"
            v-if="traffic && overview.total && (item.kind === 'volume' || item.kind === 'rate')"
            :title="item.kind === 'rate' ? inspectFailures : t('overviewConsole.viewLogs')"
            @click="inspectTraffic(item.kind === 'rate')"
          >
            {{ item.value.toLocaleString(locale) }}
          </button>
          <template v-else>{{ item.value.toLocaleString(locale) }}</template>
        </template>
      </OverviewMetrics>
      <small v-if="connected && filters.application">{{
        zh
          ? '应用数为账号总数，其余指标仅统计所选应用。'
          : 'App count covers your account. Other metrics reflect the selected application.'
      }}</small>
      <component
        :is="hasAccess ? 'details' : 'div'"
        v-if="catalogLoaded"
        class="start-panel"
      >
        <summary v-if="hasAccess">{{ t('portal.gettingStarted') }}</summary>
        <WorkbenchStart
          :connected="connected"
          :applications="shownApps"
          :catalog="catalog"
          :support-email="supportEmail"
          :ready="ready"
          @navigate="navigate"
        />
      </component>
      <section
        v-if="traffic && overview.recent_failures.length"
        class="surface"
      >
        <header>
          <h2>{{ zh ? '最近未成功请求' : 'Recent unsuccessful requests' }}</h2>
          <Button
            type="text"
            @click="inspectTraffic(true)"
            >{{ t('overviewConsole.viewLogs') }}</Button
          >
        </header>
        <ul class="requests">
          <li
            v-for="call in overview.recent_failures.slice(0, 3)"
            :key="call.request_id"
          >
            <div class="stack">
              <span>{{ call.api_name || t('callLogs.unknownApi') }}</span>
              <small>{{ call.application_name }} · {{ timestamp(call.occurred_at) }}</small>
            </div>
            <div class="stack">
              <Badge
                :status="
                  call.category === 'errors'
                    ? 'danger'
                    : call.category === 'rejected'
                      ? 'warning'
                      : 'normal'
                "
                :text="t(`callLogs.outcome.${call.outcome}`)"
              />
              <code>{{ call.status ? 'HTTP ' + call.status : '-' }} · {{ call.code || '-' }}</code>
            </div>
            <div class="stack">
              <span>{{ t(`callLogs.reason.${call.termination_reason}`) }}</span>
              <span class="advice">{{ advice(call, zh) }}</span>
            </div>
            <Button
              type="text"
              :aria-label="t('audit.viewRequestDetails', { id: call.request_id })"
              @click="
                activityLogs({
                  request_id: call.request_id,
                  application_id: call.application_id,
                  api_id: call.api_id,
                })
              "
              >{{ t('callLogs.requestDetails') }}</Button
            >
          </li>
        </ul>
      </section>
      <div
        v-if="traffic && (connected || recentAPIs.length)"
        class="activity"
        :class="{ paired: connected && recentAPIs.length }"
      >
        <OverviewTrend
          v-if="connected && traffic"
          :data="overview"
          @logs="logs"
        >
          <template #empty>
            <span>{{
              zh ? '已成功接入，该时段内没有请求。' : 'Connected. No requests in this time range.'
            }}</span>
            <Button
              v-if="filters.range !== '7d'"
              @click="apply('7d', filters.application)"
              >{{ zh ? '查看近 7 天' : 'View last 7 days' }}</Button
            >
          </template>
        </OverviewTrend>
        <section
          v-if="traffic && recentAPIs.length"
          class="surface"
        >
          <header>
            <h2>{{ zh ? '常用 API' : 'Frequently used APIs' }}</h2>
            <Button
              type="text"
              @click="navigate('catalog')"
              >{{ zh ? '全部文档' : 'All documentation' }}</Button
            >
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
              <button
                class="drill"
                @click="activityLogs({ api_id: item.id })"
              >
                {{ item.total.toLocaleString(locale) }} {{ zh ? '次调用' : 'requests' }}
              </button>
              <button
                class="drill"
                :title="zh ? '查看未成功请求' : 'Inspect unsuccessful requests'"
                @click="activityLogs({ api_id: item.id, result_group: 'unsuccessful' })"
              >
                {{ t('overviewConsole.successRate') }} {{ rate(item.success, item.total) }}
              </button>
              <div class="action-row">
                <Button
                  type="text"
                  :aria-label="t('portal.apiDocumentation') + ' · ' + item.name"
                  @click="documentAPI(item.id)"
                  >{{ zh ? '文档' : 'Docs' }}</Button
                >
                <Button
                  v-if="debugActions.byAPI.has(item.id)"
                  type="text"
                  :disabled="!ready"
                  :aria-label="(zh ? '调试' : 'Debug') + ' · ' + item.name"
                  @click="debug(debugActions.byAPI.get(item.id), item.id)"
                  >{{ zh ? '调试' : 'Debug' }}</Button
                >
              </div>
            </li>
          </ul>
        </section>
      </div>
      <section
        v-if="shownApps.length"
        class="surface"
      >
        <header>
          <h2>{{ t('portal.myApplications') }}</h2>
          <Button
            type="text"
            @click="navigate('applications')"
            >{{ zh ? '管理应用' : 'Manage applications' }}</Button
          >
        </header>

        <DataTable
          :rows="shownApps"
          :columns="applicationColumns"
          :column-widths="[undefined, 108, 124, 104, 120, 202]"
          :action-column-width="172"
          :numeric-columns="[2, 3, 4]"
          :unpaginated="shownApps.length <= 10"
        >
          <template #default="{ row, column }">
            <template v-if="column === 0">{{ row.name }}</template>
            <Badge
              v-else-if="column === 1"
              :status="row.enabled ? 'success' : 'normal'"
              :text="row.enabled ? t('common.enabled') : t('common.disabled')"
            />
            <template v-else-if="column === 2">{{ row.apis }}</template>
            <button
              v-else-if="traffic && row.total && (column === 3 || column === 4)"
              class="drill"
              type="button"
              :title="column === 4 ? inspectFailures : t('overviewConsole.viewLogs')"
              @click="inspectTraffic(column === 4, row.id)"
            >
              {{ column === 3 ? row.total.toLocaleString(locale) : rate(row.success, row.total) }}
            </button>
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
                :aria-label="(zh ? '调试' : 'Debug') + ' · ' + row.name"
                @click="debug(row.id, debugActions.byApp.get(row.id))"
                >{{ zh ? '调试' : 'Debug' }}</Button
              >
              <Button
                type="text"
                :aria-label="t('rowActions.details') + ' · ' + row.name"
                @click="applicationDetails(row)"
                >{{ t('rowActions.details') }}</Button
              >
            </template>
          </template>
        </DataTable>
      </section>
    </template>
  </OverviewShell>
</template>

<style scoped>
.drill {
  padding: 0;
  min-height: 32px;
  color: rgb(var(--primary-6));
  font: inherit;
  cursor: pointer;
  background: none;
  border: 0;
  text-align: start;
}
.drill:hover,
.drill:focus-visible {
  text-decoration: underline;
}
.start-panel summary {
  cursor: pointer;
  color: rgb(var(--primary-6));
  line-height: 24px;
}
.activity {
  align-items: start;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
}
.app-select {
  width: min(220px, 100%);
}
.surface {
  border-radius: var(--overview-radius);
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  padding: 16px 20px 20px;
  background: var(--color-bg-2);
}
header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
h2 {
  font-size: 14px;
  font-weight: 500;
  line-height: 24px;
  margin: 0;
}
ul {
  list-style: none;
  margin: 0;
  padding: 0;
  font-variant-numeric: tabular-nums;
}
li {
  display: grid;
  grid-template-columns: 1.4fr 1fr 2fr auto;
  align-items: center;
  gap: 12px 16px;
  border-top: 1px solid var(--color-border-2);
  padding: 12px 0;
  overflow-wrap: anywhere;
}
li:last-child {
  padding-bottom: 0;
}
.popular li > .stack {
  grid-column: 1/-1;
}
.popular li > :last-child {
  grid-column: 1/-1;
}
.popular li {
  grid-template-columns: 1fr auto;
  gap: 4px 12px;
}
li > :last-child {
  justify-self: end;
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
@container overview (min-width: 990px) {
  .activity.paired {
    grid-template-columns: minmax(0, 5fr) minmax(400px, 4fr);
  }
}
@container overview (min-width: 1440px) {
  .activity.paired {
    grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
  }
}
@container overview (max-width: 820px) {
  .popular li,
  .requests li {
    grid-template-columns: 1fr auto;
  }
  .popular .stack,
  .requests .stack:nth-child(3) {
    grid-column: 1/-1;
  }
  .popular li > :last-child {
    grid-column: 1/-1;
  }
}
@container overview (max-width: 500px) {
  .surface {
    border-radius: var(--overview-radius);
    padding: 12px;
  }
  .requests li,
  .popular li {
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
  }
  li > :last-child {
    justify-self: start;
  }
}
</style>
