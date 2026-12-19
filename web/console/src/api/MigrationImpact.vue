<script setup lang="ts">
import { ref, onBeforeUnmount } from 'vue'
import { Alert, Button, Select, Spin } from '@arco-design/web-vue'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import { APIError, timestamp, type CallLog } from '../../../shared/src/api'
import { t, type MessageKey } from '../../../shared/src/locale'
import { admin } from '../consoleAPI'

interface Activity {
  calls: number
  active_utc_days: number
  granted: boolean
  last_call?: string
  last_success?: string
  outcome?: CallLog['outcome']
}
interface Report {
  trend: { from: string; source: number; replacement: number }[]
  base_version: number
  family_id: string
  version: string
  replacement_version?: string
  from: string
  to: string
  applications: {
    id: string
    name: string
    observation: 'parallel' | 'source_only' | 'failed_only' | 'replacement_only' | 'unobserved'
    source: Activity
    replacement?: Activity
  }[]
  unassigned: { id: string; name: string }[]
  next_cursor?: string
}
const props = defineProps<{ apiId: string }>()
const visible = ref(false)
const days = ref(7)
const report = ref<Report>()
const pending = ref(false)
const error = ref<MessageKey>()
const pages = ref<string[]>([])
let sequence = 0
function close() {
  sequence++
  visible.value = false
  pending.value = false
  report.value = undefined
  pages.value = []
  error.value = undefined
}
onBeforeUnmount(close)
function nextPage() {
  const cursor = report.value?.next_cursor
  if (cursor) void load([...pages.value, new URLSearchParams({ limit: '20', cursor }).toString()])
}
async function load(history: string[] = []) {
  const current = ++sequence
  visible.value = true
  pending.value = true
  error.value = undefined
  const end = Date.now()
  const query =
    history.at(-1) ??
    new URLSearchParams({
      limit: '20',
      from: new Date(end - days.value * 86400000).toISOString(),
      to: new Date(end).toISOString(),
    }).toString()
  try {
    const result = await admin.get<Report>(`apis/${props.apiId}/migration-impact?${query}`)
    if (current !== sequence) return
    if (history.length && result.base_version !== report.value?.base_version) {
      error.value = 'migration.stale'
      report.value = undefined
      pages.value = []
      return
    }
    report.value = result
    pages.value = history.length ? history : [query]
  } catch (e) {
    if (current !== sequence) return
    const status = e instanceof APIError ? e.status : 0
    report.value = undefined
    pages.value = []
    error.value =
      status === 409
        ? 'migration.stale'
        : status === 403 || status === 401
          ? 'migration.denied'
          : status === 404
            ? 'migration.unavailable'
            : 'common.requestFailed'
  } finally {
    if (current === sequence) pending.value = false
  }
}
</script>
<template>
  <Button @click="load()">{{ t('migration.title') }}</Button>
  <WorkspaceDrawer
    :visible="visible"
    :title="t('migration.title')"
    width="min(840px, 100vw)"
    mask-closable
    @cancel="close"
  >
    <div class="action-row">
      <Select
        v-model="days"
        style="width: 164px"
        :aria-label="t('migration.range')"
        :disabled="pending"
        :options="
          [1, 7, 30].map((value) => ({ value, label: t('migration.days', { count: value }) }))
        "
        @change="load()"
      />
      <Button
        :loading="pending"
        @click="load()"
        >{{ t('pageView.refresh') }}</Button
      >
    </div>
    <Alert
      v-if="error"
      type="error"
      role="alert"
      >{{ t(error) }}</Alert
    >
    <Spin v-else-if="pending && !report" />
    <template v-if="report">
      <div class="migration-summary">
        <div>
          {{ t('migration.release', { base: report.base_version }) }} ·
          <code>{{ report.family_id }} / {{ report.version }}</code>
          <template v-if="report.replacement_version">
            → <code>{{ report.replacement_version }}</code></template
          >
          <template v-else> · {{ t('migration.noTarget') }}</template>
        </div>
        <div class="muted">{{ timestamp(report.from) }} – {{ timestamp(report.to) }}</div>
        <p>{{ t('migration.coverage') }}</p>
        <details>
          <summary>{{ t('migration.trend') }}</summary>
          <div
            v-for="(bucket, index) in report.trend"
            :key="index"
            class="trend"
          >
            <time>{{ timestamp(bucket.from) }}</time>
            <span>{{ report.version }} · {{ bucket.source }}</span>
            <span v-if="report.replacement_version"
              >{{ report.replacement_version }} · {{ bucket.replacement }}</span
            >
          </div>
        </details>
      </div>
      <p v-if="!report.applications.length && !report.unassigned.length">
        {{ t('migration.empty') }}
      </p>
      <article
        v-for="app in report.applications"
        :key="app.id"
      >
        <div class="action-row">
          <span>{{ app.name }}</span> · <span>{{ t(`migration.${app.observation}`) }}</span>
        </div>
        <code class="muted">{{ app.id }}</code>
        <div class="versions">
          <div
            v-for="(activity, i) in app.replacement ? [app.source, app.replacement] : [app.source]"
            :key="i"
          >
            <div>
              <code>{{ i ? report.replacement_version : report.version }}</code> ·
              {{ t(activity.granted ? 'migration.granted' : 'migration.noGrant') }}
            </div>
            <div>
              {{
                t('migration.frequency', { count: activity.calls, days: activity.active_utc_days })
              }}
            </div>
            <div>{{ t('migration.last') }} · {{ timestamp(activity.last_call) }}</div>
            <div>
              {{ t('migration.outcome') }} ·
              {{ activity.outcome ? t(`callLogs.outcome.${activity.outcome}`) : '-' }}
            </div>
            <div>{{ t('migration.success') }} · {{ timestamp(activity.last_success) }}</div>
          </div>
        </div>
      </article>
      <section v-if="report.unassigned.length">
        <h3>{{ t('migration.unassigned') }}</h3>
        <p
          v-for="developer in report.unassigned"
          :key="developer.id"
        >
          {{ developer.name }} · <code>{{ developer.id }}</code>
        </p>
      </section>
      <div
        v-if="pages.length > 1 || report.next_cursor"
        class="action-row"
      >
        <Button
          :disabled="pending || pages.length <= 1"
          @click="load(pages.slice(0, -1))"
          >{{ t('dataTable.previous') }}</Button
        >
        <span>{{ pages.length }}</span>
        <Button
          :disabled="pending || !report.next_cursor"
          @click="nextPage"
          >{{ t('dataTable.next') }}</Button
        >
      </div>
    </template>
  </WorkspaceDrawer>
</template>
<style scoped>
.trend {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
  justify-content: space-between;
  padding-block: 4px;
}
article,
.migration-summary,
section {
  overflow-wrap: anywhere;
  color: var(--color-text-2);
}
article {
  padding-block: 16px;
  border-top: 1px solid var(--color-border-2);
}
.versions {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(310px, 100%), 1fr));
  gap: 12px;
  margin-top: 8px;
}
.versions > div,
.migration-summary {
  display: grid;
  gap: 4px;
}
</style>
