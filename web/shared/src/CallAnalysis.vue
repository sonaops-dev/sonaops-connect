<script setup lang="ts">
import { ref, onBeforeUnmount } from 'vue'
import { Alert, Button, Input, Select } from '@arco-design/web-vue'
import { t } from './locale'
import { message, uiMessage, timestamp, request, type CallLog } from './api'
import CopyButton from './CopyButton.vue'
import WorkspaceDrawer from './WorkspaceDrawer.vue'

const props = defineProps<{ query: string }>()
const emit = defineEmits<{ trace: [id: string] }>()
type Group = {
  api_id: string
  api_name: string
  service_id: string
  service: string
  deviation:
    | ''
    | 'request_body'
    | 'request_path'
    | 'request_query'
    | 'request_header'
    | 'request_field'
    | 'request_media'
    | 'request_message'
    | 'response'
    | 'stream'
    | 'response_message'
  distribution: number[]
  first: string
  last: string
  signature: string
  version_id: number | null
  protocol: CallLog['protocol']
  termination_reason: CallLog['termination_reason']
  code: string
  count: number
  p95_ms: number | null
  authorization_p95_us: number | null
  mapping_p95_us: number | null
  service_p95_us: number | null
  write_p95_us: number | null
  trace_id: string
}
type Report = {
  from: string
  to: string
  requested_from: string
  retained_from: string
  groups: Group[]
}
const report = ref<Report>()
const visible = ref(false)
const loading = ref(false)
const failure = ref('')
const service = ref('')
function change(counts: number[]) {
  const delta = counts.reduce((sum, n, i) => sum + (i < 3 ? -n : n), 0)
  return delta > 0 ? '+' + delta : String(delta)
}
const mode = ref<'deviations' | 'failures' | 'slow' | 'filtered'>('filtered')
let sequence = 0
function close() {
  sequence++
  visible.value = false
  report.value = undefined
  loading.value = false
}
onBeforeUnmount(close)
async function load() {
  const current = ++sequence
  visible.value = true
  loading.value = true
  failure.value = ''
  report.value = undefined
  const params = new URLSearchParams(props.query)
  if (service.value.trim()) params.set('service_id', service.value.trim())
  if (mode.value === 'deviations') params.set('deviations', 'true')
  if (mode.value === 'failures') params.set('result_group', 'unsuccessful')
  if (mode.value === 'slow' && !params.get('min_latency_ms')) params.set('min_latency_ms', '1000')
  try {
    const result = await request<Report>('/manage/admin/logs/analysis?' + params)
    if (current === sequence) report.value = result
  } catch (error) {
    if (current === sequence) failure.value = uiMessage(message(error))
  } finally {
    if (current === sequence) loading.value = false
  }
}
function trace(id: string) {
  close()
  emit('trace', id)
}
function ms(us: number | null) {
  return us === null ? '—' : us / 1000 + ' ms'
}
</script>
<template>
  <Button
    type="text"
    @click="load"
    >{{ t('callAnalysis.title') }}</Button
  >
  <WorkspaceDrawer
    :visible="visible"
    :title="t('callAnalysis.title')"
    width="min(780px,100vw)"
    mask-closable
    @cancel="close"
  >
    <div class="action-row">
      <Select
        style="width: 240px"
        :aria-label="t('callAnalysis.title')"
        v-model="mode"
        :disabled="loading"
        @change="load"
      >
        <Select.Option value="filtered">{{ t('callAnalysis.filtered') }}</Select.Option>
        <Select.Option value="failures">{{ t('callAnalysis.failures') }}</Select.Option>
        <Select.Option value="slow">{{ t('callAnalysis.slow') }}</Select.Option>
        <Select.Option value="deviations">{{ t('deviation.title') }}</Select.Option>
      </Select>
      <Input
        v-model="service"
        :aria-label="t('deviation.service')"
        :placeholder="t('deviation.service')"
        allow-clear
        style="width: 260px"
        @press-enter="load"
      />
      <Button
        @click="load"
        :loading="loading"
        >{{ t('pageView.refresh') }}</Button
      >
    </div>
    <p class="muted">{{ t('callAnalysis.hint') }}</p>
    <Alert
      v-if="failure"
      type="error"
      >{{ failure }}</Alert
    >
    <template v-if="report">
      <Alert
        v-if="Date.parse(report.requested_from) < Date.parse(report.retained_from)"
        type="warning"
        >{{ t('callLogs.retainedFrom', { available: timestamp(report.retained_from) }) }}</Alert
      >
      <p v-if="report.from !== report.to">
        {{ timestamp(report.from) }} – {{ timestamp(report.to) }}
      </p>
      <p v-if="!report.groups.length">{{ t('deps.empty') }}</p>
      <article
        v-for="row in report.groups"
        :key="row.signature + row.version_id"
      >
        <div class="action-row">
          <strong>{{ row.api_name || row.api_id }}</strong>
          <span v-if="row.service_id"
            >{{ row.service }}
            <CopyButton
              :value="row.service_id"
              :name="row.service"
          /></span>
          <strong v-if="row.deviation">{{ t(`deviation.${row.deviation}`) }}</strong>
        </div>
        <div class="action-row">
          <strong>{{ t(`callLogs.reason.${row.termination_reason}`) }}</strong>
          <code>{{ row.code }}</code> · {{ t(`callLogs.protocol.${row.protocol}`) }} ·
          {{
            row.version_id
              ? t('migration.release', { base: row.version_id })
              : t('callAnalysis.noVersion')
          }}
        </div>
        <div class="action-row">
          {{ t('deviation.signature') }} <code>{{ row.signature.slice(0, 16) }}</code>
          <CopyButton
            :value="row.signature"
            :name="t('deviation.signature')"
          />
        </div>
        <div>
          {{ t('deviation.trend') }} · <strong>{{ row.distribution.join(' → ') }}</strong> ·
          {{ t('deviation.change', { delta: change(row.distribution) }) }}
        </div>
        <div class="muted">
          {{ t('deviation.range') }} · {{ timestamp(row.first) }} – {{ timestamp(row.last) }}
        </div>
        <div>
          {{ t('callAnalysis.samples', { count: row.count }) }} · P95
          {{ row.p95_ms === null ? '—' : row.p95_ms + ' ms' }}
        </div>
        <div>
          {{
            t('callAnalysis.stages', {
              auth: ms(row.authorization_p95_us),
              mapping: ms(row.mapping_p95_us),
              service: ms(row.service_p95_us),
              write: ms(row.write_p95_us),
            })
          }}
        </div>
        <div class="action-row">
          <Button
            type="text"
            @click="trace(row.trace_id)"
            >{{ t('callAnalysis.trace') }}</Button
          >
          <code>{{ row.trace_id }}</code>
        </div>
      </article>
    </template>
  </WorkspaceDrawer>
</template>
<style scoped>
article {
  display: grid;
  gap: 8px;
  grid-template-columns: minmax(0, 1fr);
  padding-block: 16px;
  border-top: 1px solid var(--color-border-2);
  overflow-wrap: anywhere;
}
</style>
