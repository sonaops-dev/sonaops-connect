<script setup lang="ts">
import CopyButton from './CopyButton.vue'
import WorkspaceDrawer from './WorkspaceDrawer.vue'
import { callOutcome } from './callOutcome'
import { t } from './locale'
import { Alert, Button, RangePicker, Input, Badge } from '@arco-design/web-vue'
import { IconClose } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, ref, useId } from 'vue'
import DataTable from './DataTable.vue'
import EmptyState from './EmptyState.vue'
import SearchForm from './SearchForm.vue'
import PageSkeleton from './PageSkeleton.vue'
import { APIError, message, request, timestamp, uiMessage } from './api'
import type { CallLog } from './api'
import type { LoadStatus } from './pageData'

const props = defineProps<{ endpoint: string; params?: URLSearchParams }>()
const statusList = useId()
const ranges = [15, 60, 1440].map((minutes) => ({
  label: minutes < 60 ? '15 min' : minutes / 60 + ' h',
  value: () => {
    const now = new Date()
    const end = new Date(now.getTime() + now.getTimezoneOffset() * 60000)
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
  status: '',
  from: '',
  to: '',
}
const filter = ref({
  ...emptyFilter,
  request_id: props.params?.get('request_id') ?? '',
  application_id: props.params?.get('application_id') ?? '',
  api_id: props.params?.get('api_id') ?? '',
  from: utcInput(props.params?.get('from')),
  to: utcInput(props.params?.get('to')),
})
const appliedFilter = ref({ ...emptyFilter })

function utcInput(value?: string | null) {
  if (!value) return ''
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '' : date.toISOString().slice(0, -1)
}
const hasAppliedFilter = computed(() => Object.values(appliedFilter.value).some(Boolean))
const showAppliedFilters = computed(() =>
  Object.keys(emptyFilter).some((name) => {
    const key = name as keyof typeof emptyFilter
    return (
      (key === 'from' || key === 'to'
        ? utcInput(appliedFilter.value[key])
        : appliedFilter.value[key]) !== filter.value[key].trim()
    )
  }),
)
const loading = ref(false)
const error = ref('')
const rows = ref<CallLog[]>([])
const hasLoaded = ref(false)
const loadStatus = ref<LoadStatus>('initial-loading')
const selected = ref<CallLog>()
const pageSize = 20
const cursors = ref([''])
const hasOlder = ref(false)
const batchRevision = ref(0)
const failedPage = ref<number>()
async function load(page?: number) {
  if (loading.value) return
  loading.value = true
  error.value = ''
  failedPage.value = undefined
  loadStatus.value = hasLoaded.value ? 'refreshing' : 'initial-loading'
  try {
    const params = new URLSearchParams({ limit: String(pageSize + 1) })
    const submitted =
      page !== undefined
        ? appliedFilter.value
        : {
            application_id: filter.value.application_id,
            api_id: filter.value.api_id,
            application: filter.value.application.trim(),
            api: filter.value.api.trim(),
            request_id: filter.value.request_id.trim(),
            status: filter.value.status.trim(),
            from: filter.value.from ? new Date(filter.value.from + 'Z').toISOString() : '',
            to: filter.value.to ? new Date(filter.value.to + 'Z').toISOString() : '',
          }
    for (const [key, value] of Object.entries(submitted)) {
      if (value) params.set(key, value)
    }
    const before =
      page === undefined ? '' : (cursors.value[page] ?? rows.value.at(-1)?.cursor ?? '')
    if (before) params.set('before', before)
    const result = await request<CallLog[]>(props.endpoint + '?' + params)
    rows.value = result.slice(0, pageSize)
    hasOlder.value = result.length > pageSize
    cursors.value = [...cursors.value.slice(0, page ?? 0), before]
    appliedFilter.value = submitted
    batchRevision.value++
    hasLoaded.value = true
    loadStatus.value = 'ready'
  } catch (err) {
    failedPage.value = page
    if (err instanceof APIError && (err.status === 401 || err.status === 403)) {
      loadStatus.value = err.status === 401 ? 'unauthenticated' : 'forbidden'
      hasLoaded.value = false
      selected.value = undefined
      rows.value = []
      cursors.value = ['']
      failedPage.value = undefined
      error.value = err.status === 401 ? 'common.sessionExpired' : message(err)
    } else {
      loadStatus.value = hasLoaded.value ? 'stale' : 'initial-error'
      error.value = message(err)
    }
  } finally {
    loading.value = false
  }
}
function reload() {
  return load()
}
function pageBy(offset: number) {
  return load(cursors.value.length - 1 + offset)
}
function clearFilters() {
  filter.value = { ...emptyFilter }
  void reload()
}
function tone(row: CallLog) {
  const outcome = callOutcome(row)
  return outcome === 'success' ? 'success' : outcome === 'failure' ? 'danger' : 'normal'
}
function outcomeLabel(row: CallLog) {
  return t(`callLogs.outcome.${row.outcome}`)
}
function applicationName(row: CallLog) {
  return row.app_name || t(row.app_id ? 'callLogs.unknownApp' : 'callLogs.unidentifiedApp')
}
function apiName(row: CallLog) {
  return row.api_name || t(row.api_id ? 'callLogs.unknownApi' : 'callLogs.unmatchedApi')
}
function resourceLabel(query: typeof emptyFilter, field: 'application' | 'api') {
  if (field === 'application' && query.application_id) {
    return rows.value[0]?.app_name || t('callLogs.selectedApp')
  }
  if (field === 'api' && query.api_id) {
    return rows.value[0]?.api_name || t('callLogs.selectedApi')
  }
  return query[field]
}
onMounted(reload)
</script>

<template>
  <section
    class="panel list-surface"
    :aria-busy="loading"
  >
    <SearchForm
      :loading="loading"
      @search="reload"
    >
      <template
        v-for="{ field, id, label, placeholder } in resourceFilters"
        :key="field"
      >
        <Button
          v-if="filter[id]"
          class="list-toolbar__field exact-filter"
          :aria-label="t('callLogs.removeFilter', { name: resourceLabel(filter, field) })"
          :disabled="loading"
          @click="filter[id] = ''"
        >
          <span>{{ t(label) }} · {{ resourceLabel(filter, field) }}</span>
          <IconClose />
        </Button>
        <Input
          v-else
          v-model="filter[field]"
          class="list-toolbar__field"
          :max-length="256"
          :placeholder="t(placeholder)"
          :input-attrs="{ 'aria-label': t(label) }"
          :disabled="loading"
          allow-clear
        />
      </template>
      <Input
        v-model="filter.status"
        class="list-toolbar__field log-status"
        :placeholder="t('catalog.httpStatus')"
        :input-attrs="{
          type: 'number',
          list: statusList,
          inputmode: 'numeric',
          min: 100,
          max: 599,
          step: 1,
          'aria-label': t('catalog.httpStatus'),
        }"
        :disabled="loading"
      />
      <datalist :id="statusList">
        <option
          v-for="code in [200, 201, 204, 400, 401, 403, 404, 409, 429, 500, 502, 503, 504]"
          :key="code"
          :value="code"
        />
      </datalist>
      <div
        class="list-toolbar__field log-range"
        role="group"
        :aria-label="t('callLogs.rangeUTC')"
      >
        <RangePicker
          separator="→"
          :model-value="filter.from && filter.to ? [filter.from, filter.to] : undefined"
          :placeholder="[t('callLogs.start'), t('callLogs.end')]"
          show-time
          allow-clear
          :shortcuts="ranges"
          value-format="YYYY-MM-DD[T]HH:mm:ss.SSS"
          :disabled="loading"
          @change="
            (value) => {
              filter.from = String(value?.[0] ?? '')
              filter.to = String(value?.[1] ?? '')
            }
          "
        />
        <span>UTC</span>
      </div>
      <template #query>
        <Input
          v-model="filter.request_id"
          :disabled="loading"
          allow-clear
          :max-length="256"
          :placeholder="t('callLogs.requestExample')"
          :input-attrs="{ 'aria-label': t('audit.requestId') }"
        />
      </template>
      <template #query-actions>
        <Button
          :disabled="loading"
          @click="clearFilters"
          >{{ t('callLogs.clearFilters') }}</Button
        >
      </template>
    </SearchForm>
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
    <PageSkeleton v-if="loadStatus === 'initial-loading'" />
    <template v-if="hasLoaded">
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
          <span v-if="appliedFilter.request_id"
            >{{ t('audit.requestId') }} · <code>{{ appliedFilter.request_id }}</code></span
          >
          <span v-if="appliedFilter.status"
            >{{ t('catalog.httpStatus') }}: {{ appliedFilter.status }}</span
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
          :action-column-width="120"
          :numeric-columns="[4, 5]"
          :column-widths="[204, undefined, undefined, 180, 132, 110]"
          :column-min-widths="[undefined, 160, 180]"
          unpaginated
          :scroll-key="batchRevision"
          :rows="rows"
          :columns="[
            t('audit.time'),
            t('common.application'),
            t('common.api'),
            t('callLogs.result'),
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
                >{{ timestamp(row.occurred_at) }}</time
              ></template
            >
            <template v-if="column === 1">{{ applicationName(row) }}</template>
            <template v-if="column === 2">{{ apiName(row) }}</template>
            <template v-if="column === 3">
              <Badge
                :status="tone(row)"
                :text="outcomeLabel(row)"
              />
              <div v-if="row.write_outcome_unknown">
                <Badge
                  status="warning"
                  :text="t('callLogs.unknownWriteOutcome')"
                />
              </div>
            </template>
            <template v-if="column === 4">{{ row.status || '–' }}</template>
            <template v-if="column === 5">{{ row.latency_ms }} ms</template>
            <Button
              v-if="column === 6"
              type="text"
              :aria-label="t('audit.viewRequestDetails', { id: row.request_id })"
              @click="selected = row"
              >{{ t('audit.viewDetails') }}</Button
            >
          </template>
        </DataTable>
      </div>
      <nav
        v-if="hasLoaded"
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
            :href="'#debug?api=' + encodeURIComponent(selected.api_id)"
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
            <time :datetime="selected.occurred_at">{{ timestamp(selected.occurred_at) }}</time>
          </dd>
          <dt>{{ t('callLogs.terminalOutcome') }}</dt>
          <dd>
            <Badge
              :status="tone(selected)"
              :text="outcomeLabel(selected)"
            />
          </dd>
          <template v-if="selected.write_outcome_unknown">
            <dt>{{ t('callLogs.writeOutcome') }}</dt>
            <dd>
              <Badge
                status="warning"
                :text="t('callLogs.unknownWriteOutcome')"
              />
            </dd>
          </template>
          <dt>{{ t('catalog.httpStatus') }}</dt>
          <dd>{{ selected.status || '–' }}</dd>
          <dt>{{ t('callLogs.terminationReason') }}</dt>
          <dd>{{ t(`callLogs.reason.${selected.termination_reason}`) }}</dd>
          <dt>{{ t('callLogs.upstreamObservation') }}</dt>
          <dd>{{ t(`callLogs.observation.${selected.upstream_observation}`) }}</dd>
        </dl>
        <p class="muted request-help">{{ t('callLogs.completionHelp') }}</p>
        <section class="request-section">
          <h4>{{ t('callLogs.metrics') }}</h4>
          <dl class="request-fields">
            <dt>{{ t('callLogs.duration') }}</dt>
            <dd>{{ selected.latency_ms }} ms</dd>
            <dt>{{ t('callLogs.responseBytes') }}</dt>
            <dd>{{ selected.response_bytes }}</dd>
            <dt>{{ t('callLogs.eventCount') }}</dt>
            <dd>{{ selected.event_count }}</dd>
            <template v-if="selected.event_count">
              <dt>{{ t('callLogs.firstEvent') }}</dt>
              <dd>{{ selected.first_event_ms }} ms</dd>
            </template>
          </dl>
        </section>
        <details class="request-section">
          <summary>{{ t('callLogs.diagnostics') }}</summary>
          <dl class="request-fields">
            <template
              v-for="[label, value] in [
                [t('callLogs.resultCode'), selected.code],
                [t('audit.requestId'), selected.request_id],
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
.list-toolbar__field.log-status {
  flex: 0 1 132px;
}
.list-toolbar__field.log-range {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--color-text-3);
  font-size: 12px;
  flex: 1 1 420px;
  min-width: min(100%, 320px);
  max-width: 440px;
}
.log-range .arco-picker {
  flex: 1;
  min-width: 0;
}
.list-surface :deep(.search-form__query) {
  flex-basis: min(100%, 360px);
  min-width: min(100%, 300px);
}
.list-surface :deep(.arco-table-td) {
  height: 48px;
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
  margin: 0 0 6px;
  font-size: 18px;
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
.request-fields dd,
.request-help,
.request-section h4 {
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
  font-weight: 500;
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
  padding-inline: 20px;
  color: var(--color-text-2);
  padding-block: 8px;
  font-size: 13px;
}
.results-note p {
  margin: 0;
}
</style>
