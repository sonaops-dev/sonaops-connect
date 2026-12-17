<script setup lang="ts">
import WorkspaceDrawer from './WorkspaceDrawer.vue'
import { callOutcome } from './callOutcome'
import { t } from './locale'
import {
  Alert,
  Button,
  Descriptions,
  DescriptionsItem,
  Input,
  Spin,
  Tag,
} from '@arco-design/web-vue'
import { computed, onMounted, ref } from 'vue'
import DataTable from './DataTable.vue'
import EmptyState from './EmptyState.vue'
import { APIError, message, request, timestamp, uiMessage } from './api'
import type { CallLog } from './api'
import type { LoadStatus } from './pageData'

const props = defineProps<{ endpoint: string }>()
const filter = ref({ application_id: '', api_id: '', status: '' })
const appliedFilter = ref({ application_id: '', api_id: '', status: '' })
const hasAppliedFilter = computed(() => Object.values(appliedFilter.value).some(Boolean))
const loading = ref(false)
const error = ref('')
const rows = ref<CallLog[]>([])
const hasLoaded = ref(false)
const loadStatus = ref<LoadStatus>('initial-loading')
const selected = ref<CallLog>()
async function reload() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  loadStatus.value = hasLoaded.value ? 'refreshing' : 'initial-loading'
  const params = new URLSearchParams({ limit: '100' })
  for (const [key, value] of Object.entries(filter.value))
    if (value.trim()) params.set(key, value.trim())
  const submitted = {
    application_id: filter.value.application_id.trim(),
    api_id: filter.value.api_id.trim(),
    status: filter.value.status.trim(),
  }
  try {
    rows.value = await request<CallLog[]>(props.endpoint + '?' + params)
    appliedFilter.value = submitted
    hasLoaded.value = true
    loadStatus.value = 'ready'
  } catch (err) {
    if (err instanceof APIError && (err.status === 401 || err.status === 403)) {
      loadStatus.value = err.status === 401 ? 'unauthenticated' : 'forbidden'
      hasLoaded.value = false
      selected.value = undefined
      error.value = err.status === 401 ? 'common.sessionExpired' : message(err)
    } else {
      loadStatus.value = hasLoaded.value ? 'stale' : 'initial-error'
      error.value = message(err)
    }
  } finally {
    loading.value = false
  }
}
function clearFilters() {
  filter.value = { application_id: '', api_id: '', status: '' }
  void reload()
}
function tone(row: CallLog) {
  const outcome = callOutcome(row)
  return outcome === 'success' ? 'green' : outcome === 'failure' ? 'red' : 'gray'
}
function outcomeLabel(row: CallLog) {
  const outcome = callOutcome(row)
  return t(
    outcome === 'success'
      ? 'callLogs.completed'
      : outcome === 'failure'
        ? 'callLogs.failed'
        : 'callLogs.closed',
  )
}
onMounted(reload)
</script>

<template>
  <section class="panel">
    <form
      class="toolbar log-filters"
      @submit.prevent="reload"
    >
      <label class="log-filter"
        ><span>{{ t('applications.applicationId') }}</span>
        <Input
          v-model="filter.application_id"
          :input-attrs="{ 'aria-label': t('applications.applicationId') }"
          :placeholder="t('applications.applicationId')"
          :disabled="loading"
          allow-clear
        />
      </label>
      <label class="log-filter"
        ><span>{{ t('callLogs.apiId') }}</span>
        <Input
          v-model="filter.api_id"
          :input-attrs="{ 'aria-label': t('callLogs.apiId') }"
          :placeholder="t('callLogs.apiId')"
          :disabled="loading"
          allow-clear
        />
      </label>
      <label class="log-filter"
        ><span>{{ t('catalog.httpStatus') }}</span>
        <Input
          v-model="filter.status"
          :input-attrs="{
            type: 'number',
            inputmode: 'numeric',
            min: 100,
            max: 599,
            step: 1,
            'aria-label': t('catalog.httpStatus'),
          }"
          :placeholder="t('catalog.httpStatus')"
          :disabled="loading"
        />
      </label>
      <div class="log-filter-actions">
        <Button
          html-type="submit"
          :loading="loading"
          type="primary"
          >{{ t('callLogs.search') }}</Button
        >
        <Button
          v-if="hasAppliedFilter || Object.values(filter).some(Boolean)"
          :disabled="loading"
          @click="clearFilters"
          >{{ t('callLogs.clearFilters') }}</Button
        >
      </div>
    </form>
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
        @click="reload"
        >{{ t('pageView.refresh') }}</Button
      ></Alert
    >
    <div
      v-if="loading"
      class="loading"
      role="status"
    >
      <Spin /> {{ t('callLogs.loadingLogs') }}
    </div>
    <template v-if="hasLoaded">
      <div
        class="results-note"
        role="status"
      >
        <p>{{ t('callLogs.resultLimit') }}</p>
        <p v-if="hasAppliedFilter">
          {{ t('callLogs.appliedFilters') }}
          <span v-if="appliedFilter.application_id"
            >{{ t('applications.applicationId') }}: <code>{{ appliedFilter.application_id }}</code>
          </span>
          <span v-if="appliedFilter.api_id"
            >{{ t('callLogs.apiId') }}: <code>{{ appliedFilter.api_id }}</code>
          </span>
          <span v-if="appliedFilter.status"
            >{{ t('catalog.httpStatus') }}: {{ appliedFilter.status }}</span
          >
        </p>
        <p v-else>{{ t('callLogs.allRequests') }}</p>
      </div>
      <EmptyState
        v-if="!rows.length"
        :title="t(hasAppliedFilter ? 'callLogs.noMatchingRequestLogs' : 'callLogs.noRequestLogs')"
        :detail="
          t(
            hasAppliedFilter
              ? 'callLogs.tryDifferentApplicationApiOrHttpStatusFilters'
              : 'callLogs.noRequestLogsHelp',
          )
        "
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
          :rows="rows"
          :columns="[
            t('audit.time'),
            t('audit.requestId'),
            t('callLogs.applicationApi'),
            t('audit.request'),
            t('callLogs.result'),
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
            <template v-if="column === 1"
              ><code>{{ row.request_id }}</code></template
            >
            <template v-if="column === 2"
              ><code>{{ row.app_id || '-' }}</code
              ><small>{{ row.api_id || '-' }}</small></template
            >
            <template v-if="column === 3">{{ row.method }}</template>
            <template v-if="column === 4"
              ><Tag>HTTP {{ row.status }}</Tag> <Tag :color="tone(row)">{{ outcomeLabel(row) }}</Tag
              ><small>{{ row.code }}</small
              ><Tag
                v-if="row.write_outcome_unknown"
                color="orange"
                >{{ t('callLogs.unknownWriteOutcome') }}</Tag
              ></template
            >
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
    </template>
    <WorkspaceDrawer
      :visible="!!selected"
      :title="t('callLogs.requestDetails')"
      :width="'min(560px, 100vw)'"
      unmount-on-close
      @cancel="selected = undefined"
    >
      <p
        v-if="selected"
        class="muted"
      >
        {{ t('callLogs.completionHelp') }}
      </p>
      <Descriptions
        v-if="selected"
        :column="1"
        bordered
      >
        <DescriptionsItem :label="t('audit.time')">{{
          timestamp(selected.occurred_at)
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.requestId')"
          ><code>{{ selected.request_id }}</code></DescriptionsItem
        >
        <DescriptionsItem :label="t('applications.applicationId')"
          ><code>{{ selected.app_id || '-' }}</code></DescriptionsItem
        >
        <DescriptionsItem :label="t('callLogs.apiId')"
          ><code>{{ selected.api_id || '-' }}</code></DescriptionsItem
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
.log-filters {
  align-items: end;
  gap: 12px 16px;
  padding: 16px 20px;
}
.log-filter {
  flex: 1 1 170px;
  max-width: 260px;
  min-width: 0;
}
.log-filter-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
@container workspace (max-width: 420px) {
  .log-filter {
    flex-basis: 100%;
    max-width: none;
  }
}

code {
  overflow-wrap: anywhere;
}
.results-note {
  padding-inline: 20px;
  color: var(--color-text-2);
  margin: 0 0 16px;
  font-size: 13px;
}
.results-note p {
  margin: 0 0 4px;
}
</style>
