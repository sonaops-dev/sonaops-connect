<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button, Badge, RadioGroup, Radio } from '@arco-design/web-vue'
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
const { data, busy, status, error, refresh, refreshInBackground } = usePageData(async () => {
  const selected = range.value
  const snapshot = await admin.get<Overview>('overview/workspace?range=' + selected)
  return { ...snapshot, selected }
}, undefined)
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
const failure = computed(() => {
  const d = deployment.value
  if (!d || d.status === 'effective') return ''
  if (d.status === 'offline' || !d.total)
    return zh.value
      ? '未检测到在线实例，请检查网关心跳。'
      : 'No online instances. Check gateway heartbeats.'
  if (d.status === 'partially_failed' || d.status === 'unavailable')
    return zh.value
      ? '存在未就绪的实例，请展开部署详情排查。'
      : 'Inspect deployment details for unready instances.'
  return zh.value ? '等待网关加载当前版本。' : 'Waiting for gateways to load the current version.'
})
function navigate(page: string, params: Record<string, string>) {
  emit('navigate', page, new URLSearchParams(params))
}
function ms(n: number | null) {
  return n === null ? '-' : n.toLocaleString(locale.value) + ' ms'
}
function logs(params: URLSearchParams) {
  if (canLogs.value) emit('navigate', 'logs', params)
}
function drill(filters: Record<string, string> = {}) {
  if (data.value)
    logs(new URLSearchParams({ from: data.value.from, to: data.value.to, ...filters }))
}
function metricLogs(index: number) {
  if (!data.value) return
  if (index === 1) return drill({ result_group: 'unsuccessful' })
  if (index === 2)
    return drill({ protocol: 'http', min_latency_ms: String(data.value.http.p95_ms) })
  if (index === 3) return drill({ result_group: 'errors' })
  drill()
}
function unavailable(part: string) {
  return data.value?.unavailable.includes(part)
}
const recentVisible = computed(() => access.isAdmin() || access.can('audit:read'))
const diagnose = computed(() => (zh.value ? '查看未成功请求' : 'Inspect unsuccessful requests'))
const showTraffic = computed(() => !unavailable('traffic'))
</script>
<template>
  <OverviewShell
    :title="zh ? '运行概览' : 'Operations overview'"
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
      <div
        class="summary"
        v-if="showTraffic || deployment"
      >
        <template v-if="showTraffic">
          <span v-if="!data.total">{{ zh ? '暂无调用' : 'No requests' }}</span>
          <span v-else-if="data.success === data.total">{{
            zh ? '全部调用成功' : 'All requests succeeded'
          }}</span>
          <template v-else>
            <button
              v-for="key in (['errors', 'rejected', 'canceled'] as const).filter((k) => data?.[k])"
              :key="key"
              :disabled="!canLogs"
              @click="drill({ result_group: key })"
            >
              <Badge :color="colors[key]" />
              {{
                {
                  errors: zh ? '系统异常' : 'System errors',
                  rejected: zh ? '请求拒绝' : 'Rejected',
                  canceled: zh ? '客户端中断' : 'Canceled',
                }[key]
              }}
              {{ data[key] }}
            </button>
            <span v-if="!data.errors">{{ zh ? '无系统异常' : 'No system errors' }}</span>
          </template></template
        >
        <span v-if="deployment"
          >{{ zh ? '网关就绪' : 'Gateways ready' }} {{ deployment.ready }} /
          {{ deployment.total }}</span
        >
        <span v-if="data.confirmation"
          >{{ zh ? '发布确认' : 'Release confirmation' }} ·
          {{ t(deploymentLabels[data.confirmation.status].text) }}</span
        >
      </div>
      <OverviewMetrics
        v-if="showTraffic"
        :items="metrics"
      >
        <template #value="{ item, index }">
          <button
            class="number"
            :title="index === 1 ? diagnose : zh ? '查看请求日志' : 'View request logs'"
            :disabled="!canLogs || item.current == null"
            :class="{ danger: index === 3 && data.errors > 0 }"
            @click="metricLogs(index)"
          >
            {{ item.value.toLocaleString(locale) }}
          </button>
        </template>
      </OverviewMetrics>
      <div class="dashboard">
        <div class="stack">
          <OverviewTrend
            v-if="showTraffic"
            :data="data"
            :disabled="!canLogs"
            @logs="logs"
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
              @click="refresh"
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
              class="ranking"
            >
              <thead>
                <tr>
                  <th>API</th>
                  <th>{{ zh ? '调用量' : 'Requests' }}</th>
                  <th>{{ zh ? '成功率' : 'Success' }}</th>
                  <th>{{ zh ? '拒绝' : 'Rejected' }}</th>
                  <th>{{ zh ? '系统异常' : 'Errors' }}</th>
                  <th>HTTP P95</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(r, index) in data.top_apis[sort]"
                  :key="r.id"
                >
                  <th>
                    <div class="endpoint">
                      <span class="position">{{ index + 1 }}</span>
                      <div>
                        <button
                          :disabled="!access.can('apis:read', 'api', r.id)"
                          @click="navigate('apis', { id: r.id })"
                        >
                          {{ r.name }}</button
                        ><small><HttpMethod :method="r.method" /> {{ r.path }}</small>
                      </div>
                    </div>
                  </th>
                  <td>
                    <button
                      :disabled="!canLogs"
                      @click="drill({ api_id: r.id })"
                    >
                      {{ r.total.toLocaleString(locale) }}
                    </button>
                  </td>
                  <td>
                    <button
                      :disabled="!canLogs"
                      :title="diagnose"
                      @click="drill({ api_id: r.id, result_group: 'unsuccessful' })"
                    >
                      {{ rate(r.success, r.total) }}
                    </button>
                  </td>
                  <td>
                    <button
                      :disabled="!canLogs"
                      @click="drill({ api_id: r.id, result_group: 'rejected' })"
                    >
                      {{ r.rejected }}
                    </button>
                  </td>
                  <td>
                    <button
                      :class="{ danger: r.errors }"
                      :disabled="!canLogs"
                      @click="drill({ api_id: r.id, result_group: 'errors' })"
                    >
                      {{ r.errors }}
                    </button>
                  </td>
                  <td>
                    <button
                      :disabled="!canLogs || r.p95_ms === null"
                      @click="
                        drill({ api_id: r.id, protocol: 'http', min_latency_ms: String(r.p95_ms) })
                      "
                    >
                      {{ ms(r.p95_ms) }}<small v-if="r.http_count"> · n={{ r.http_count }}</small>
                    </button>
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
              @click="refresh"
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
              @click="refresh"
              >{{ zh ? '加载失败，点击重试' : 'Load failed. Retry' }}</Button
            >
            <template v-else-if="deployment">
              <div class="health">
                <div>
                  <span>{{ zh ? '就绪实例' : 'Ready instances' }}</span
                  ><strong>{{ deployment.ready }} / {{ deployment.total }}</strong>
                </div>
                <div>
                  <span>{{ zh ? '当前版本' : 'Current release' }}</span
                  ><strong>{{ data.active_version ? '#' + data.active_version : '-' }}</strong>
                </div>
              </div>
              <dl class="facts">
                <div>
                  <dt>{{ zh ? '当前在线' : 'Live status' }}</dt>
                  <dd>
                    <Badge
                      :status="deploymentLabels[deployment.status].status"
                      :text="t(deploymentLabels[deployment.status].text)"
                    />
                  </dd>
                </div>
                <div v-if="data.confirmation">
                  <dt>{{ zh ? '发布确认' : 'At release' }}</dt>
                  <dd>
                    <Badge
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
              <p v-if="failure">{{ failure }}</p>
            </template>
            <p v-else>{{ zh ? '尚无发布版本。' : 'No releases yet.' }}</p>
          </section>
          <section v-if="showTraffic && data.total">
            <header>
              <h2>{{ zh ? '未成功原因' : 'Unsuccessful requests' }}</h2>
              <Button
                size="small"
                type="text"
                :disabled="!canLogs"
                @click="drill({ result_group: 'unsuccessful' })"
                >{{ (data.total - data.success).toLocaleString(locale) }} {{ zh ? '次' : 'requests'
                }}<IconRight v-if="canLogs"
              /></Button>
            </header>
            <p v-if="!data.reasons.length">
              {{ zh ? '此时段所有请求均成功。' : 'All requests succeeded.' }}
            </p>
            <button
              v-for="r in data.reasons.slice(0, expanded ? undefined : 5)"
              :key="r.category + r.reason"
              class="reason"
              :disabled="!canLogs"
              @click="drill({ termination_reason: r.reason, result_group: r.category })"
            >
              <span>{{ t(`callLogs.reason.${r.reason}`) }}</span
              ><span>{{ r.count }} · {{ rate(r.count, data.total - data.success) }}</span>
              <i
                ><b
                  :style="{
                    width: (r.count * 100) / (data.total - data.success) + '%',
                    background: colors[r.category],
                  }"
              /></i>
            </button>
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
              @click="refresh"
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
                  <button @click="emit('navigate', resource.key)">{{ resource.label }}</button>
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
  gap: 16px;
  font-variant-numeric: tabular-nums;
}
.dashboard > :only-child {
  grid-column: 1/-1;
}
.stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}
section:not(.trend) {
  border-radius: var(--overview-radius);
  background: var(--color-bg-2);
  padding: 20px;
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
header {
  margin-bottom: 16px;
}
h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 500;
  line-height: 24px;
}
.health {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  background: var(--color-fill-1);
  border-radius: 6px;
  padding: 12px 16px;
  margin-bottom: 10px;
  color: var(--color-text-2);
}
.health strong {
  display: block;
  font-size: 22px;
  font-weight: 500;
  line-height: 32px;
  color: var(--color-text-1);
}
.endpoint {
  display: flex;
  align-items: center;
  gap: 14px;
}
.position {
  flex: none;
  width: 24px;
  line-height: 24px;
  border-radius: 6px;
  color: var(--color-text-2);
  background: var(--color-fill-2);
  text-align: center;
  font-size: 12px;
}
tr:first-child .position {
  color: rgb(var(--primary-6));
  background: var(--color-primary-light-1);
}
.endpoint small {
  font-family: monospace;
  font-size: 13px;
  color: var(--color-text-3);
}
.stack > section > :last-child {
  margin-bottom: 0;
}
.facts,
ul {
  margin: 0;
  padding: 0;
}
h2 + .facts {
  margin-top: 16px;
}
.facts > div {
  padding: 6px 0;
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
button:not(.arco-btn) {
  padding: 0;
  border: none;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: pointer;
  text-align: inherit;
}
button:not(.arco-btn):disabled {
  cursor: default;
}
button:not(.arco-btn):enabled:hover,
th button:enabled {
  color: rgb(var(--primary-6));
}
button.danger:not(.arco-btn) {
  color: rgb(var(--red-6));
}
.summary {
  display: flex;
  gap: 8px 20px;
  flex-wrap: wrap;
  align-items: center;
  color: var(--color-text-2);
}
.summary button:enabled,
.ranking td button:enabled,
button.number:enabled {
  text-decoration: underline dotted var(--color-text-3);
  text-underline-offset: 4px;
}
.ranking {
  width: 100%;
  border-collapse: collapse;
  font-size: 14px;
}
.ranking :is(th, td) {
  text-align: right;
  padding: 9px 8px;
  border-bottom: 1px solid var(--color-border-2);
  font-weight: 400;
  white-space: nowrap;
}
.ranking th:first-child {
  width: 42%;
  text-align: left;
  white-space: normal;
  overflow-wrap: anywhere;
}
.ranking thead {
  background: var(--color-fill-1);
  color: var(--color-text-2);
}
.ranking tbody tr:hover {
  background: var(--color-fill-1);
}
button.reason {
  display: grid;
  grid-template-columns: 1fr auto;
  width: 100%;
  gap: 8px;
  margin: 16px 0;
  align-items: center;
}
.reason i,
.reason b {
  display: block;
  height: 5px;
  border-radius: 2px;
}
.reason i {
  grid-column: 1/-1;
  background: var(--color-fill-2);
}
li {
  display: grid;
  grid-template-columns: 1fr minmax(60px, 24%) auto;
  align-items: center;
  gap: 12px;
  padding: 10px 0;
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
@container panel (max-width:760px) {
  .ranking,
  .ranking tbody {
    display: block;
  }
  .ranking tr {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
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
  .ranking thead th:first-child {
    display: none;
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
