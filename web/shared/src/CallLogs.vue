<script setup lang="ts">
import HttpMethod from './HttpMethod.vue'
import CopyButton from './CopyButton.vue'
import WorkspaceDrawer from './WorkspaceDrawer.vue'
import { callOutcome } from './callOutcome'
import { t } from './locale'
import {
  Alert,
  Button,
  RangePicker,
  Descriptions,
  DescriptionsItem,
  Input,
  Tag,
} from '@arco-design/web-vue'
import { computed, onMounted, ref } from 'vue'
import DataTable from './DataTable.vue'
import EmptyState from './EmptyState.vue'
import SearchForm from './SearchForm.vue'
import PageSkeleton from './PageSkeleton.vue'
import { APIError, message, request, timestamp, uiMessage } from './api'
import type { CallLog } from './api'
import type { LoadStatus } from './pageData'

const props = defineProps<{ endpoint: string; params?: URLSearchParams }>()
const ranges = [15, 60, 1440].map((minutes) => ({
  label: minutes < 60 ? '15 min' : minutes / 60 + ' h',
  value: () => {
    const now = new Date()
    const end = new Date(now.getTime() + now.getTimezoneOffset() * 60000)
    return [new Date(end.getTime() - minutes * 60000), end] as [Date, Date]
  },
}))
const emptyFilter = { application: '', api: '', request_id: '', status: '', from: '', to: '' }
const filter = ref({
  ...emptyFilter,
  request_id: props.params?.get('request_id') ?? '',
  application: props.params?.get('application_id') ?? '',
  api: props.params?.get('api_id') ?? '',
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
  return outcome === 'success' ? 'green' : outcome === 'failure' ? 'red' : 'gray'
}
function outcomeLabel(row: CallLog) {
  return t(`callLogs.outcome.${row.outcome}`)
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
      <Input
        v-model="filter.application"
        class="list-toolbar__field"
        :max-length="256"
        :placeholder="t('callLogs.applicationExample')"
        :input-attrs="{ 'aria-label': t('common.application') }"
        :disabled="loading"
        allow-clear
      />
      <Input
        v-model="filter.api"
        class="list-toolbar__field"
        :max-length="256"
        :placeholder="t('callLogs.apiExample')"
        :input-attrs="{ 'aria-label': t('common.api') }"
        :disabled="loading"
        allow-clear
      />
      <Input
        v-model="filter.status"
        class="list-toolbar__field log-status"
        :placeholder="t('catalog.httpStatus')"
        :input-attrs="{
          type: 'number',
          inputmode: 'numeric',
          min: 100,
          max: 599,
          step: 1,
          'aria-label': t('catalog.httpStatus'),
        }"
        :disabled="loading"
      />
      <RangePicker
        class="list-toolbar__field log-range"
        :model-value="filter.from && filter.to ? [filter.from, filter.to] : undefined"
        :placeholder="[t('callLogs.fromUTC'), t('callLogs.toUTC')]"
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
      <template #actions>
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
          <span v-if="appliedFilter.application"
            >{{ t('common.application') }} · {{ appliedFilter.application }}
          </span>
          <span v-if="appliedFilter.api">{{ t('common.api') }} · {{ appliedFilter.api }} </span>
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
          :action-column-width="108"
          :column-widths="[182, undefined, 170, 110, 100, 170]"
          :column-min-widths="[undefined, 320]"
          unpaginated
          :scroll-key="batchRevision"
          :rows="rows"
          :columns="[
            t('audit.time'),
            t('callLogs.applicationApi'),
            t('callLogs.result'),
            t('catalog.httpStatus'),
            t('callLogs.duration'),
            t('audit.requestId'),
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
            <template v-if="column === 1">
              <div class="log-api">
                <HttpMethod
                  v-if="row.method"
                  :method="row.method"
                />
                {{ row.api_name || t('callLogs.unknownApi') }}
              </div>
              <div class="log-context">
                {{ row.app_name || t('callLogs.unknownApp') }}
                <code v-if="row.api_path"> · {{ row.api_path }}</code>
              </div>
            </template>
            <template v-if="column === 2">
              <Tag :color="tone(row)">{{ outcomeLabel(row) }}</Tag>
              <div
                v-if="row.code && row.code !== 'OK'"
                class="log-context"
              >
                {{ row.code }}
              </div>
              <Tag
                v-if="row.write_outcome_unknown"
                color="orange"
                >{{ t('callLogs.unknownWriteOutcome') }}</Tag
              >
            </template>
            <template v-if="column === 3">{{ row.status || '–' }}</template>
            <template v-if="column === 4">{{ row.latency_ms }} ms</template>
            <template v-if="column === 5 && row.request_id"
              ><code :title="row.request_id">{{ row.request_id.slice(0, 10) }}…</code
              ><CopyButton
                icon-only
                :name="t('audit.requestId')"
                :value="row.request_id"
            /></template>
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
      <p
        v-if="selected"
        class="muted"
      >
        {{ t('callLogs.completionHelp') }}
      </p>
      <div
        class="action-row"
        v-if="selected?.api_id && selected.api_name && endpoint === '/manage/portal/logs'"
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
      <Descriptions
        v-if="selected"
        :column="1"
        bordered
      >
        <DescriptionsItem :label="t('audit.time')">{{
          timestamp(selected.occurred_at)
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.requestId')"
          ><CopyButton
            v-if="selected.request_id"
            :value="selected.request_id"
            :name="t('audit.requestId')"
          /><code>{{ selected.request_id }}</code></DescriptionsItem
        >
        <DescriptionsItem :label="t('applications.applicationId')"
          ><CopyButton
            v-if="selected.app_id"
            :value="selected.app_id"
            :name="t('applications.applicationId')"
          /><code>{{ selected.app_id || '-' }}</code></DescriptionsItem
        >
        <DescriptionsItem :label="t('callLogs.apiId')"
          ><CopyButton
            v-if="selected.api_id"
            :value="selected.api_id"
            :name="t('callLogs.apiId')"
          /><code>{{ selected.api_id || '-' }}</code></DescriptionsItem
        >
        <DescriptionsItem :label="t('callLogs.method')">{{
          selected.method || '-'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('catalog.httpStatus')"
          ><Tag>{{ selected.status }}</Tag></DescriptionsItem
        >
        <DescriptionsItem :label="t('callLogs.terminalOutcome')"
          ><Tag :color="tone(selected)">{{ outcomeLabel(selected) }}</Tag></DescriptionsItem
        >
        <DescriptionsItem :label="t('callLogs.termination')">{{
          selected.outcome
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('callLogs.terminationReason')"
          ><code>{{ selected.termination_reason }}</code></DescriptionsItem
        >
        <DescriptionsItem
          v-if="selected.write_outcome_unknown"
          :label="t('callLogs.writeOutcome')"
        >
          <Tag color="orange">{{ t('callLogs.unknownWriteOutcome') }}</Tag>
        </DescriptionsItem>
        <DescriptionsItem :label="t('callLogs.upstreamObservation')">{{
          selected.upstream_observation
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('callLogs.resultCode')">{{
          selected.code || '-'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('callLogs.firstEvent')">{{
          selected.event_count ? selected.first_event_ms + ' ms' : '-'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('callLogs.eventCount')">{{
          selected.event_count
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('callLogs.responseBytes')">{{
          selected.response_bytes
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('callLogs.duration')"
          >{{ selected.latency_ms }} ms</DescriptionsItem
        >
      </Descriptions>
    </WorkspaceDrawer>
  </section>
</template>
<style scoped>
.log-api,
.log-context {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.log-api {
  font-weight: 500;
}
.log-context {
  margin-top: 4px;
  color: var(--color-text-3);
  font-size: 12px;
}

.list-toolbar__field.log-status {
  flex-basis: 116px;
}
.list-toolbar__field.log-range {
  flex-basis: 360px;
  min-width: min(100%, 300px);
}
@container workspace (min-width: 980px) and (max-width: 1350px) {
  .list-surface :deep(.list-toolbar__filters) {
    flex-wrap: nowrap;
  }
  .list-surface :deep(.list-toolbar__field) {
    min-width: 0;
  }
  .list-surface :deep(.log-range) {
    min-width: 270px;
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
code {
  overflow-wrap: anywhere;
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
