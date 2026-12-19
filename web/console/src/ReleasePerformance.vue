<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Alert, Button, Select, Skeleton, Table } from '@arco-design/web-vue'
import { timestamp, uiMessage } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import { businessColumns } from '../../shared/src/typography'
import { admin } from './consoleAPI'
import type { Version } from './consoleAPI'

interface Latency {
  count: number
  p50_ms: number | null
  p95_ms: number | null
  p99_ms: number | null
}
interface Sample {
  total: number
  success: number
  errors: number
  timeouts: number
  rejected: number
  canceled: number
  http: Latency
  stream: Latency
}
interface Pair {
  id: string
  name: string
  before: Sample
  after: Sample
}
interface Exclusions {
  missing_resource: number
  missing_version: number
  other_version: number
}
interface Report {
  sample_status: 'empty' | 'small' | 'sufficient'
  before_excluded: Exclusions
  after_excluded: Exclusions
  version_id: number
  previous_id: number
  from: string
  published_at: string
  to: string
  confirmed: boolean
  shortened: boolean
  summary: Pair
  apis: Pair[]
  applications: Pair[]
}
const props = defineProps<{ version: number; versions: Version[]; rollback: boolean }>()
defineEmits<{ restore: [id: number] }>()
const minutes = ref(30)
const api = ref<string>()
const application = ref<string>()
const report = ref<Report>()
const busy = ref(false)
const failure = ref('')
const opened = ref(false)
let generation = 0
async function load() {
  opened.value = true
  const token = ++generation
  busy.value = true
  failure.value = ''
  const query = new URLSearchParams({ minutes: String(minutes.value) })
  if (api.value) query.set('api_id', api.value)
  if (application.value) query.set('application_id', application.value)
  try {
    const result = await admin.get<Report>('versions/' + props.version + '/performance?' + query)
    if (token === generation) report.value = result
  } catch (e) {
    if (token !== generation) return
    report.value = undefined
    failure.value = e instanceof Error ? uiMessage(e.message) : t('performance.failed')
  } finally {
    if (token === generation) busy.value = false
  }
}
watch([minutes, api, application], load)
const restoreTarget = computed(() =>
  props.versions.find((v) => v.id === report.value?.previous_id && v.can_restore),
)
function choices(items: Pair[]) {
  return items.map((item) => ({
    value: item.id,
    label: [item.name, item.before.total + ' → ' + item.after.total, item.id]
      .filter(Boolean)
      .join(' · '),
  }))
}
const columns = computed(() =>
  businessColumns([
    { title: t('performance.metric'), dataIndex: 'metric', width: 160 },
    { title: '#' + report.value?.previous_id, dataIndex: 'before', align: 'right' },
    { title: '#' + props.version, dataIndex: 'after', align: 'right' },
    { title: t('performance.delta'), dataIndex: 'change', align: 'right' },
  ]),
)
function rate(sample: Sample) {
  return sample.total ? (sample.success / sample.total) * 100 : null
}
const rows = computed(() => {
  if (!report.value) return []
  const { before, after } = report.value.summary
  function metric(label: string, read: (sample: Sample) => number | null, percent = false) {
    const a = read(before),
      b = read(after)
    function format(value: number | null, delta = false) {
      if (value === null) return '-'
      return (
        (delta && value > 0 ? '+' : '') +
        (percent ? value.toFixed(2) + (delta ? t('performance.points') : '%') : String(value))
      )
    }
    return {
      metric: label,
      before: format(a),
      after: format(b),
      change: format(a !== null && b !== null && before.total && after.total ? b - a : null, true),
    }
  }
  return [
    metric(t('performance.total'), (s) => s.total),
    metric(t('performance.success'), rate, true),
    ...(['errors', 'timeouts', 'rejected', 'canceled'] as const).map((key) =>
      metric(t(`performance.${key}`), (s) => s[key]),
    ),
    ...(['http', 'stream'] as const).flatMap((kind) => [
      metric(t(`performance.${kind}`), (s) => s[kind].count),
      ...([50, 95, 99] as const).map((p) =>
        metric(
          (kind === 'http' ? 'HTTP' : t('performance.first')) + ' P' + p + ' (ms)',
          (s) => s[kind][`p${p}_ms`],
        ),
      ),
    ]),
  ]
})
</script>

<template>
  <section class="performance">
    <div class="tools">
      <Button
        v-if="!opened"
        @click="load"
        >{{ t('performance.title') }}</Button
      >
      <template v-else>
        <h3>{{ t('performance.title') }}</h3>
        <Select
          v-model="minutes"
          :aria-label="t('performance.window')"
          :options="
            [15, 30, 60].map((value) => ({ value, label: t('performance.minutes', { value }) }))
          "
          style="width: 124px"
        />
        <Button
          :loading="busy"
          @click="load"
          >{{ t('pageView.refresh') }}</Button
        >
      </template>
    </div>
    <Alert
      v-if="failure"
      type="error"
      >{{ failure }}</Alert
    >
    <Skeleton
      v-if="busy && !report"
      animation
    />
    <template v-if="report">
      <Alert v-if="!report.previous_id">{{ t('performance.firstRelease') }}</Alert>
      <template v-else>
        <div class="tools">
          <Select
            v-model="api"
            :aria-label="t('performance.api')"
            :placeholder="t('performance.api')"
            :options="choices(report.apis)"
            allow-clear
            allow-search
            :disabled="busy"
          />
          <Select
            v-model="application"
            :aria-label="t('performance.app')"
            :placeholder="t('performance.app')"
            :options="choices(report.applications)"
            allow-clear
            allow-search
            :disabled="busy"
          />
        </div>
        <p>
          {{
            t('performance.range', {
              start: timestamp(report.from),
              middle: timestamp(report.published_at),
              end: timestamp(report.to),
            })
          }}
        </p>
        <p v-if="report.shortened">{{ t('performance.short') }}</p>
        <Alert
          v-if="!report.confirmed"
          type="warning"
          >{{ t('performance.unconfirmed') }}</Alert
        >
        <p>
          {{
            t('performance.exclusions', {
              resource:
                report.before_excluded.missing_resource +
                ' → ' +
                report.after_excluded.missing_resource,
              missing:
                report.before_excluded.missing_version +
                ' → ' +
                report.after_excluded.missing_version,
              other:
                report.before_excluded.other_version + ' → ' + report.after_excluded.other_version,
            })
          }}
        </p>
        <p v-if="report.sample_status === 'sufficient'">{{ t('performance.sufficient') }}</p>
        <Alert v-if="report.sample_status === 'empty'">{{ t('performance.empty') }}</Alert>
        <Alert v-else-if="report.sample_status === 'small'">{{ t('performance.small') }}</Alert>
        <Table
          row-key="metric"
          :columns="columns"
          :data="rows"
          :pagination="false"
          :loading="busy"
          :scroll="{ x: 520 }"
          size="small"
        />
        <p>{{ t('performance.caveat') }}</p>
        <Button
          v-if="rollback && restoreTarget"
          :disabled="busy"
          @click="$emit('restore', restoreTarget.id)"
          >{{ t('performance.restore', { id: restoreTarget.id }) }}</Button
        >
      </template>
    </template>
  </section>
</template>
<style scoped>
.performance {
  display: grid;
  gap: 12px;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
}
.tools {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
}
.tools > *:not(button, h3) {
  flex: 1 1 180px;
  min-width: 0;
}
h3,
p {
  margin: 0;
  line-height: 22px;
  font-size: 14px;
}
h3 {
  font-weight: 500;
}
p {
  color: var(--color-text-2);
}
</style>
