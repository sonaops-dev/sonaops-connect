<script setup lang="ts">
import { callOutcome } from './callOutcome'
import { t } from './locale'
import {
  Alert,
  Button,
  Descriptions,
  DescriptionsItem,
  Drawer,
  Input,
  Spin,
  Tag,
} from '@arco-design/web-vue'
import { onMounted, ref } from 'vue'
import DataTable from './DataTable.vue'
import EmptyState from './EmptyState.vue'
import { message, request, timestamp } from './api'
import type { CallLog } from './api'

const props = defineProps<{ endpoint: string }>()
const filter = ref({ application_id: '', api_id: '', status: '' })
const loading = ref(false)
const error = ref('')
const rows = ref<CallLog[]>([])
const selected = ref<CallLog>()
async function reload() {
  loading.value = true
  error.value = ''
  const params = new URLSearchParams({ limit: '100' })
  for (const [key, value] of Object.entries(filter.value))
    if (value.trim()) params.set(key, value.trim())
  try {
    rows.value = (await request<CallLog[]>(props.endpoint + '?' + params)) ?? []
  } catch (err) {
    rows.value = []
    error.value = message(err)
  } finally {
    loading.value = false
  }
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
      class="toolbar"
      @submit.prevent="reload"
    >
      <Input
        v-model="filter.application_id"
        :input-attrs="{ 'aria-label': t('applications.applicationId') }"
        :placeholder="t('applications.applicationId')"
        allow-clear
      />
      <Input
        v-model="filter.api_id"
        :input-attrs="{ 'aria-label': t('callLogs.apiId') }"
        :placeholder="t('callLogs.apiId')"
        allow-clear
      />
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
      />
      <Button
        html-type="submit"
        :loading="loading"
        >{{ t('callLogs.search') }}</Button
      >
    </form>
    <Alert
      v-if="error"
      type="error"
      role="alert"
      >{{ error }}</Alert
    >
    <div
      v-else-if="loading"
      class="loading"
      role="status"
    >
      <Spin /> {{ t('callLogs.loadingLogs') }}
    </div>
    <EmptyState
      v-else-if="!rows.length"
      :title="t('callLogs.noMatchingRequestLogs')"
      :detail="t('callLogs.tryDifferentApplicationApiOrHttpStatusFilters')"
    />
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
          <template v-if="column === 0">{{ timestamp(row.occurred_at) }}</template>
          <template v-if="column === 1"
            ><code>{{ row.request_id }}</code></template
          >
          <template v-if="column === 2"
            ><code>{{ row.app_id || '—' }}</code
            ><small>{{ row.api_id || '—' }}</small></template
          >
          <template v-if="column === 3">{{ row.method }}</template>
          <template v-if="column === 4"
            ><Tag :color="tone(row)">HTTP {{ row.status }} · {{ outcomeLabel(row) }}</Tag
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
            @click="selected = row"
            >{{ t('audit.viewDetails') }}</Button
          >
        </template>
      </DataTable>
    </div>
    <Drawer
      :visible="!!selected"
      :title="t('callLogs.requestDetails')"
      :width="'min(560px, 100vw)'"
      :footer="false"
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
          ><code>{{ selected.app_id || '—' }}</code></DescriptionsItem
        >
        <DescriptionsItem :label="t('callLogs.apiId')"
          ><code>{{ selected.api_id || '—' }}</code></DescriptionsItem
        >
        <DescriptionsItem :label="t('callLogs.method')">{{
          selected.method || '—'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('catalog.httpStatus')"
          ><Tag :color="tone(selected)">{{ selected.status }}</Tag></DescriptionsItem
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
          selected.code || '—'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('callLogs.firstEvent')">{{
          selected.event_count ? selected.first_event_ms + ' ms' : '—'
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
    </Drawer>
  </section>
</template>
<style scoped>
code {
  overflow-wrap: anywhere;
}
</style>
