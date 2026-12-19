<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { Alert, Button, Pagination, Popconfirm, Space } from '@arco-design/web-vue'
import { useAction } from '../../shared/src/pageData'
import { uiMessage } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import { useConsoleAccess } from './access'
import {
  admin,
  type RegressionReport,
  type RegressionItem,
  type UpstreamApplyPreview,
} from './consoleAPI'

const props = defineProps<{
  plan: UpstreamApplyPreview
  blocked: boolean
  names: Record<string, string>
}>()
const ready = defineModel<boolean>({ required: true })
const access = useConsoleAccess()
const { busy, error, run } = useAction()
const report = ref<RegressionReport>()
const page = ref(1)
const manifest = computed(() => props.plan.upstream.regression!)
const path = 'change-sets/' + props.plan.id + '/regressions'
let stopped = false
onUnmounted(() => {
  stopped = true
})
const cancelling = ref(false)
const disabled = computed(() => busy.value || cancelling.value || props.blocked)
const missing = computed(() =>
  report.value && report.value.status === 'failed'
    ? report.value.uncovered
    : manifest.value.uncovered,
)
watch(
  [report, disabled, error],
  () => {
    ready.value = !disabled.value && !error.value && report.value?.status === 'passed'
  },
  { immediate: true, flush: 'sync' },
)

function batchID() {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 15) | 64
  bytes[8] = (bytes[8] & 63) | 128
  return Array.from(
    bytes,
    (n, i) => ([4, 6, 8, 10].includes(i) ? '-' : '') + n.toString(16).padStart(2, '0'),
  ).join('')
}
function start() {
  return run(async () => {
    stopped = false
    page.value = 1
    const current = await admin.send<RegressionReport>(path, 'POST', {
      revision: props.plan.revision,
    })
    if (stopped) return
    report.value = current
    while (!stopped && !props.blocked && report.value.status === 'running') {
      const previous = report.value.remaining
      const next: RegressionReport = await admin.send(
        path + '/' + current.id + '/batches',
        'POST',
        { batch_id: batchID() },
      )
      if (stopped) return
      report.value = next
      if (next.remaining >= previous) break
    }
  })
}
async function cancel() {
  if (!report.value || cancelling.value) return
  stopped = true
  cancelling.value = true
  try {
    report.value = await admin.send(path + '/' + report.value.id, 'DELETE')
    error.value = ''
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    cancelling.value = false
  }
}
function readPage(n: number) {
  if (!report.value || disabled.value) return
  const id = report.value.id
  return run(async () => {
    report.value = await admin.get(path + '/' + id + '?offset=' + (n - 1) * 50)
    page.value = n
  })
}
function canVerify(item: RegressionItem) {
  return (
    item.successful &&
    !item.dataset_rows &&
    item.fixture_kind === 'single' &&
    manifest.value.live_eligible.includes(item.api_id) &&
    access.can('apis:test', 'api', item.api_id) &&
    access.can('upstreams:test', 'upstream', props.plan.upstream.id)
  )
}
function verify(item: RegressionItem) {
  if (!report.value || disabled.value) return
  const id = report.value.id
  return run(async () => {
    const next = await admin.send<RegressionReport>(path + '/' + id + '/batches', 'POST', {
      batch_id: batchID(),
      live: { api_id: item.api_id, case_key: item.case_key },
    })
    report.value =
      page.value === 1
        ? next
        : await admin.get(path + '/' + id + '?offset=' + (page.value - 1) * 50)
  })
}
</script>
<template>
  <section>
    <h3>{{ t('regression.title') }}</h3>
    <p>{{ t('regression.help', { count: manifest.total }) }}</p>
    <Alert
      v-if="missing.length"
      type="warning"
      >{{ t('regression.missing') }} {{ missing.map((id) => names[id]).join(', ') }}</Alert
    >
    <Alert
      v-if="error"
      type="error"
      >{{ uiMessage(error) }}</Alert
    >
    <Space wrap>
      <Button
        v-if="manifest.total && (!report || report.status === 'running' || error)"
        :loading="busy"
        :disabled="disabled"
        @click="start"
        >{{ t('regression.start') }}</Button
      >
      <Button
        v-if="report?.status === 'running' || (busy && report)"
        :disabled="cancelling || blocked"
        @click="cancel"
        >{{ t('regression.cancel') }}</Button
      >
      <span
        v-if="report"
        role="status"
        >{{ t(`regression.${report.status}`) }} ·
        {{
          t('regression.progress', {
            passed: report.passed,
            count: report.total,
            left: report.remaining,
          })
        }}</span
      >
    </Space>
    <ul v-if="report">
      <li
        v-for="item in report.items"
        :key="item.api_id + '/' + item.case_key"
      >
        <Space wrap>
          <span>{{ names[item.api_id] }}</span
          ><code>{{ item.case_key }}</code>
          <span>{{ t(`regression.fixture.${item.fixture_kind}`) }}</span>
          <span v-if="item.dataset_rows">{{
            t('regression.dataset', { count: item.dataset_rows })
          }}</span>
          <span
            v-if="item.previous"
            :title="item.previous.preview_at"
          >
            {{
              t('regression.previous', {
                time: new Date(item.previous.preview_at).toLocaleString(),
                result: t(`regression.${item.previous.offline}`),
              })
            }}
            <strong v-if="item.previous.revision_changed">{{ t('regression.revision') }}</strong>
          </span>
          <span v-else>{{ t('regression.first') }}</span>
          <span>{{ t('regression.offline') }} · {{ t(`regression.${item.offline}`) }}</span>
          <code
            v-for="field in item.differences"
            :key="field"
            >{{ field }}</code
          >
          <span>{{ t('regression.live') }} · {{ t(`regression.${item.live}`) }}</span>
          <code
            v-for="field in item.live_differences"
            :key="field"
            >{{ field }}</code
          >
          <Popconfirm
            v-if="report.status !== 'cancelled' && canVerify(item)"
            :content="t('regression.confirm')"
            @ok="verify(item)"
          >
            <Button
              size="small"
              :disabled="disabled"
              >{{ t('regression.verify') }}</Button
            >
          </Popconfirm>
        </Space>
      </li>
    </ul>
    <Pagination
      v-if="report && report.total > 50"
      :total="report.total"
      :current="page"
      :page-size="50"
      :disabled="disabled"
      @change="readPage"
    />
  </section>
</template>
