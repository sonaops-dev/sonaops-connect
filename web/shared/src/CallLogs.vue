<script setup lang="ts">
import CallAnalysis from './CallAnalysis.vue'
import CallTiming from './CallTiming.vue'
import StatusText from './StatusText.vue'
import ListToolbar from './ListToolbar.vue'
import CopyButton from './CopyButton.vue'
import WorkspaceDrawer from './WorkspaceDrawer.vue'
import { t } from './locale'
import { Alert, Button, RangePicker, Input, Select } from '@arco-design/web-vue'
import { IconClose, IconDown, IconUp } from '@arco-design/web-vue/es/icon'
import { computed, onUnmounted, ref, watch } from 'vue'
import DataTable from './DataTable.vue'
import EmptyState from './EmptyState.vue'
import PageSkeleton from './PageSkeleton.vue'
import {
  APIError,
  callOutcomes,
  callReasons,
  callProtocols,
  callResultGroups,
  message,
  request,
  requestResponse,
  timestamp,
  uiMessage,
} from './api'
import type { CallLog } from './api'
import type { LoadStatus } from './pageData'

const props = defineProps<{ endpoint: string; params: URLSearchParams }>()
const emit = defineEmits<{ filters: [params: URLSearchParams] }>()
const statusCodes = [200, 201, 204, 400, 401, 403, 404, 409, 422, 429, 500, 502, 503, 504].map(
  String,
)
const choices = computed(() => ({
  result_group: [...callResultGroups, 'unsuccessful' as const].map((value) => ({
    value,
    label: t(`callLogs.group.${value}`),
  })),
  protocol: callProtocols.map((value) => ({ value, label: t(`callLogs.protocol.${value}`) })),
  outcome: callOutcomes.map((value) => ({ value, label: t(`callLogs.outcome.${value}`) })),
  termination_reason: callReasons.map((value) => ({ value, label: t(`callLogs.reason.${value}`) })),
}))
const advancedFields = [
  { key: 'protocol', label: 'callLogs.protocol' },
  { key: 'outcome', label: 'callLogs.terminalOutcome' },
  { key: 'termination_reason', label: 'callLogs.terminationReason' },
] as const
const ranges = [15, 60, 1440].map((minutes) => ({
  label: minutes < 60 ? '15 min' : minutes / 60 + ' h',
  value: () => {
    const end = new Date()
    return [new Date(end.getTime() - minutes * 60000), end] as [Date, Date]
  },
}))
const resourceFilters = [
  {
    field: 'application',
    id: 'application_id',
    label: 'common.application',
    placeholder: 'callLogs.applicationExample',
  },
  { field: 'api', id: 'api_id', label: 'common.api', placeholder: 'callLogs.apiExample' },
] as const
const emptyFilter = {
  application_id: '',
  api_id: '',
  application: '',
  api: '',
  request_id: '',
  trace_id: '',
  version_id: '',
  status: '',
  result_group: '',
  protocol: '',
  outcome: '',
  termination_reason: '',
  min_latency_ms: '',
  from: '',
  to: '',
}
type LogFilter = typeof emptyFilter
const filterKeys = Object.keys(emptyFilter) as (keyof LogFilter)[]
const filter = ref({ ...emptyFilter })
const appliedFilter = ref({ ...emptyFilter })
const advanced = ref(false)
const advancedCount = computed(
  () =>
    [
      filter.value.trace_id,
      filter.value.version_id,
      filter.value.protocol,
      filter.value.status,
      filter.value.outcome,
      filter.value.termination_reason,
      filter.value.min_latency_ms,
    ].filter(Boolean).length,
)

function readFilters(params: URLSearchParams) {
  const current = { ...emptyFilter }
  for (const key of filterKeys) current[key] = params.get(key) ?? ''
  if (props.endpoint !== '/manage/admin/logs') {
    current.trace_id = ''
    current.version_id = ''
  }
  return current
}
function paramsFor(query: LogFilter) {
  const params = new URLSearchParams()
  for (const key of filterKeys) if (query[key]) params.set(key, query[key])
  return params
}
function logTime(value: string) {
  // Preserve the fractional precision of UTC audit records.
  const iso = /(?:Z|[+]00:00)$/.test(value) ? value : new Date(value).toISOString()
  return iso.replace('T', ' ').replace(/(?:Z|[+]00:00)$/, '')
}
function utcInput(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? undefined : date.getTime()
}
// Keep exact server timestamps until the user edits the picker. Dashboard
// boundaries can contain microseconds beyond Date's millisecond precision.
const range = computed(() => {
  const start = utcInput(filter.value.from)
  const end = utcInput(filter.value.to)
  return start != null && end != null ? [start, end] : undefined
})
function changeRange(value: unknown) {
  const values = Array.isArray(value) ? value : []
  filter.value.from = values[0] != null ? new Date(values[0]).toISOString() : ''
  filter.value.to = values[1] != null ? new Date(values[1]).toISOString() : ''
}
const hasAppliedFilter = computed(() => Object.values(appliedFilter.value).some(Boolean))
const showAppliedFilters = computed(
  () =>
    filterKeys.some((key) => appliedFilter.value[key] !== filter.value[key].trim()) ||
    (!advanced.value && advancedCount.value > 0) ||
    Boolean(appliedFilter.value.from) !== Boolean(appliedFilter.value.to),
)
const loading = ref(false)
const error = ref('')
const rows = ref<CallLog[]>([])
const retainedFrom = ref<string>()
const clippedRange = computed(() => {
  const start = appliedFilter.value.from || appliedFilter.value.to
  return !!start && Date.parse(start) < Date.parse(retainedFrom.value ?? '')
})
const hasLoaded = ref(false)
const loadStatus = ref<LoadStatus>('initial-loading')
const selected = ref<CallLog>()
const detailFailed = ref(false)
let detailRevision = 0

async function openDetail(row: CallLog) {
  const current = ++detailRevision
  selected.value = row
  detailFailed.value = false
  if (props.endpoint !== '/manage/admin/logs' || row.diagnostics) return
  try {
    const query = new URLSearchParams({ request_id: row.request_id, from: row.occurred_at })
    const result = await request<CallLog[]>(props.endpoint + '?' + query)
    if (current !== detailRevision || selected.value?.cursor !== row.cursor) return
    const exact = result.find((item) => item.cursor === row.cursor)
    if (exact?.diagnostics) selected.value = exact
    else {
      selected.value = undefined
      void load()
    }
  } catch (err) {
    if (current !== detailRevision || selected.value?.cursor !== row.cursor) return
    if (err instanceof APIError && (err.status === 401 || err.status === 403)) {
      selected.value = undefined
      rows.value = []
      void load()
    } else detailFailed.value = true
  }
}

const pageSize = 20
const cursors = ref([''])
const hasOlder = ref(false)
const batchRevision = ref(0)
const failedPage = ref<number>()
let revision = 0
onUnmounted(() => {
  detailRevision++
  revision++
})
async function load(page?: number, fromRoute = false) {
  if (loading.value && !fromRoute) return
  const current = ++revision
  loading.value = true
  error.value = ''
  failedPage.value = undefined
  loadStatus.value = hasLoaded.value ? 'refreshing' : 'initial-loading'
  try {
    const submitted = { ...(page !== undefined ? appliedFilter.value : filter.value) }
    for (const key of filterKeys) submitted[key] = submitted[key].trim()
    const query = paramsFor(submitted)
    const params = new URLSearchParams(query)
    params.set('limit', String(pageSize + 1))
    const before =
      page === undefined ? '' : (cursors.value[page] ?? rows.value.at(-1)?.cursor ?? '')
    if (before) params.set('before', before)
    const response = await requestResponse(props.endpoint + '?' + params)
    const result = (await response.json()) as CallLog[]
    if (current !== revision) return
    retainedFrom.value = response.headers.get('Sonaops-Log-Retained-From') ?? undefined
    rows.value = result.slice(0, pageSize)
    if (
      fromRoute &&
      props.endpoint === '/manage/portal/logs' &&
      submitted.request_id &&
      submitted.application_id &&
      submitted.api_id &&
      result.length === 1 &&
      result[0]?.request_id === submitted.request_id
    )
      selected.value = result[0]
    hasOlder.value = result.length > pageSize
    cursors.value = [...cursors.value.slice(0, page ?? 0), before]
    appliedFilter.value = submitted
    if (!fromRoute && page === undefined) emit('filters', query)
    batchRevision.value++
    hasLoaded.value = true
    loadStatus.value = 'ready'
  } catch (err) {
    if (current !== revision) return
    failedPage.value = page
    if (err instanceof APIError && (err.status === 401 || err.status === 403)) {
      loadStatus.value = err.status === 401 ? 'unauthenticated' : 'forbidden'
      hasLoaded.value = false
      selected.value = undefined
      rows.value = []
      retainedFrom.value = undefined
      cursors.value = ['']
      failedPage.value = undefined
      error.value = err.status === 401 ? 'common.sessionExpired' : message(err)
    } else {
      loadStatus.value = hasLoaded.value ? 'stale' : 'initial-error'
      error.value = message(err)
    }
  } finally {
    if (current === revision) loading.value = false
  }
}
function viewTrace(trace_id: string) {
  filter.value = { ...appliedFilter.value, trace_id }
  advanced.value = true
  void reload()
}
function reload() {
  return load()
}
function pageBy(offset: number) {
  return load(cursors.value.length - 1 + offset)
}
function clearFilters() {
  filter.value = { ...emptyFilter }
  advanced.value = false
  void reload()
}
const tone = {
  success: 'success',
  rejected: 'warning',
  canceled: 'normal',
  errors: 'danger',
} as const
function outcomeLabel(row: CallLog) {
  return row.result_group === 'success'
    ? t('callLogs.group.success')
    : t(`callLogs.reason.${row.termination_reason}`)
}
function formatName(row: CallLog) {
  switch (row.response_format) {
    case 'websocket':
      return 'WebSocket'
    case 'unmatched':
      return t('callLogs.protocol.unmatched')
    default:
      return row.response_format.toUpperCase()
  }
}
function duration(row: CallLog) {
  if (row.protocol === 'stream')
    return row.event_count > 0
      ? t('callLogs.firstEventShort') + ' ' + row.first_event_ms + ' ms'
      : t('callLogs.noEvent')
  return (row.protocol === 'websocket' ? t('callLogs.session') + ' ' : '') + row.latency_ms + ' ms'
}
function debugLink(row: CallLog) {
  return '#debug?' + new URLSearchParams({ api: row.api_id, application_id: row.app_id })
}
function applicationName(row: CallLog) {
  return row.app_name || t(row.app_id ? 'callLogs.unknownApp' : 'callLogs.unidentifiedApp')
}
function apiName(row: CallLog) {
  return row.api_name || t(row.api_id ? 'callLogs.unknownApi' : 'callLogs.unmatchedApi')
}
function resourceLabel(query: typeof emptyFilter, field: 'application' | 'api') {
  if (field === 'application' && query.application_id) {
    const row = rows.value.find((entry) => entry.app_id === query.application_id)
    return row?.app_name || t('callLogs.selectedApp')
  }
  if (field === 'api' && query.api_id) {
    const row = rows.value.find((entry) => entry.api_id === query.api_id)
    return row?.api_name || t('callLogs.selectedApi')
  }
  return query[field]
}
watch(
  () => props.params.toString(),
  () => {
    const next = readFilters(props.params)
    if (
      hasLoaded.value &&
      !loading.value &&
      filterKeys.every((key) => next[key] === appliedFilter.value[key])
    )
      return
    filter.value = next
    advanced.value = advancedCount.value > 0
    selected.value = undefined
    void load(undefined, true)
  },
  { immediate: true },
)
</script>

<template>
  <section
    class="panel list-surface logs"
    :aria-busy="loading"
  >
    <ListToolbar
      as="form"
      autocomplete="off"
      @submit.prevent="reload"
    >
      <template
        v-for="{ field, id, label, placeholder } in resourceFilters"
        :key="field"
      >
        <Button
          v-if="filter[id]"
          class="list-toolbar__field exact-filter"
          :class="field"
          :aria-label="t('callLogs.removeFilter', { name: resourceLabel(filter, field) })"
          :disabled="loading"
          @click="filter[id] = ''"
        >
          <span>{{ t(label) }} · {{ resourceLabel(filter, field) }}</span>
          <IconClose />
        </Button>
        <Input
          v-else
          class="list-toolbar__field"
          :class="field"
          v-model="filter[field]"
          :max-length="256"
          :placeholder="t(placeholder)"
          :input-attrs="{ 'aria-label': t(label) }"
          :disabled="loading"
          allow-clear
        />
      </template>
      <div
        class="list-toolbar__field log-range"
        role="group"
        :aria-label="t('callLogs.rangeUTC')"
      >
        <RangePicker
          style="width: 100%"
          separator="→"
          :model-value="range"
          :placeholder="[t('callLogs.start'), t('callLogs.end')]"
          show-time
          allow-clear
          :shortcuts="ranges"
          value-format="timestamp"
          :utc-offset="0"
          format="YYYY-MM-DD HH:mm:ss.SSS"
          :disabled="loading"
          @change="changeRange"
          ><template #extra>{{ t('callLogs.rangeUTC') }}</template></RangePicker
        >
      </div>
      <Select
        class="list-toolbar__field log-group"
        :model-value="filter.result_group || undefined"
        :options="choices.result_group"
        :disabled="loading"
        :placeholder="t('callLogs.resultGroup')"
        :aria-label="t('callLogs.resultGroup')"
        allow-clear
        @change="filter.result_group = String($event ?? '')"
      />
      <Input
        class="list-toolbar__field log-request"
        v-model="filter.request_id"
        :disabled="loading"
        allow-clear
        :max-length="256"
        :placeholder="t('callLogs.requestExample')"
        :input-attrs="{ 'aria-label': t('audit.requestId') }"
      />
      <div class="list-toolbar__actions">
        <CallAnalysis
          v-if="endpoint === '/manage/admin/logs' && loadStatus === 'ready' && !loading"
          :query="paramsFor(appliedFilter).toString()"
          @trace="viewTrace"
        />
        <Button
          html-type="submit"
          type="primary"
          :loading="loading"
          >{{ t('common.search') }}</Button
        >
        <Button
          :disabled="loading"
          @click="clearFilters"
          >{{ t('callLogs.clearFilters') }}</Button
        >
        <Button
          type="text"
          :aria-expanded="advanced"
          @click="advanced = !advanced"
        >
          {{ t(advanced ? 'callLogs.collapse' : 'callLogs.advanced')
          }}{{ !advanced && advancedCount ? ' (' + advancedCount + ')' : '' }}
          <IconUp v-if="advanced" /><IconDown v-else />
        </Button>
      </div>
      <template
        v-if="advanced"
        #advanced
      >
        <div
          class="list-toolbar__field"
          :class="key"
          v-for="{ key, label } in advancedFields"
          :key="key"
        >
          <Select
            :model-value="filter[key] || undefined"
            :options="choices[key]"
            :disabled="loading"
            :placeholder="t(label)"
            :aria-label="t(label)"
            allow-clear
            allow-search
            @change="filter[key] = String($event ?? '')"
          />
        </div>
        <Input
          v-if="endpoint === '/manage/admin/logs'"
          class="list-toolbar__field log-request"
          v-model="filter.version_id"
          :disabled="loading"
          allow-clear
          :max-length="19"
          :placeholder="t('callAnalysis.version')"
          :input-attrs="{ 'aria-label': t('callAnalysis.version'), inputmode: 'numeric' }"
        />
        <Input
          v-if="endpoint === '/manage/admin/logs'"
          class="list-toolbar__field log-request"
          v-model="filter.trace_id"
          :disabled="loading"
          allow-clear
          :max-length="32"
          :placeholder="t('audit.traceId')"
          :input-attrs="{ 'aria-label': t('audit.traceId') }"
        />
        <div class="list-toolbar__field log-status">
          <Select
            :model-value="filter.status || undefined"
            :options="statusCodes"
            :disabled="loading"
            :placeholder="t('catalog.httpStatus')"
            :aria-label="t('catalog.httpStatus')"
            allow-create
            allow-search
            allow-clear
            @change="filter.status = String($event ?? '')"
          />
        </div>
        <Input
          class="list-toolbar__field log-latency"
          :class="{ stream: filter.protocol === 'stream' }"
          v-model="filter.min_latency_ms"
          :disabled="loading"
          :placeholder="
            t(filter.protocol === 'stream' ? 'callLogs.minFirstEvent' : 'callLogs.minLatency')
          "
          allow-clear
          :input-attrs="{
            type: 'number',
            inputmode: 'numeric',
            min: 0,
            max: 2147483647,
            step: 1,
            'aria-label': t('callLogs.minLatency'),
          }"
        >
          <template #suffix>ms</template>
        </Input>
        <span
          class="filter-hint"
          v-if="filter.min_latency_ms && filter.protocol !== 'http'"
          >{{ t('callLogs.latencyHint') }}</span
        >
      </template>
    </ListToolbar>
    <Alert
      v-if="error"
      type="error"
      role="alert"
      ><span v-if="loadStatus === 'forbidden'">{{ t('pageView.forbidden') }} </span
      >{{ uiMessage(error) }}
      <span v-if="loadStatus === 'stale'">{{ t('callLogs.previousResults') }}</span>
      <a
        v-if="loadStatus === 'unauthenticated'"
        href="/auth/login"
        >{{ t('pageView.signIn') }}</a
      >
      <Button
        type="text"
        @click="load(failedPage)"
        >{{ t('pageView.refresh') }}</Button
      ></Alert
    >
    <PageSkeleton
      v-if="loadStatus === 'initial-loading'"
      layout="list"
    />
    <template v-if="hasLoaded">
      <Alert
        v-if="clippedRange"
        type="warning"
        >{{ t('callLogs.retainedFrom', { available: timestamp(retainedFrom) }) }}</Alert
      >
      <div
        v-if="showAppliedFilters && hasAppliedFilter"
        class="results-note"
        role="status"
      >
        <p>
          {{ t('callLogs.appliedFilters') }}
          <template
            v-for="{ field, id, label } in resourceFilters"
            :key="field"
          >
            <span v-if="appliedFilter[id] || appliedFilter[field]"
              >{{ t(label) }} · {{ resourceLabel(appliedFilter, field) }}
            </span>
          </template>
          <span v-if="appliedFilter.version_id"
            >{{ t('callAnalysis.version') }} · {{ appliedFilter.version_id }}</span
          >
          <span v-if="appliedFilter.trace_id"
            >{{ t('audit.traceId') }} · <code>{{ appliedFilter.trace_id }}</code></span
          >
          <span v-if="appliedFilter.request_id"
            >{{ t('audit.requestId') }} · <code>{{ appliedFilter.request_id }}</code></span
          >
          <span v-if="appliedFilter.status"
            >{{ t('catalog.httpStatus') }}: {{ appliedFilter.status }}</span
          >
          <template
            v-for="(options, key) in choices"
            :key="key"
          >
            <span v-if="appliedFilter[key]">{{
              options.find((item) => item.value === appliedFilter[key])?.label
            }}</span>
          </template>
          <span v-if="appliedFilter.min_latency_ms"
            >{{ t('callLogs.duration') }} ≥ {{ appliedFilter.min_latency_ms }} ms</span
          >
          <span v-if="appliedFilter.from">
            {{ t('callLogs.fromUTC') }}:
            <time :datetime="appliedFilter.from">{{
              appliedFilter.from.replace('T', ' ').replace('Z', '')
            }}</time>
          </span>
          <span v-if="appliedFilter.to">
            {{ t('callLogs.toUTC') }}:
            <time :datetime="appliedFilter.to">{{
              appliedFilter.to.replace('T', ' ').replace('Z', '')
            }}</time>
          </span>
        </p>
      </div>
      <EmptyState
        v-if="!rows.length"
        :description="hasAppliedFilter ? t('callLogs.noMatches') : undefined"
        ><Button
          v-if="hasAppliedFilter"
          @click="clearFilters"
          >{{ t('callLogs.clearFilters') }}</Button
        ></EmptyState
      >
      <div
        v-else
        class="table-wrap"
      >
        <DataTable
          :action-column-width="98"
          :numeric-columns="[5, 6]"
          :column-widths="[224, undefined, undefined, 164, 124, 112, 144]"
          :column-min-widths="[undefined, 160, 180]"
          unpaginated
          :scroll-key="batchRevision"
          :rows="rows"
          :columns="[
            t('callLogs.timeUTC'),
            t('common.application'),
            t('common.api'),
            t('callLogs.result'),
            t('callLogs.responseFormat'),
            t('catalog.httpStatus'),
            t('callLogs.duration'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><time
                :datetime="row.occurred_at"
                :title="row.occurred_at"
                >{{ logTime(row.occurred_at) }}</time
              ></template
            >
            <template v-if="column === 1">{{ applicationName(row) }}</template>
            <template v-if="column === 2">{{ apiName(row) }}</template>
            <template v-if="column === 3">
              <StatusText
                :status="tone[row.result_group]"
                :text="outcomeLabel(row)"
              />
              <div v-if="row.write_outcome_unknown">
                <StatusText
                  status="warning"
                  :text="t('callLogs.unknownWriteOutcome')"
                />
              </div>
            </template>
            <template v-if="column === 4">{{ formatName(row) }}</template>
            <template v-if="column === 5">{{ row.status || '-' }}</template>
            <template v-if="column === 6"
              ><span class="duration">{{ duration(row) }}</span></template
            >
            <Button
              v-if="column === 7"
              type="text"
              :aria-label="t('audit.viewRequestDetails', { id: row.request_id })"
              @click="openDetail(row)"
              >{{ t('audit.viewDetails') }}</Button
            >
          </template>
        </DataTable>
      </div>
      <nav
        v-if="rows.length || cursors.length > 1"
        class="log-pagination"
        :aria-label="t('dataTable.pagination')"
      >
        <span aria-live="polite">{{
          t('callLogs.batch', { batch: cursors.length, count: rows.length })
        }}</span>
        <Button
          size="small"
          :disabled="loading || cursors.length <= 1"
          @click="pageBy(-1)"
          >{{ t('callLogs.newer') }}</Button
        >
        <Button
          size="small"
          :disabled="loading || !hasOlder"
          @click="pageBy(1)"
          >{{ t('callLogs.older') }}</Button
        >
      </nav>
    </template>
    <WorkspaceDrawer
      :visible="!!selected"
      :title="t('callLogs.requestDetails')"
      :width="'min(720px, 100vw)'"
      unmount-on-close
      @cancel="selected = undefined"
    >
      <template v-if="selected">
        <header class="request-heading">
          <h3>{{ apiName(selected) }}</h3>
          <code v-if="selected.method || selected.api_path"
            >{{ selected.method === 'OTHER' ? t('callLogs.otherMethod') : selected.method }}
            {{ selected.api_path }}</code
          >
        </header>
        <div
          class="action-row"
          v-if="selected.api_id && selected.api_name && endpoint === '/manage/portal/logs'"
        >
          <a
            :href="'#catalog?api=' + encodeURIComponent(selected.api_id)"
            target="_blank"
            rel="noopener"
            >{{ t('portal.apiDocumentation') }} ↗</a
          >
          <a
            v-if="selected.can_debug"
            :href="debugLink(selected)"
            target="_blank"
            rel="noopener"
            >{{ t('catalog.openDebugger') }} ↗</a
          >
        </div>
        <dl class="request-fields">
          <dt>{{ t('common.application') }}</dt>
          <dd>{{ applicationName(selected) }}</dd>
          <dt>{{ t('audit.time') }}</dt>
          <dd>
            <time :datetime="selected.occurred_at">{{
              logTime(selected.occurred_at) + ' UTC'
            }}</time
            ><CopyButton
              :name="t('callLogs.timeUTC')"
              :value="selected.occurred_at"
            />
          </dd>
          <dt>{{ t('callLogs.terminalOutcome') }}</dt>
          <dd>
            <StatusText
              :status="tone[selected.result_group]"
              :text="t(`callLogs.outcome.${selected.outcome}`)"
            />
          </dd>
          <template v-if="selected.write_outcome_unknown">
            <dt>{{ t('callLogs.writeOutcome') }}</dt>
            <dd>
              <StatusText
                status="warning"
                :text="t('callLogs.unknownWriteOutcome')"
              />
            </dd>
          </template>
          <dt>{{ t('catalog.httpStatus') }}</dt>
          <dd>{{ selected.status || '-' }}</dd>
          <dt>{{ t('callLogs.terminationReason') }}</dt>
          <dd>{{ t(`callLogs.reason.${selected.termination_reason}`) }}</dd>
          <dt>{{ t('callLogs.responseFormat') }}</dt>
          <dd>{{ formatName(selected) }}</dd>
          <template v-if="selected.service_observation">
            <dt>{{ t('callLogs.serviceObservation') }}</dt>
            <dd>{{ t(`callLogs.observation.${selected.service_observation}`) }}</dd>
          </template>
        </dl>
        <p class="muted request-help">{{ t('callLogs.completionHelp') }}</p>
        <section class="request-section">
          <h4>{{ t('callLogs.metrics') }}</h4>
          <dl class="request-fields">
            <dt>{{ t('callLogs.duration') }}</dt>
            <dd>{{ selected.latency_ms }} ms</dd>
            <dt>{{ t('callLogs.responseBytes') }}</dt>
            <dd>{{ selected.response_bytes }}</dd>
            <template v-if="selected.protocol === 'stream' || selected.protocol === 'websocket'">
              <dt>{{ t('callLogs.eventCount') }}</dt>
              <dd>{{ selected.event_count }}</dd>
              <dt>
                {{
                  t(
                    selected.protocol === 'websocket'
                      ? 'timing.firstMessage'
                      : 'callLogs.firstEvent',
                  )
                }}
              </dt>
              <dd>
                {{
                  selected.event_count > 0 ? selected.first_event_ms + ' ms' : t('callLogs.noEvent')
                }}
              </dd>
            </template>
          </dl>
        </section>
        <template v-if="endpoint === '/manage/admin/logs'">
          <CallTiming
            v-if="selected.diagnostics"
            :detail="selected.diagnostics"
          />
          <Alert
            v-else-if="detailFailed"
            type="error"
          >
            {{ t('common.requestFailed') }}
            <Button
              type="text"
              @click="openDetail(selected)"
              >{{ t('developerDetails.retry') }}</Button
            >
          </Alert>
          <PageSkeleton v-else />
        </template>
        <details class="request-section">
          <summary>{{ t('callLogs.diagnostics') }}</summary>
          <dl class="request-fields">
            <template
              v-for="[label, value] in [
                [t('callLogs.resultCode'), selected.code],
                [t('audit.requestId'), selected.request_id],
                [t('audit.traceId'), selected.diagnostics?.trace_id ?? ''],
                [t('audit.spanId'), selected.diagnostics?.span_id ?? ''],
                [t('applications.applicationId'), selected.app_id],
                [t('callLogs.apiId'), selected.api_id],
              ]"
              :key="label"
            >
              <template v-if="value">
                <dt>{{ label }}</dt>
                <dd class="diagnostic-value">
                  <code>{{ value }}</code
                  ><CopyButton
                    :value="value"
                    :name="label"
                  />
                </dd>
              </template>
            </template>
          </dl>
        </details>
      </template>
    </WorkspaceDrawer>
  </section>
</template>
<style scoped>
.exact-filter {
  display: flex;
  justify-content: space-between;
  gap: 8px;
}
.exact-filter span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.application,
.termination_reason {
  --field-width: 220px;
  --field-limit: 300px;
}
.api {
  --field-width: 280px;
  --field-limit: 360px;
}
.log-range {
  --field-width: 460px;
  --field-limit: 520px;
}
.log-group {
  --field-width: 176px;
  --field-limit: 220px;
}
.log-request {
  --field-width: 260px;
  --field-limit: 340px;
}
.protocol,
.log-status,
.log-latency {
  --field-width: 148px;
  --field-limit: 190px;
}
.outcome,
.log-latency.stream {
  --field-width: 200px;
  --field-limit: 280px;
}
.filter-hint {
  flex-basis: 100%;
  font-size: 12px;
  color: var(--color-text-2);
}
.duration {
  white-space: nowrap;
}
/* In short or narrow workspaces the filter rows would crowd out the table.
   Keep one vertical scroll owner for both filters and results. */
@container workspace (min-width:480px) and (min-height:420px) and ((max-height:599px) or (max-width:999px)) {
  .list-surface.logs {
    display: block;
    overflow-y: auto;
  }
}
.log-pagination {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 12px 16px;
  border-top: 1px solid var(--line);
}
.log-pagination span {
  margin-inline-end: auto;
}
.request-heading,
.request-section,
.request-fields {
  min-width: 0;
  overflow-wrap: anywhere;
}
.request-heading h3 {
  margin: 0 0 8px;
}
.request-heading code,
.request-fields dt {
  color: var(--color-text-2);
}
.request-fields {
  display: grid;
  grid-template-columns: min(34%, 180px) minmax(0, 1fr);
  gap: 14px 16px;
  margin: 0;
}
.request-fields dd {
  margin: 0;
}
.request-help {
  font-size: 13px;
  line-height: 1.6;
}
.request-section {
  border-top: 1px solid var(--line);
  padding-top: 16px;
}
.request-section summary {
  cursor: pointer;
}
.request-section .request-fields {
  margin-top: 16px;
}
.diagnostic-value {
  display: flex;
  align-items: center;
  gap: 6px;
}
.results-note {
  margin-bottom: 8px;
  color: var(--color-text-2);
  padding-block: 8px;
  font-size: 13px;
}
.results-note p {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 16px;
  margin: 0;
  overflow-wrap: anywhere;
}
</style>
