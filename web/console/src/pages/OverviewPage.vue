<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { computed, ref, watch } from 'vue'
import { Alert, Button, RadioGroup, Radio } from '@arco-design/web-vue'
import { IconRight } from '@arco-design/web-vue/es/icon'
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
      { key: 'apis', label: 'API' },
      { key: 'groups', label: t('console.apiGroups') },
      { key: 'upstreams', label: t('console.upstreams') },
      { key: 'developers', label: t('common.developers') },
      { key: 'applications', label: t('overview.developerApplications') },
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
const columns = computed(() =>
  zh.value
    ? ['调用量', '成功率', '拒绝', '系统异常', 'HTTP P95']
    : ['Requests', 'Success', 'Rejected', 'Errors', 'HTTP P95'],
)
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
          <section v-if="showTraffic && data.total">
            <header>
              <h2>
                {{ zh ? 'API 排行' : 'API ranking'
                }}<template v-if="data.top_apis[sort].length">
                  · {{ zh ? '前' : 'Top ' }}{{ data.top_apis[sort].length }}</template
                >
              </h2>
              <RadioGroup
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
            >
              <thead>
                <tr>
                  <th scope="col">API</th>
                  <th
                    scope="col"
                    v-for="label in columns"
                    :key="label"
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
                  <td :data-label="columns[0]">{{ r.total.toLocaleString(locale) }}</td>
                  <td :data-label="columns[1]">{{ rate(r.success, r.total) }}</td>
                  <td :data-label="columns[2]">{{ r.rejected }}</td>
                  <td
                    :data-label="columns[3]"
                    :class="{ danger: r.errors }"
                  >
                    {{ r.errors }}
                  </td>
                  <td :data-label="columns[4]">
                    {{ ms(r.p95_ms) }}<small v-if="r.http_count">n={{ r.http_count }}</small>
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
              <h2>{{ zh ? '最近发布与变更' : 'Recent releases and changes' }}</h2>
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
              <h2>{{ zh ? '网关运行状态' : 'Gateway health' }}</h2>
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
                <div>
                  <span>{{ zh ? '就绪实例' : 'Ready instances' }}</span
                  ><span class="health-value">{{ deployment.ready }} / {{ deployment.total }}</span>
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
          <section v-if="visibleResources.length">
            <h2>{{ zh ? '资源概况' : 'Resources' }}</h2>
            <Button
              v-if="unavailable('resources')"
              :loading="busy"
              @click="retryModule('resources')"
              >{{ zh ? '加载失败，点击重试' : 'Load failed. Retry' }}</Button
            >
            <dl
              v-else
              class="facts"
            >
              <div
                v-for="resource in visibleResources"
                :key="resource.key"
              >
                <dt>
                  {{ resource.label }}
                </dt>
                <dd>
                  {{ data[resource.key]
                  }}<small v-if="resource.key === 'apis'"
                    >{{ zh ? '已发布' : 'Published' }} {{ data.published_apis }} ·
                    {{ zh ? '草稿' : 'Drafts' }} {{ data.draft_apis }}</small
                  >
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
.health {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  margin-bottom: var(--overview-gap);
  color: var(--color-text-2);
}
.health > div + div {
  border-inline-start: 1px solid var(--color-border-2);
  padding-inline-start: 16px;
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
.position {
  flex: none;
  color: var(--color-text-2);
  font-size: 12px;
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
  color: rgb(var(--red-6));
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
li + li {
  padding-top: 8px;
}
li {
  display: grid;
  grid-template-columns: 1fr minmax(60px, 24%) auto;
  align-items: center;
  gap: 8px;
  padding-bottom: 8px;
  border-bottom: 1px solid var(--color-border-1);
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
  .changes {
    order: 1;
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
