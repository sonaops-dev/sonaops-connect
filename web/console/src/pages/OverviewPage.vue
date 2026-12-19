<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { computed, ref, watch } from 'vue'
import { Alert, Button, RadioGroup, Radio } from '@arco-design/web-vue'
import GatewayIllustration from '../GatewayIllustration.vue'
import FirstApiSetup from '../FirstApiSetup.vue'
import {
  IconRight,
  IconCloud,
  IconCode,
  IconApps,
  IconUserGroup,
  IconLayers,
  IconHistory,
  IconBarChart,
  IconStorage,
  IconExclamationCircle,
} from '@arco-design/web-vue/es/icon'
import OverviewShell from '../../../shared/src/OverviewShell.vue'
import OverviewMetrics from '../../../shared/src/OverviewMetrics.vue'
import OverviewTrend from '../../../shared/src/OverviewTrend.vue'
import HttpMethod from '../../../shared/src/HttpMethod.vue'
import {
  colors,
  period,
  rate,
  type Traffic,
  type Rank,
  type Period,
  type Metric,
} from '../../../shared/src/overview'
import { locale, t } from '../../../shared/src/locale'
import { timestamp, type CallLog } from '../../../shared/src/api'
import { usePageData, type PageHeading } from '../../../shared/src/pageData'
import { admin } from '../consoleAPI'
import { useConsoleAccess } from '../access'
import { deploymentLabels } from '../deploymentPresentation'
type Deployment = { status: keyof typeof deploymentLabels; ready: number; total: number }
type Sort = 'volume' | 'rejected' | 'errors' | 'latency'
type Overview = Traffic & {
  unavailable: string[]
  apis: number
  published_apis: number
  draft_apis: number
  groups: number
  services: number
  developers: number
  applications: number
  signals?: {
    previous_id: number | null
    added: number
    removed: number
    changed: number
    service_changes: number
    from: string
    to: string
    services: {
      id: string
      identifier: string
      success: number
      failures: number
      ignored: number
      reason: CallLog['termination_reason'] | ''
    }[]
  }
  active_version: number | null
  deployment: Deployment | null
  confirmation: Deployment | null
  published_at: string | null
  published_by: string | null
  reasons: {
    reason: CallLog['termination_reason']
    category: 'errors' | 'rejected' | 'canceled'
    count: number
  }[]
  top_apis: Record<Sort, Rank[]>
  changes: { occurred_at: string; action: string; actor: string; subject: string }[]
}
const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
const emit = defineEmits<{ navigate: [page: string, params?: URLSearchParams] }>()
const access = useConsoleAccess()
const setupPage = ref<{ refresh: () => Promise<unknown> }>()
async function refreshOverview() {
  await Promise.all([refresh(), setupPage.value?.refresh()])
}
const range = computed(() => period(props.params))
const sort = ref<Sort>('volume')
const expanded = ref(false)
const { data, busy, status, error, refresh, refreshWith, refreshInBackground } = usePageData(
  async () => {
    const selected = range.value
    const snapshot = await admin.get<Overview>('overview/workspace?range=' + selected)
    return { ...snapshot, selected }
  },
  undefined,
)
watch(range, () => {
  expanded.value = false
  void refresh()
})
function changeRange(value: Period) {
  if (value !== range.value) emit('navigate', 'overview', new URLSearchParams({ range: value }))
}
const metrics = computed<Metric[]>(() => {
  const d = data.value
  if (!d) return []
  const prev = d.comparison_complete ? d.previous : undefined
  return [
    {
      kind: 'volume',
      label: t('overviewConsole.requests'),
      value: d.total,
      current: d.total,
      previous: prev?.total,
    },
    {
      kind: 'rate',
      label: t('overviewConsole.successRateMetric'),
      value: rate(d.success, d.total),
      current: d.total ? (100 * d.success) / d.total : null,
      previous: prev?.total ? (100 * prev.success) / prev.total : null,
      points: true,
    },
    {
      kind: 'latency',
      label: t('overviewConsole.httpP95Latency'),
      value: ms(d.http.p95_ms),
      current: d.http.p95_ms,
      previous: prev?.http.p95_ms,
    },
    {
      kind: 'errors',
      label: t('overviewConsole.systemErrors'),
      value: d.errors,
      current: d.errors,
      previous: prev?.errors,
    },
  ]
})
const resources = computed(
  () =>
    [
      { key: 'apis', icon: IconCode, label: 'API' },
      { key: 'groups', scope: 'api-groups:read', icon: IconLayers, label: t('console.apiGroups') },
      { key: 'services', icon: IconCloud, label: t('console.services') },
      { key: 'developers', icon: IconUserGroup, label: t('common.developers') },
      { key: 'applications', icon: IconApps, label: t('overview.developerApplications') },
    ] as const,
)
const visibleResources = computed(() =>
  resources.value.filter((r) => access.can('scope' in r ? r.scope : r.key + ':read')),
)
const actions = computed<Record<string, string>>(() => ({
  'release.api': t('versions.changeKindApi'),
  'release.bundle': t('versions.changeKindBundle'),
  'release.rollback': t('versions.changeKindRollback'),
  'release.service': t('versions.changeKindService'),
  'release.policy': t('versions.changeKindPolicy'),
  'release.system': t('versions.changeKindSystem'),
  'inbound.published': t('versions.changeKindInbound'),
  'api.created': t('overviewConsole.createdApi'),
  'api.updated': t('overviewConsole.updatedApi'),
  'service.configuration_updated': t('overviewConsole.updatedService'),
  'application.created': t('overviewConsole.createdApp'),
  'application.updated': t('overviewConsole.updatedApp'),
  'developer.updated': t('overviewConsole.updatedDeveloper'),
}))
const canLogs = computed(() => access.can('logs:read'))
const deployment = computed(() => data.value?.deployment)
const firstApiSetup = computed(
  () => access.isAdmin() && !!data.value && !unavailable('resources') && !data.value.published_apis,
)
function retryModule(module: 'traffic' | 'resources' | 'deployment' | 'changes') {
  const previous = data.value
  if (!previous || busy.value) return
  if (previous.selected !== range.value) return refresh()
  return refreshWith(async () => {
    const part = await admin.get<Partial<Overview>>(
      'overview/workspace?' + new URLSearchParams({ range: previous.selected, module }),
    )
    return {
      ...previous,
      ...part,
      unavailable: previous.unavailable.filter((key) => key !== module),
    }
  })
}
const columns = computed(() => [
  {
    key: 'volume',
    label: t('overviewConsole.rankingRequests'),
    value: (r: Rank) => r.total.toLocaleString(locale.value),
  },
  {
    key: 'success',
    label: t('overviewConsole.success'),
    value: (r: Rank) => rate(r.success, r.total),
  },
  {
    key: 'rejected',
    label: t('overviewConsole.rejected'),
    value: (r: Rank) => r.rejected.toLocaleString(locale.value),
  },
  {
    key: 'errors',
    label: t('overviewConsole.errors'),
    value: (r: Rank) => r.errors.toLocaleString(locale.value),
  },
  { key: 'latency', label: 'HTTP P95', value: (r: Rank) => ms(r.p95_ms) },
])
const rankField = {
  volume: 'total',
  rejected: 'rejected',
  errors: 'errors',
  latency: 'p95_ms',
} as const
function rankWidth(row: Rank) {
  const field = rankField[sort.value]
  const max = data.value?.top_apis[sort.value][0]?.[field]
  return max ? (100 * (row[field] ?? 0)) / max + '%' : '0%'
}
function navigate(page: string, params: Record<string, string>) {
  emit('navigate', page, new URLSearchParams(params))
}
function ms(n: number | null) {
  return n === null ? '-' : n.toLocaleString(locale.value) + ' ms'
}
function unavailable(part: string) {
  return data.value?.unavailable.includes(part)
}
const recentVisible = computed(() => access.isAdmin() || access.can('audit:read'))
const showTraffic = computed(() => !unavailable('traffic'))
const deploymentNotices = computed(() => {
  const d = data.value
  const messages: string[] = []
  if (!d) return messages
  if (access.isAdmin() && !unavailable('deployment')) {
    const live = d.deployment?.status
    if (live === 'offline') messages.push(t('overviewConsole.gatewayOfflineNotice'))
    else if (live === 'partially_failed' || live === 'unavailable')
      messages.push(t('overviewConsole.gatewaysUnreadyNotice'))
    else if (live === 'deploying' || live === 'submitted')
      messages.push(t('overviewConsole.gatewayRolloutInProgress'))
    if (
      d.confirmation &&
      ['partially_failed', 'unavailable', 'offline'].includes(d.confirmation.status)
    )
      messages.push(t('overviewConsole.releaseUnconfirmedNotice'))
  }
  return messages
})
</script>
<template>
  <OverviewShell
    :title="heading.title"
    :busy="busy"
    :error="error"
    :status="status"
    :range="data?.selected ?? range"
    :updated="data?.to"
    :show-range="!firstApiSetup"
    @range="changeRange"
    @refresh="refreshOverview"
    @auto="refreshInBackground"
  >
    <FirstApiSetup
      v-if="data && firstApiSetup"
      ref="setupPage"
      :apis="data.apis"
    />
    <template v-else-if="data">
      <Alert
        v-if="
          access.isAdmin() && !unavailable('resources') && data.published_apis && !data.applications
        "
        type="info"
      >
        {{ t('setup.developer') }}
        <template #action>
          <Button @click="emit('navigate', 'developers')">{{ t('common.developers') }}</Button>
        </template>
      </Alert>
      <Alert
        v-if="deploymentNotices.length"
        type="warning"
      >
        {{ deploymentNotices.join(' ') }}
        <template
          v-if="data.active_version"
          #action
        >
          <Button @click="navigate('versions', { deployment: String(data.active_version) })">{{
            t('overviewConsole.checkRollout')
          }}</Button>
        </template>
      </Alert>
      <Alert
        v-if="showTraffic && data.errors > 0"
        type="warning"
        >{{
          t('overviewConsole.systemErrorsNotice', {
            count: data.errors.toLocaleString(locale),
          })
        }}</Alert
      >
      <OverviewMetrics
        v-if="showTraffic"
        :items="metrics"
      />
      <Alert
        v-if="showTraffic && !data.comparison_complete"
        type="warning"
        >{{ t('overview.retainedFrom', { available: timestamp(data.retained_from) }) }}</Alert
      >
      <div class="dashboard">
        <div class="stack">
          <OverviewTrend
            v-if="showTraffic"
            :data="data"
          >
            <template #empty>
              <span>{{ t('overviewConsole.noRequestsThisRange') }}</span>
              <Button
                v-if="range !== '7d'"
                type="text"
                @click="changeRange('7d')"
                >{{ t('overviewConsole.showLast7Days') }}</Button
              >
              <Button
                v-else-if="access.can('apis:read')"
                type="text"
                @click="emit('navigate', 'apis')"
                >{{ t('overviewConsole.viewConfiguredApis') }}</Button
              >
            </template>
          </OverviewTrend>
          <section v-else>
            <h2>{{ t('overviewConsole.trafficSection') }}</h2>
            <Button
              :loading="busy"
              @click="retryModule('traffic')"
              >{{ t('overviewConsole.loadFailedRetry') }}</Button
            >
          </section>
          <section
            v-if="showTraffic && data.total"
            class="ranking-panel"
          >
            <header>
              <h2>
                <IconBarChart aria-hidden="true" /> {{ t('overviewConsole.apiRanking')
                }}<template v-if="data.top_apis[sort].length">
                  · {{ t('overviewConsole.top', { count: data.top_apis[sort].length }) }}</template
                >
              </h2>
              <RadioGroup
                class="sort"
                v-model="sort"
                size="small"
                type="button"
              >
                <Radio value="volume">{{ t('overviewConsole.volume') }}</Radio><Radio
                  value="rejected"
                  >{{ t('overviewConsole.rejected') }}</Radio
                ><Radio value="errors">{{ t('overviewConsole.errors') }}</Radio
                ><Radio value="latency">{{ t('overviewConsole.latency') }}</Radio>
              </RadioGroup>
            </header>
            <table
              v-if="data.top_apis[sort].length"
              class="ranking business-table"
              :class="sort"
            >
              <thead>
                <tr>
                  <th scope="col">API</th>
                  <th
                    scope="col"
                    v-for="{ key, label } in columns"
                    :key="key"
                  >
                    {{ label }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(r, index) in data.top_apis[sort]"
                  :key="r.id"
                >
                  <th scope="row">
                    <div class="endpoint">
                      <span class="position">{{ index + 1 }}</span>
                      <div>
                        <a
                          v-if="access.can('apis:read', 'api', r.id)"
                          :title="r.name"
                          :href="'#apis?id=' + r.id"
                          >{{ r.name }}</a><span
                          v-else
                          :title="r.name"
                          >{{ r.name }}</span
                        ><small :title="r.path"
                          ><HttpMethod :method="r.method" /> {{ r.path }}</small
                        >
                      </div>
                    </div>
                  </th>
                  <td
                    v-for="column in columns"
                    :key="column.key"
                    :data-label="column.label"
                    :class="{ danger: column.key === 'errors' && r.errors }"
                  >
                    {{ column.value(r) }}
                    <i
                      v-if="sort === column.key"
                      class="meter"
                      aria-hidden="true"
                      ><span :style="{ width: rankWidth(r) }"
                    /></i>
                    <small v-if="column.key === 'latency' && r.http_count"
                      >n={{ r.http_count }}</small
                    >
                  </td>
                </tr>
              </tbody>
            </table>
            <p v-else>{{ t('overviewConsole.noMatchingApis') }}</p>
          </section>
          <section
            v-if="recentVisible"
            class="changes"
          >
            <header>
              <h2>
                <IconHistory aria-hidden="true" />{{ t('overviewConsole.recentReleasesChanges') }}
              </h2>
              <Button
                v-if="access.can('audit:read')"
                type="text"
                size="small"
                @click="emit('navigate', 'audit')"
                >{{ t('console.auditLog') }}<IconRight
              /></Button>
            </header>
            <Button
              v-if="unavailable('changes')"
              :loading="busy"
              @click="retryModule('changes')"
              >{{ t('overviewConsole.loadFailedRetry') }}</Button
            >
            <p v-else-if="!data.changes.length">
              {{ t('overviewConsole.noChangesShow') }}
            </p>
            <ul v-else>
              <li
                v-for="(c, i) in data.changes"
                :key="i"
              >
                <span
                  >{{ actions[c.action] || t('overviewConsole.configurationChange') }}
                  {{ c.action.startsWith('release.') ? '#' + c.subject : c.subject }}</span
                ><small>{{ c.actor }}</small
                ><time :datetime="c.occurred_at">{{ timestamp(c.occurred_at) }}</time>
              </li>
            </ul>
          </section>
        </div>
        <div
          v-if="access.isAdmin() || (showTraffic && data.total) || visibleResources.length"
          class="stack"
        >
          <section v-if="access.isAdmin()">
            <header>
              <h2><IconStorage aria-hidden="true" />{{ t('overviewConsole.gatewayHealth') }}</h2>
              <Button
                v-if="data.active_version"
                type="text"
                size="small"
                @click="navigate('versions', { deployment: String(data.active_version) })"
                >{{ t('overviewConsole.details') }}<IconRight
              /></Button>
            </header>
            <Button
              v-if="unavailable('deployment')"
              :loading="busy"
              @click="retryModule('deployment')"
              >{{ t('overviewConsole.loadFailedRetry') }}</Button
            >
            <template v-else-if="deployment">
              <div class="health">
                <GatewayIllustration class="gateway" />
                <div>
                  <span>{{ t('overviewConsole.readyInstances') }}</span><span class="health-value"
                    >{{ deployment.ready }} / {{ deployment.total }}</span
                  >
                  <i
                    v-if="deployment.total"
                    class="meter readiness"
                    aria-hidden="true"
                    ><span :style="{ width: (deployment.ready * 100) / deployment.total + '%' }"
                  /></i>
                </div>
                <div>
                  <span>{{ t('overviewConsole.currentRelease') }}</span><span
                    class="health-value"
                    >{{ data.active_version ? '#' + data.active_version : '-' }}</span
                  >
                </div>
              </div>
              <dl class="facts">
                <div>
                  <dt>{{ t('overviewConsole.liveStatus') }}</dt>
                  <dd>
                    <StatusText
                      :status="deploymentLabels[deployment.status].status"
                      :text="t(deploymentLabels[deployment.status].text)"
                    />
                  </dd>
                </div>
                <div v-if="data.confirmation">
                  <dt>{{ t('overviewConsole.atRelease') }}</dt>
                  <dd>
                    <StatusText
                      :status="deploymentLabels[data.confirmation.status].status"
                      :text="t(deploymentLabels[data.confirmation.status].text)"
                    />
                  </dd>
                </div>
                <div v-if="data.published_by">
                  <dt>{{ t('overviewConsole.releasedBy') }}</dt>
                  <dd>{{ data.published_by }}</dd>
                </div>
                <div v-if="data.published_at">
                  <dt>{{ t('overviewConsole.publishedAt') }}</dt>
                  <dd>{{ timestamp(data.published_at) }}</dd>
                </div>
              </dl>
              <template v-if="data.signals">
                <div class="signal-block">
                  <strong>{{
                    data.signals.previous_id
                      ? '#' + data.signals.previous_id + ' → #' + data.active_version
                      : t('releaseSignals.first')
                  }}</strong>
                  <span>{{
                    t('releaseSignals.delta', {
                      added: data.signals.added,
                      changed: data.signals.changed,
                      removed: data.signals.removed,
                      service: data.signals.service_changes,
                    })
                  }}</span>
                </div>
                <details class="signal-details">
                  <summary>{{ t('releaseSignals.health') }}</summary>
                  <p>
                    {{
                      t('releaseSignals.window', {
                        from: timestamp(data.signals.from),
                        to: timestamp(data.signals.to),
                      })
                    }}
                  </p>
                  <p v-if="!data.signals.services.length">{{ t('releaseSignals.empty') }}</p>
                  <div
                    class="signal-block"
                    v-for="service in data.signals.services"
                    :key="service.id"
                  >
                    <a :href="'#services?id=' + service.id">{{ service.identifier }}</a>
                    <span>{{
                      t('releaseSignals.observed', {
                        success: service.success,
                        failures: service.failures,
                        ignored: service.ignored,
                      })
                    }}</span>
                    <span v-if="service.reason"
                      >{{ t('releaseSignals.reason') }} ·
                      {{ t(`callLogs.reason.${service.reason}`) }}</span
                    >
                  </div>
                </details>
              </template>
            </template>
            <p v-else>{{ t('overviewConsole.noReleasesYet') }}</p>
          </section>
          <section v-if="showTraffic && data.total">
            <header>
              <h2>
                <IconExclamationCircle aria-hidden="true" />
                {{ t('overviewConsole.unsuccessfulRequests') }} ·
                {{ (data.total - data.success).toLocaleString(locale) }}
              </h2>
              <Button
                v-if="canLogs && data.total > data.success"
                type="text"
                size="small"
                @click="
                  navigate('logs', { from: data.from, to: data.to, result_group: 'unsuccessful' })
                "
                >{{ t('overviewConsole.viewLogs') }}<IconRight
              /></Button>
            </header>
            <p v-if="!data.reasons.length">
              {{ t('overviewConsole.allRequestsSucceeded') }}
            </p>
            <div
              v-for="r in data.reasons.slice(0, expanded ? undefined : 5)"
              :key="r.category + r.reason"
              class="reason"
            >
              <span>{{ t(`callLogs.reason.${r.reason}`) }}</span><span
                >{{ r.count }} · {{ rate(r.count, data.total - data.success) }}</span
              >
              <i
                ><span
                  :style="{
                    width: (r.count * 100) / (data.total - data.success) + '%',
                    background: colors[r.category],
                  }"
              /></i>
            </div>
            <Button
              v-if="data.reasons.length > 5"
              type="text"
              size="small"
              @click="expanded = !expanded"
              >{{ expanded ? t('overviewConsole.less') : t('overviewConsole.showAll') }}</Button
            >
          </section>
          <section
            v-if="visibleResources.length"
            class="resource-panel"
          >
            <h2><IconLayers aria-hidden="true" />{{ t('overviewConsole.resources') }}</h2>
            <Button
              v-if="unavailable('resources')"
              :loading="busy"
              @click="retryModule('resources')"
              >{{ t('overviewConsole.loadFailedRetry') }}</Button
            >
            <dl
              v-else
              class="resources"
            >
              <div
                v-for="resource in visibleResources"
                :key="resource.key"
              >
                <dt>
                  <component
                    :is="resource.icon"
                    aria-hidden="true"
                  />
                  {{ resource.label }}
                </dt>
                <dd>{{ data[resource.key] }}</dd>
                <dd
                  v-if="resource.key === 'apis'"
                  class="published"
                >
                  <i
                    v-if="data.apis"
                    class="meter"
                    aria-hidden="true"
                    ><span :style="{ width: (100 * data.published_apis) / data.apis + '%' }"
                  /></i>
                  <small>{{
                    t('overviewConsole.publishedCount', {
                      count: data.published_apis.toLocaleString(locale),
                    })
                  }}</small>
                  <small>{{
                    t('overviewConsole.draftCount', {
                      count: data.draft_apis.toLocaleString(locale),
                    })
                  }}</small>
                </dd>
              </div>
            </dl>
          </section>
        </div>
      </div>
    </template>
  </OverviewShell>
</template>
<style scoped>
.signal-block {
  display: grid;
  gap: 4px;
  overflow-wrap: anywhere;
  border-top: 1px solid var(--color-border-2);
  padding-block: 12px;
}
.signal-block a {
  color: rgb(var(--primary-6));
}
.signal-details summary {
  cursor: pointer;
}

.dashboard {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  gap: var(--overview-gap);
  font-variant-numeric: tabular-nums;
}
.dashboard > :only-child {
  grid-column: 1/-1;
}
.stack {
  display: flex;
  flex-direction: column;
  gap: var(--overview-gap);
  min-width: 0;
}
section:not(.trend) {
  border-radius: var(--overview-radius);
  background: var(--color-bg-2);
  padding: var(--overview-padding);
  min-width: 0;
  container: panel / inline-size;
}
header,
.facts > div {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
header,
section > h2 {
  margin-bottom: var(--overview-gap);
}
h2,
.resources dt {
  display: flex;
  gap: 8px;
  align-items: center;
}
h2 svg,
.resources svg {
  color: rgb(var(--primary-6));
}
.health {
  display: grid;
  grid-template-columns: 1fr 1fr auto;
  gap: 12px;
  align-items: start;
  margin-bottom: var(--overview-gap);
  padding: 12px;
  color: var(--color-text-2);
  background: linear-gradient(105deg, rgba(var(--primary-6), 0.04), rgba(var(--primary-6), 0.12));
  border-radius: var(--overview-radius);
  line-height: 22px;
  overflow-wrap: anywhere;
}
.gateway {
  grid-area: 1/3;
  align-self: center;
  width: clamp(82px, 27cqw, 140px);
  color: rgba(var(--primary-6), 0.38);
}
@container panel (max-width: 320px) {
  .gateway {
    display: none;
  }
  .health {
    grid-template-columns: 1fr 1fr;
  }
}
.health-value {
  display: block;
  font-size: 20px;
  line-height: 28px;
  color: var(--color-text-1);
}
.endpoint {
  display: flex;
  align-items: center;
  gap: 8px;
}
.endpoint > div {
  min-width: 0;
}
.sort {
  flex-wrap: wrap;
  max-width: 100%;
}
.position {
  display: grid;
  place-items: center;
  width: 20px;
  height: 20px;
  border-radius: var(--border-radius-small);
  background: var(--color-fill-2);
  flex: none;
  color: var(--color-text-2);
  font-size: 12px;
}
.ranking tbody tr:first-child .position {
  background: rgb(var(--primary-6));
  color: var(--color-white);
}
.endpoint > div > * {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.endpoint small {
  font-family: monospace;
  font-size: 13px;
  color: var(--color-text-2);
}
.stack > section > :last-child {
  margin-bottom: 0;
}
.facts,
ul {
  margin: 0;
  padding: 0;
}
.facts {
  display: grid;
  gap: 8px;
}
p {
  margin: 0;
}
.facts > div {
  line-height: 22px;
}
dt,
p,
small,
time {
  color: var(--color-text-2);
}
small,
time {
  font-size: 12px;
}
dd {
  margin: 0 0 0 auto;
  text-align: right;
  overflow-wrap: anywhere;
}
small {
  display: block;
  line-height: 20px;
}
.danger {
  color: var(--error-text);
}
.meter,
.meter span {
  display: block;
  height: 5px;
  border-radius: 3px;
}
.meter {
  margin-top: 4px;
  background: var(--color-fill-3);
}
.meter span {
  background: rgb(var(--primary-6));
}
.rejected .meter span {
  background: rgb(var(--orange-6));
}
.errors .meter span {
  background: rgb(var(--red-6));
}
.latency .meter span {
  background: rgb(var(--purple-6));
}
.readiness {
  max-width: 92px;
}
.readiness span {
  background: rgb(var(--success-6));
}
.resources {
  display: grid;
  margin: 0;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
@container panel (min-width: 636px) {
  .resources {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
}
@container panel (max-width: 340px) {
  .resources {
    grid-template-columns: 1fr;
  }
}
.resources > div {
  display: grid;
  gap: 4px;
  align-items: center;
  padding: 12px;
  background: var(--color-fill-1);
  line-height: 22px;
}
.resources dd {
  font-size: 20px;
  line-height: 28px;
  margin: 0;
  text-align: start;
}
.resources div:has(.published) {
  grid-column: 1/-1;
  grid-template-columns: 1fr auto;
}
.published {
  grid-column: 1/-1;
  display: grid;
  grid-template-columns: 1fr auto;
  gap: 4px;
}
.published .meter {
  grid-column: 1/-1;
}
.ranking {
  width: 100%;
  border-collapse: collapse;
  table-layout: fixed;
  font-size: 14px;
}
.ranking :is(th, td) {
  text-align: right;
  padding: 8px 4px;
  border-bottom: 1px solid var(--color-border-2);
  overflow-wrap: anywhere;
}
.ranking th:first-child {
  width: 32%;
  text-align: left;
}
.ranking thead {
  background: var(--color-fill-1);
}
.ranking tbody th {
  color: var(--color-text-1);
  font-weight: 400;
}
.ranking tbody tr:hover {
  background: var(--color-fill-1);
}
.reason {
  display: grid;
  grid-template-columns: 1fr auto;
  width: 100%;
  gap: 8px;
  margin: 8px 0;
  align-items: center;
}
.reason i,
.reason i > span {
  display: block;
  height: 5px;
  border-radius: 2px;
}
.reason i {
  grid-column: 1/-1;
  background: var(--color-fill-2);
}
li::before {
  position: absolute;
  content: '';
  top: 14px;
  left: 0;
  width: 10px;
  height: 10px;
  background: var(--color-bg-2);
  border: 2px solid rgb(var(--primary-6));
  border-radius: 50%;
}
li:not(:last-child)::after {
  position: absolute;
  content: '';
  top: 24px;
  height: calc(100% - 10px);
  left: 4px;
  border-left: 2px solid var(--color-border-2);
}
li {
  position: relative;
  padding: 8px 0 8px 22px;
  display: grid;
  grid-template-columns: 1fr minmax(60px, 24%) auto;
  align-items: center;
  gap: 8px;
  overflow-wrap: anywhere;
  line-height: 22px;
}
@container overview (max-width:1439px) {
  .dashboard {
    grid-template-columns: minmax(0, 5fr) minmax(0, 3fr);
  }
}
@container overview (max-width:999px) {
  .dashboard {
    grid-template-columns: minmax(0, 1fr);
  }
  .stack {
    display: contents;
  }
  .ranking-panel,
  .resource-panel {
    order: 1;
  }
  .changes {
    order: 2;
  }
}
@container panel (max-width:600px) {
  .ranking,
  .ranking tbody {
    display: block;
  }
  .ranking tr {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 94px), 1fr));
    padding: 8px 0;
    gap: 8px;
    border-bottom: 1px solid var(--color-border-2);
  }
  .ranking :is(th, td) {
    padding: 0;
    border: 0;
    text-align: start;
    white-space: normal;
    overflow-wrap: anywhere;
    font-size: 12px;
  }
  .ranking th:first-child {
    grid-column: 1/-1;
    width: auto;
    font-size: 14px;
  }
  .ranking thead {
    position: absolute;
    clip-path: inset(50%);
    width: 1px;
    height: 1px;
    overflow: hidden;
  }
  .ranking td::before {
    content: attr(data-label);
    display: block;
    color: var(--color-text-1);
    font-weight: 500;
    line-height: 20px;
  }
  li {
    grid-template-columns: 1fr auto;
    gap: 4px;
  }
  li > span {
    grid-column: 1/-1;
  }
}
</style>
