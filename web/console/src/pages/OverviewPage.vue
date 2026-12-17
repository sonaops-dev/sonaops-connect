<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  Button,
  Card,
  Progress,
  Radio,
  RadioGroup,
  Statistic,
  Tag,
  Tooltip,
} from '@arco-design/web-vue'
import {
  IconApps,
  IconBranch,
  IconCloud,
  IconCode,
  IconImport,
  IconUserGroup,
} from '@arco-design/web-vue/es/icon'
import EmptyState from '../../../shared/src/EmptyState.vue'
import PageView from '../../../shared/src/PageView.vue'
import { locale, t, type MessageKey } from '../../../shared/src/locale'
import { usePageData, type PageHeading } from '../../../shared/src/pageData'
import { admin } from '../consoleAPI'
import { useConsoleAccess } from '../access'

type Range = '24h' | '7d'
type TimeWindow = { from: string; to: string }
type Bucket = TimeWindow & { total: number; failed: number }
type Overview = Bucket & {
  buckets: Bucket[]
  reasons: { reason: string; count: number }[]
  top_apis: { id: string; name: string; total: number; failed: number }[]
  upstreams: number
  groups: number
  apis: number
  developers: number
  applications: number
  active_version: number | null
  deployment: { status: keyof typeof deployments; ready: number; total: number } | null
}

const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
const emit = defineEmits<{ navigate: [page: string, params?: URLSearchParams] }>()
const access = useConsoleAccess()
const range = computed<Range>(() => (props.params.get('range') === '7d' ? '7d' : '24h'))
const showAllReasons = ref(false)
const deployments = {
  submitted: { label: 'deployment.submitted', color: 'gray' },
  deploying: { label: 'deployment.deploying', color: 'arcoblue' },
  effective: { label: 'deployment.effective', color: 'green' },
  partially_failed: { label: 'deployment.partiallyFailed', color: 'red' },
} as const

const { data, busy, error, status, refresh } = usePageData(
  () => admin.get<Overview>('overview/workspace?range=' + range.value),
  undefined,
)
const period = computed(() =>
  data.value && Date.parse(data.value.to) - Date.parse(data.value.from) > 24 * 60 * 60 * 1000
    ? '7d'
    : '24h',
)
const totalFormatter = computed(() => new Intl.NumberFormat(locale.value))
const successRate = computed(() => {
  const totals = data.value
  if (!totals?.total) return '-'
  return new Intl.NumberFormat(locale.value, {
    style: 'percent',
    maximumFractionDigits: 1,
  }).format((totals.total - totals.failed) / totals.total)
})
const resources = [
  { key: 'upstreams', title: 'console.upstreams', scope: 'upstreams:read', icon: IconCloud },
  { key: 'groups', title: 'console.apiGroups', scope: 'groups:read', icon: IconApps },
  { key: 'apis', title: 'overviewConsole.apiCount', scope: 'apis:read', icon: IconCode },
  { key: 'developers', title: 'common.developers', scope: 'developers:read', icon: IconUserGroup },
  {
    key: 'applications',
    title: 'overview.developerApplications',
    scope: 'applications:read',
    icon: IconApps,
  },
] as const
const shortcuts = [
  { icon: IconCode, page: 'apis', scope: 'apis:read', label: 'overview.manageApis' },
  { icon: IconImport, page: 'bundles', scope: 'bundles:read', label: 'overview.importApis' },
  {
    icon: IconCloud,
    page: 'upstreams',
    scope: 'upstreams:read',
    label: 'overview.registerUpstream',
  },
  {
    icon: IconUserGroup,
    page: 'developers',
    scope: 'developers:read',
    label: 'overview.manageAccess',
  },
] as const
const visibleShortcuts = computed(() => shortcuts.filter((action) => access.can(action.scope)))
const deployment = computed(() => data.value?.deployment)
const chartScale = computed(() => {
  const largest = Math.max(0, ...(data.value?.buckets.map((bucket) => bucket.total) ?? []))
  const unit = 10 ** Math.floor(Math.log10(Math.max(1, largest / 4)))
  const interval = Math.ceil(largest / (4 * unit)) * unit || 1
  return interval * 4
})
const visibleReasons = computed(() =>
  showAllReasons.value ? data.value?.reasons : data.value?.reasons.slice(0, 5),
)

function reasonLabel(reason: string) {
  return t(('overviewConsole.reason.' + reason) as MessageKey)
}
function changeRange(value: string | number | boolean) {
  if ((value !== '24h' && value !== '7d') || value === range.value) return
  emit('navigate', 'overview', value === '7d' ? new URLSearchParams({ range: value }) : undefined)
}
watch(range, () => {
  showAllReasons.value = false
  void refresh()
})
function openLogs(window: TimeWindow, api?: string) {
  if (!access.can('logs:read')) return
  const params = new URLSearchParams({ from: window.from, to: window.to })
  if (api) params.set('api_id', api)
  emit('navigate', 'logs', params)
}
function utcDate(value: string) {
  return new Intl.DateTimeFormat(locale.value, {
    dateStyle: 'short',
    timeStyle: 'medium',
    timeZone: 'UTC',
  }).format(new Date(value))
}
function bucketLabel(bucket: Bucket) {
  return t('overviewConsole.bucketLabel', {
    from: utcDate(bucket.from),
    to: utcDate(bucket.to),
    total: totalFormatter.value.format(bucket.total),
    failed: totalFormatter.value.format(bucket.failed),
  })
}
function axisLabel(bucket: Bucket) {
  return new Intl.DateTimeFormat(
    locale.value,
    period.value === '24h'
      ? { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'UTC' }
      : { month: 'numeric', day: 'numeric', timeZone: 'UTC' },
  ).format(new Date(bucket.from))
}
</script>

<template>
  <PageView
    :title="heading.title"
    :description="heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <template #actions>
      <RadioGroup
        :model-value="range"
        type="button"
        @change="changeRange"
      >
        <Radio value="24h">{{ t('overviewConsole.last24Hours') }}</Radio>
        <Radio value="7d">{{ t('overviewConsole.last7Days') }}</Radio>
      </RadioGroup>
    </template>
    <div
      v-if="data"
      class="dashboard"
    >
      <div class="summary-grid">
        <Card :bordered="false">
          <Statistic
            :title="t('overview.requests')"
            :value="data.total"
            show-group-separator
          />
        </Card>
        <Card :bordered="false">
          <Statistic
            :title="t('overviewConsole.nonSuccess')"
            :value="data.failed"
            show-group-separator
          />
        </Card>
        <Card :bordered="false">
          <p class="rate-label">{{ t('overviewConsole.successRate') }}</p>
          <p class="rate-value">{{ successRate }}</p>
        </Card>
        <Card
          v-if="access.isAdmin()"
          :bordered="false"
        >
          <Statistic
            :title="t('overview.currentRelease')"
            :value="data.active_version ?? undefined"
            placeholder="-"
          >
            <template #prefix>#</template>
          </Statistic>
        </Card>
      </div>

      <div
        class="traffic-grid"
        :class="{ 'has-deployment': access.isAdmin() }"
      >
        <Card
          :title="t('overviewConsole.trend')"
          :bordered="false"
        >
          <template
            v-if="access.can('logs:read')"
            #extra
          >
            <Button
              type="text"
              @click="openLogs(data)"
              >{{ t('overviewConsole.viewLogs') }}</Button
            >
          </template>
          <p class="period-caption">{{ utcDate(data.from) }} – {{ utcDate(data.to) }} UTC</p>
          <EmptyState
            v-if="!data.total"
            :title="t('overviewConsole.noActivity')"
          />
          <template v-else>
            <div class="legend">
              <span><i class="success-color" />{{ t('callLogs.completed') }}</span>
              <span><i class="failed-color" />{{ t('overviewConsole.nonSuccess') }}</span>
            </div>
            <div
              class="chart"
              :style="{ '--buckets': data.buckets.length }"
            >
              <div
                class="chart-ticks"
                aria-hidden="true"
              >
                <span
                  v-for="step in [4, 3, 2, 1, 0]"
                  :key="step"
                >
                  {{ totalFormatter.format((chartScale * step) / 4) }}
                </span>
              </div>
              <div class="chart-plot">
                <div
                  class="gridlines"
                  aria-hidden="true"
                >
                  <i
                    v-for="line in 5"
                    :key="line"
                  />
                </div>
                <Tooltip
                  v-for="bucket in data.buckets"
                  :key="bucket.from"
                  :content="bucketLabel(bucket)"
                >
                  <button
                    type="button"
                    class="chart-column"
                    :class="{ 'opens-logs': access.can('logs:read') }"
                    :aria-label="bucketLabel(bucket)"
                    :aria-disabled="!access.can('logs:read')"
                    @click="openLogs(bucket)"
                  >
                    <span
                      class="chart-bar"
                      :style="{ height: `${(100 * bucket.total) / chartScale}%` }"
                    >
                      <i
                        class="failed-color"
                        :style="{ flexGrow: bucket.failed }"
                      />
                      <i
                        class="success-color"
                        :style="{ flexGrow: bucket.total - bucket.failed }"
                      />
                    </span>
                  </button>
                </Tooltip>
              </div>
              <div
                class="chart-labels"
                aria-hidden="true"
              >
                <template
                  v-for="(bucket, index) in data.buckets"
                  :key="bucket.from"
                >
                  <span
                    v-if="index % Math.ceil(data.buckets.length / 5) === 0"
                    :style="{ gridColumnStart: index + 1 }"
                  >
                    {{ axisLabel(bucket) }}
                  </span>
                </template>
              </div>
            </div>
          </template>
        </Card>

        <Card
          v-if="access.isAdmin()"
          :title="t('overviewConsole.gatewayDeployment')"
          :bordered="false"
        >
          <template
            v-if="access.can('releases:read')"
            #extra
          >
            <Button
              type="text"
              @click="emit('navigate', 'versions')"
              >{{ t('overview.manageReleases') }}</Button
            >
          </template>
          <div
            v-if="deployment"
            class="deployment-status"
          >
            <div class="deployment-title">
              <strong>#{{ data.active_version }}</strong>
              <Tag :color="deployments[deployment.status].color">
                {{ t(deployments[deployment.status].label) }}
              </Tag>
            </div>
            <template v-if="deployment.total">
              <Progress
                :percent="deployment.ready / deployment.total"
                :show-text="false"
                :status="deployment.status === 'partially_failed' ? 'danger' : undefined"
              />
              <p>{{ t('overviewConsole.instanceProgress', deployment) }}</p>
            </template>
            <p v-else>{{ t('deployment.noTargets') }}</p>
          </div>
          <EmptyState
            v-else
            :title="t('overview.noReleasePublishedYet')"
          />
        </Card>
      </div>

      <div class="detail-grid">
        <Card
          :title="t('overviewConsole.failureReasons')"
          :bordered="false"
        >
          <EmptyState
            v-if="!data.reasons.length"
            :title="t('overviewConsole.noFailures')"
          />
          <template v-else>
            <ul class="reason-list">
              <li
                v-for="reason in visibleReasons"
                :key="reason.reason"
              >
                <div>
                  <span>{{ reasonLabel(reason.reason) }}</span
                  ><strong>{{ totalFormatter.format(reason.count) }}</strong>
                </div>
                <div
                  class="reason-track"
                  aria-hidden="true"
                >
                  <i :style="{ width: `${(100 * reason.count) / data.reasons[0].count}%` }" />
                </div>
              </li>
            </ul>
            <Button
              v-if="data.reasons.length > 5"
              type="text"
              :aria-expanded="showAllReasons"
              @click="showAllReasons = !showAllReasons"
            >
              {{
                t(
                  showAllReasons
                    ? 'overviewConsole.showFewerReasons'
                    : 'overviewConsole.showAllReasons',
                )
              }}
            </Button>
          </template>
        </Card>

        <Card
          :title="t('overviewConsole.topAPIs')"
          :bordered="false"
        >
          <EmptyState
            v-if="!data.top_apis.length"
            :title="t('overviewConsole.noAPIActivity')"
          />
          <table
            v-else
            class="api-ranking"
          >
            <thead>
              <tr>
                <th scope="col">API</th>
                <th scope="col">{{ t('overview.requests') }}</th>
                <th scope="col">{{ t('overviewConsole.nonSuccess') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="api in data.top_apis"
                :key="api.id"
              >
                <th scope="row">
                  <Button
                    v-if="access.can('logs:read')"
                    type="text"
                    @click="openLogs(data, api.id)"
                  >
                    {{ api.name }}
                  </Button>
                  <span v-else>{{ api.name }}</span>
                </th>
                <td>{{ totalFormatter.format(api.total) }}</td>
                <td>{{ totalFormatter.format(api.failed) }}</td>
              </tr>
            </tbody>
          </table>
        </Card>
      </div>

      <Card
        :title="t('overviewConsole.resources')"
        :bordered="false"
      >
        <ul class="resource-grid">
          <li
            v-for="resource in resources"
            :key="resource.key"
          >
            <component
              :is="resource.icon"
              aria-hidden="true"
            />
            <Button
              v-if="access.can(resource.scope)"
              type="text"
              @click="emit('navigate', resource.key)"
            >
              {{ t(resource.title) }}
            </Button>
            <span v-else>{{ t(resource.title) }}</span>
            <strong>{{ totalFormatter.format(data[resource.key]) }}</strong>
          </li>
        </ul>
        <template v-if="visibleShortcuts.length">
          <h3 class="shortcuts-title">{{ t('overview.quickActions') }}</h3>
          <div class="dashboard-shortcuts">
            <Button
              v-for="action in visibleShortcuts"
              :key="action.page"
              @click="emit('navigate', action.page)"
            >
              <template #icon><component :is="action.icon" /></template>
              {{ t(action.label) }}
            </Button>
          </div>
        </template>
      </Card>
    </div>
  </PageView>
</template>

<style scoped>
.dashboard,
.summary-grid,
.traffic-grid,
.detail-grid {
  display: grid;
  gap: 16px;
  min-width: 0;
}
.summary-grid {
  grid-template-columns: repeat(auto-fit, minmax(min(155px, 100%), 1fr));
}
.rate-label {
  color: var(--color-text-2);
  font-size: 14px;
  margin: 0 0 8px;
  line-height: 22px;
}
.rate-value {
  margin: 0;
  color: var(--color-text-1);
  font-size: 26px;
  font-weight: 500;
  line-height: 1.5;
}
.traffic-grid {
  align-items: start;
  grid-template-columns: minmax(0, 1fr);
}
.traffic-grid.has-deployment {
  grid-template-columns: minmax(0, 2.5fr) minmax(250px, 1fr);
}
.detail-grid {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.period-caption {
  margin: 0 0 12px;
  color: var(--color-text-2);
  font-size: 12px;
}
.legend,
.dashboard-shortcuts,
.deployment-title {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 16px;
}
.legend {
  margin: 0 0 14px;
  font-size: 12px;
}
.legend span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.legend i {
  width: 9px;
  height: 9px;
  border-radius: 2px;
}
.success-color {
  background: rgb(var(--primary-6));
}
.failed-color {
  background: rgb(var(--red-6));
}
.chart {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 8px;
  padding: 6px 0 0;
}
.chart-ticks {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  align-items: end;
  margin: -7px 0;
  font-variant-numeric: tabular-nums;
}
.chart-ticks,
.chart-labels {
  font-size: 11px;
  color: var(--color-text-2);
}
.chart-plot {
  display: grid;
  grid-template-columns: repeat(var(--buckets), minmax(0, 1fr));
  position: relative;
  height: 190px;
}
.gridlines {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  pointer-events: none;
}
.gridlines i {
  border-top: 1px solid var(--color-border-2);
}
.chart-column {
  z-index: 1;
  display: flex;
  align-items: end;
  justify-content: center;
  padding: 0 1px;
  border: 0;
  background: transparent;
  cursor: default;
  min-width: 0;
}
.chart-column.opens-logs {
  cursor: pointer;
}
.chart-column:hover,
.chart-column:focus-visible {
  background: var(--color-fill-2);
}
.chart-bar {
  width: min(100%, 32px);
  display: flex;
  flex-direction: column;
  border-radius: 2px 2px 0 0;
  overflow: hidden;
  pointer-events: none;
}
.chart-bar i {
  flex-basis: 0;
}
.chart-labels {
  grid-column: 2;
  display: grid;
  grid-template-columns: repeat(var(--buckets), minmax(0, 1fr));
  white-space: nowrap;
}
.deployment-status {
  display: grid;
  gap: 12px;
}
.deployment-title strong {
  font-size: 26px;
  color: var(--color-text-1);
}
.deployment-status p {
  color: var(--color-text-2);
}
.reason-list,
.resource-grid {
  margin: 0;
  padding: 0;
  list-style: none;
}
.reason-list li {
  margin-bottom: 12px;
}
.reason-list li > div:first-child {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 4px;
}
.reason-track {
  height: 6px;
  background: var(--color-fill-2);
  border-radius: 4px;
}
.reason-track i {
  display: block;
  height: 100%;
  background: rgb(var(--red-6));
  border-radius: inherit;
}
.api-ranking {
  width: 100%;
  table-layout: fixed;
  border-collapse: collapse;
}
.api-ranking th,
.api-ranking td {
  padding: 6px;
  text-align: end;
  border-bottom: 1px solid var(--color-border-2);
  overflow-wrap: anywhere;
}
.api-ranking th:first-child {
  width: 50%;
  text-align: start;
}
.api-ranking :deep(.arco-btn) {
  white-space: normal;
  height: auto;
  text-align: start;
  padding-inline: 0;
  max-width: 100%;
  overflow-wrap: anywhere;
}
.resource-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(175px, 100%), 1fr));
  gap: 12px;
}
.resource-grid li {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 10px;
  background: var(--color-fill-1);
  border-radius: 4px;
}
.resource-grid :deep(.arco-btn) {
  padding-inline: 0;
  white-space: normal;
  height: auto;
  min-width: 0;
}
.resource-grid strong {
  margin-inline-start: auto;
  font-size: 16px;
}
.shortcuts-title {
  margin: 18px 0 10px;
  font-size: 14px;
  font-weight: 500;
}
@container workspace (max-width: 760px) {
  .traffic-grid.has-deployment,
  .detail-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
