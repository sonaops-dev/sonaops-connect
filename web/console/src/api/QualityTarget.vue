<script setup lang="ts">
import { ref, onBeforeUnmount } from 'vue'
import { Button, Alert, Form, InputNumber, Select, Table, Message } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import { APIError, timestamp, message, uiMessage } from '../../../shared/src/api'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import { admin } from '../consoleAPI'

type Target = {
  generation: number
  target_bps: number
  latency_ms: number
  minimum_samples: number
  days: number
}
type Sample = { total: number; successful: number; good: number; missing_timing: number }
type Protocol = Sample & {
  protocol: 'http' | 'stream' | 'websocket'
  status: 'met' | 'missed' | 'uncertain' | 'insufficient'
  trend: (Sample & { from: string })[]
}
type Report = { target: Target | null; to: string; protocols: Protocol[] }
const props = defineProps<{ apiId: string; editable: boolean }>()
const visible = ref(false),
  busy = ref(false),
  failure = ref('')
const report = ref<Report>()
const initial: Target = {
  generation: 0,
  target_bps: 9900,
  latency_ms: 1000,
  minimum_samples: 100,
  days: 7,
}
const draft = ref({ ...initial })
let generation = 0
function close() {
  generation++
  visible.value = false
  report.value = undefined
}
onBeforeUnmount(close)
async function load(save = false) {
  const token = ++generation
  visible.value = true
  busy.value = true
  failure.value = ''
  const path = 'apis/' + props.apiId + '/quality'
  try {
    if (save) {
      await admin.send<Target>(path, 'PUT', draft.value)
      if (token !== generation) return
      Message.success(t('quality.saved'))
    }
    report.value = undefined
    const next = await admin.get<Report>(path)
    if (token !== generation) return
    report.value = next
    draft.value = { ...(next.target ?? initial) }
  } catch (e) {
    if (token === generation)
      failure.value =
        e instanceof APIError && e.status === 409 ? t('quality.conflict') : uiMessage(message(e))
  } finally {
    if (token === generation) busy.value = false
  }
}
function attainment(sample: Sample) {
  if (!sample.total) return '—'
  const rate = (n: number) => ((100 * n) / sample.total).toFixed(2) + '%'
  return sample.missing_timing
    ? rate(sample.good) + ' – ' + rate(sample.good + sample.missing_timing)
    : rate(sample.good)
}
</script>
<template>
  <Button
    type="text"
    @click="load()"
    >{{ t('quality.title') }}</Button
  >
  <WorkspaceDrawer
    :visible="visible"
    :busy="busy"
    :title="t('quality.title')"
    width="min(760px,100vw)"
    @cancel="close"
  >
    <Alert
      v-if="failure"
      type="error"
      >{{ failure }}</Alert
    >
    <template v-if="report">
      <p class="muted">{{ t('quality.hint') }}</p>
      <Alert v-if="!report.target">{{ t('quality.unset') }}</Alert>
      <Form
        v-if="editable"
        :model="draft"
        layout="vertical"
        :disabled="busy"
        class="target"
      >
        <Form.Item :label="t('quality.rate')"
          ><InputNumber
            v-model="draft.target_bps"
            :precision="0"
            :min="1"
            :max="10000"
        /></Form.Item>
        <Form.Item :label="t('quality.ms')"
          ><InputNumber
            v-model="draft.latency_ms"
            :precision="0"
            :min="1"
            :max="600000"
        /></Form.Item>
        <Form.Item :label="t('quality.days')"
          ><Select
            v-model="draft.days"
            :options="[1, 7, 30]"
        /></Form.Item>
        <Form.Item :label="t('quality.minimum')"
          ><InputNumber
            v-model="draft.minimum_samples"
            :precision="0"
            :min="1"
            :max="1000000"
        /></Form.Item>
      </Form>
      <template v-if="report.target">
        <strong>{{
          t('quality.active', {
            rate: report.target.target_bps / 100,
            ms: report.target.latency_ms,
            days: report.target.days,
            min: report.target.minimum_samples,
          })
        }}</strong>
        <p>{{ t('quality.trend') }} · {{ timestamp(report.to) }}</p>
        <Alert v-if="!report.protocols.length">{{ t('quality.noData') }}</Alert>
        <section
          v-for="p in report.protocols"
          :key="p.protocol"
        >
          <h3>
            {{ t(`callLogs.protocol.${p.protocol}`) }} · {{ attainment(p) }} ·
            {{ t(`quality.${p.status}`) }}
          </h3>
          <p>
            {{
              t('quality.summary', {
                good: p.good,
                success: p.successful,
                missing: p.missing_timing,
                total: p.total,
              })
            }}
          </p>
          <Table
            row-key="from"
            :data="p.trend"
            :pagination="false"
            :scroll="{ x: 550 }"
          >
            <template #columns>
              <Table.Column
                :title="t('quality.start')"
                :width="175"
                ><template #cell="{ record }">{{ timestamp(record.from) }}</template></Table.Column
              >
              <Table.Column
                :title="t('quality.good')"
                data-index="good"
              />
              <Table.Column
                :title="t('quality.total')"
                data-index="total"
              />
              <Table.Column
                :title="t('quality.observed')"
                :width="175"
                ><template #cell="{ record }">{{ attainment(record) }}</template></Table.Column
              >
            </template>
          </Table>
        </section>
      </template>
    </template>
    <template #actions>
      <Button
        @click="load()"
        :loading="busy"
        >{{ t('pageView.refresh') }}</Button
      >
      <Button
        v-if="editable && report"
        type="primary"
        :loading="busy"
        @click="load(true)"
        >{{ t('quality.save') }}</Button
      >
    </template>
  </WorkspaceDrawer>
</template>
<style scoped>
.target {
  display: grid;
  gap: 0 16px;
  grid-template-columns: repeat(auto-fit, minmax(min(260px, 100%), 1fr));
  margin-block: 16px;
}
</style>
