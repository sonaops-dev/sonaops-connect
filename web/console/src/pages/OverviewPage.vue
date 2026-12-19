<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { computed, ref, watch } from 'vue'
import { Alert, Button, RadioGroup, Radio } from '@arco-design/web-vue'
import GatewayIllustration from '../GatewayIllustration.vue'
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
  upstreams: number
  developers: number
  applications: number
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
const zh = computed(() => locale.value === 'zh-CN')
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
  const prev = d.previous
  return [
    {
      kind: 'volume',
      label: zh.value ? '请求总量' : 'Requests',
      value: d.total,
      current: d.total,
      previous: prev.total,
    },
    {
      kind: 'rate',
      label: zh.value ? '调用成功率' : 'Success rate',
      value: rate(d.success, d.total),
      current: d.total ? (100 * d.success) / d.total : null,
      previous: prev.total ? (100 * prev.success) / prev.total : null,
      points: true,
    },
    {
      kind: 'latency',
      label: zh.value ? 'HTTP P95 耗时' : 'HTTP P95 latency',
      value: ms(d.http.p95_ms),
      current: d.http.p95_ms,
      previous: prev.http.p95_ms,
    },
    {
      kind: 'errors',
      label: zh.value ? '系统异常' : 'System errors',
      value: d.errors,
      current: d.errors,
      previous: prev.errors,
    },
  ]
})
const resources = computed(
  () =>
    [
      { key: 'apis', icon: IconCode, label: 'API' },
      { key: 'groups', icon: IconLayers, label: t('console.apiGroups') },
      { key: 'upstreams', icon: IconCloud, label: t('console.upstreams') },
      { key: 'developers', icon: IconUserGroup, label: t('common.developers') },
      { key: 'applications', icon: IconApps, label: t('overview.developerApplications') },
    ] as const,
)
const visibleResources = computed(() => resources.value.filter((r) => access.can(r.key + ':read')))
const actions = computed<Record<string, string>>(() => ({
  'release.api': t('versions.changeKindApi'),
  'release.bundle': t('versions.changeKindBundle'),
  'release.rollback': t('versions.changeKindRollback'),
  'release.upstream': t('versions.changeKindUpstream'),
  'release.policy': t('versions.changeKindPolicy'),
  'release.system': t('versions.changeKindSystem'),
  'api.created': zh.value ? '新建 API' : 'Created API',
  'api.updated': zh.value ? '更新 API' : 'Updated API',
  'upstream.configuration_updated': zh.value ? '更新上游' : 'Updated upstream',
  'application.created': zh.value ? '创建应用' : 'Created app',
  'application.updated': zh.value ? '更新应用' : 'Updated app',
  'developer.updated': zh.value ? '更新开发者' : 'Updated developer',
}))
const canLogs = computed(() => access.can('logs:read'))
const deployment = computed(() => data.value?.deployment)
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
    label: zh.value ? '调用量' : 'Requests',
    value: (r: Rank) => r.total.toLocaleString(locale.value),
  },
  {
    key: 'success',
    label: zh.value ? '成功率' : 'Success',
    value: (r: Rank) => rate(r.success, r.total),
  },
  {
    key: 'rejected',
    label: zh.value ? '拒绝' : 'Rejected',
    value: (r: Rank) => r.rejected.toLocaleString(locale.value),
  },
  {
    key: 'errors',
    label: zh.value ? '系统异常' : 'Errors',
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
const alerts = computed(() => {
  const d = data.value
  const messages: string[] = []
  if (!d) return messages
  if (access.isAdmin() && !unavailable('deployment')) {
    const live = d.deployment?.status
    if (live === 'offline')
      messages.push(
        zh.value ? '网关离线，请检查实例心跳。' : 'Gateway offline. Check instance heartbeats.',
      )
    else if (live === 'partially_failed' || live === 'unavailable')
      messages.push(
        zh.value
          ? '网关未全部就绪，请查看部署详情。'
          : 'Some gateways are not ready. Check deployment details.',
      )
    if (
      d.confirmation &&
      ['partially_failed', 'unavailable', 'offline'].includes(d.confirmation.status)
    )
      messages.push(
        zh.value
          ? '发布未获全部实例确认，请核对部署记录。'
          : 'Release confirmation incomplete. Check deployment records.',
      )
  }
  if (showTraffic.value && d.errors > 0)
    messages.push(
      zh.value
        ? '发生 ' + d.errors + ' 次系统异常，请检查未成功原因。'
        : 'System errors (' + d.errors + '). Review unsuccessful requests.',
    )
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
    @range="changeRange"
    @refresh="refresh"
    @auto="refreshInBackground"
  >
    <template v-if="data">
      <Alert
        v-if="alerts.length"
        type="warning"
        >{{ alerts.join(' ') }}</Alert
      >
      <OverviewMetrics
        v-if="showTraffic"
        :items="metrics"
      />
      <div class="dashboard">
        <div class="stack">
          <OverviewTrend
            v-if="showTraffic"
            :data="data"
          >
            <template #empty>
              <span>{{ zh ? '所选时段没有请求。' : 'No requests in this range.' }}</span>
              <Button
                v-if="range !== '7d'"
                type="text"
                @click="changeRange('7d')"
                >{{ zh ? '查看近 7 天' : 'Show last 7 days' }}</Button
              >
              <Button
                v-else-if="access.can('apis:read')"
                type="text"
                @click="emit('navigate', 'apis')"
                >{{ zh ? '查看已配置的 API' : 'View configured APIs' }}</Button
              >
            </template>
          </OverviewTrend>
          <section v-else>
            <h2>{{ zh ? '请求统计' : 'Traffic' }}</h2>
            <Button
              :loading="busy"
              @click="retryModule('traffic')"
              >{{ zh ? '加载失败，点击重试' : 'Load failed. Retry' }}</Button
            >
          </section>
          <section
            v-if="showTraffic && data.total"
            class="ranking-panel"
          >
            <header>
              <h2>
                <IconBarChart aria-hidden="true" /> {{ zh ? 'API 排行' : 'API ranking'
                }}<template v-if="data.top_apis[sort].length">
                  · {{ zh ? '前' : 'Top ' }}{{ data.top_apis[sort].length }}</template
                >
              </h2>
              <RadioGroup
                class="sort"
                v-model="sort"
                size="small"
                type="button"
              >
                <Radio value="volume">{{ zh ? '调用量' : 'Volume' }}</Radio
                ><Radio value="rejected">{{ zh ? '拒绝' : 'Rejected' }}</Radio
                ><Radio value="errors">{{ zh ? '系统异常' : 'Errors' }}</Radio
                ><Radio value="latency">{{ zh ? '响应耗时' : 'Latency' }}</Radio>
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
                          >{{ r.name }}</a
                        ><span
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
            <p v-else>{{ zh ? '没有符合条件的 API。' : 'No matching APIs.' }}</p>
          </section>
          <section
            v-if="recentVisible"
            class="changes"
          >
            <header>
              <h2>
                <IconHistory aria-hidden="true" />{{
                  zh ? '最近发布与变更' : 'Recent releases and changes'
                }}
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
              >{{ zh ? '加载失败，点击重试' : 'Load failed. Retry' }}</Button
            >
            <p v-else-if="!data.changes.length">
              {{ zh ? '暂无可见变更。' : 'No changes to show.' }}
            </p>
            <ul v-else>
              <li
                v-for="(c, i) in data.changes"
                :key="i"
              >
                <span
                  >{{ actions[c.action] || (zh ? '配置变更' : 'Configuration change') }}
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
              <h2>
                <IconStorage aria-hidden="true" />{{ zh ? '网关运行状态' : 'Gateway health' }}
              </h2>
              <Button
                v-if="data.active_version"
                type="text"
                size="small"
                @click="navigate('versions', { deployment: String(data.active_version) })"
                >{{ zh ? '部署详情' : 'Details' }}<IconRight
              /></Button>
            </header>
            <Button
              v-if="unavailable('deployment')"
              :loading="busy"
              @click="retryModule('deployment')"
              >{{ zh ? '加载失败，点击重试' : 'Load failed. Retry' }}</Button
            >
            <template v-else-if="deployment">
              <div class="health">
                <GatewayIllustration class="gateway" />
                <div>
                  <span>{{ zh ? '就绪实例' : 'Ready instances' }}</span
                  ><span class="health-value">{{ deployment.ready }} / {{ deployment.total }}</span>
                  <i
                    v-if="deployment.total"
                    class="meter readiness"
                    aria-hidden="true"
                    ><span :style="{ width: (deployment.ready * 100) / deployment.total + '%' }"
                  /></i>
                </div>
                <div>
                  <span>{{ zh ? '当前版本' : 'Current release' }}</span
                  ><span class="health-value">{{
                    data.active_version ? '#' + data.active_version : '-'
                  }}</span>
                </div>
              </div>
              <dl class="facts">
                <div>
                  <dt>{{ zh ? '当前在线' : 'Live status' }}</dt>
                  <dd>
                    <StatusText
                      :status="deploymentLabels[deployment.status].status"
                      :text="t(deploymentLabels[deployment.status].text)"
                    />
                  </dd>
                </div>
                <div v-if="data.confirmation">
                  <dt>{{ zh ? '发布确认' : 'At release' }}</dt>
                  <dd>
                    <StatusText
                      :status="deploymentLabels[data.confirmation.status].status"
                      :text="t(deploymentLabels[data.confirmation.status].text)"
                    />
                  </dd>
                </div>
                <div v-if="data.published_by">
                  <dt>{{ zh ? '发布人' : 'Released by' }}</dt>
                  <dd>{{ data.published_by }}</dd>
                </div>
                <div v-if="data.published_at">
                  <dt>{{ zh ? '发布时间' : 'Published' }}</dt>
                  <dd>{{ timestamp(data.published_at) }}</dd>
                </div>
              </dl>
            </template>
            <p v-else>{{ zh ? '尚无发布版本。' : 'No releases yet.' }}</p>
          </section>
          <section v-if="showTraffic && data.total">
            <header>
              <h2>
                <IconExclamationCircle aria-hidden="true" />
                {{ zh ? '未成功原因' : 'Unsuccessful requests' }} ·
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
              {{ zh ? '此时段所有请求均成功。' : 'All requests succeeded.' }}
            </p>
            <div
              v-for="r in data.reasons.slice(0, expanded ? undefined : 5)"
              :key="r.category + r.reason"
              class="reason"
            >
              <span>{{ t(`callLogs.reason.${r.reason}`) }}</span
              ><span>{{ r.count }} · {{ rate(r.count, data.total - data.success) }}</span>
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
              >{{ expanded ? (zh ? '收起' : 'Less') : zh ? '查看全部' : 'Show all' }}</Button
            >
          </section>
          <section
            v-if="visibleResources.length"
            class="resource-panel"
          >
            <h2><IconLayers aria-hidden="true" />{{ zh ? '资源概况' : 'Resources' }}</h2>
            <Button
              v-if="unavailable('resources')"
              :loading="busy"
              @click="retryModule('resources')"
              >{{ zh ? '加载失败，点击重试' : 'Load failed. Retry' }}</Button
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
                  <small>{{ zh ? '已发布' : 'Published' }} {{ data.published_apis }}</small>
                  <small>{{ zh ? '草稿' : 'Drafts' }} {{ data.draft_apis }}</small>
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
