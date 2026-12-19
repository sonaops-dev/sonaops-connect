<script setup lang="ts">
import { ref, onBeforeUnmount, watch } from 'vue'
import { Alert, Button, InputSearch, Spin } from '@arco-design/web-vue'
import WorkspaceDrawer from '../../shared/src/WorkspaceDrawer.vue'
import { APIError, timestamp, type CallLog } from '../../shared/src/api'
import { t, type MessageKey } from '../../shared/src/locale'
import { admin } from './consoleAPI'
import { useConsoleAccess } from './access'

type Root = { kind: 'service' | 'schema' | 'api' | 'global'; id?: string; revision?: string }
type Node = { id: string; key: string; revision: string }
type Report = {
  base_version: number
  apis: {
    id: string
    name: string
    method: string
    path: string
    service?: Node
    schemas: Node[]
  }[]
  applications: {
    id: string
    name: string
    granted: boolean
    last_call?: string
    outcome?: CallLog['outcome']
  }[]
  activity_from?: string
  next?: string
}
const props = defineProps<Root & { hideTrigger?: boolean }>()
const access = useConsoleAccess()
const pending = ref(false)
const visible = ref(false)
const error = ref<MessageKey>()
const report = ref<Report>()
const root = ref<Root>(props)
const pages = ref<string[]>([''])
const search = ref('')
let appliedSearch = ''
let sequence = 0
function close() {
  sequence++
  visible.value = false
  pending.value = false
  report.value = undefined
  error.value = undefined
}
onBeforeUnmount(close)
watch(() => [props.kind, props.id, props.revision], close)
function show(target: Root = props) {
  visible.value = true
  root.value = target
  search.value = ''
  void load()
}
defineExpose({ show })
async function load(page?: string[]) {
  const history = page ?? ['']
  if (page) search.value = appliedSearch
  else appliedSearch = search.value.trim()
  const current = ++sequence
  const query = new URLSearchParams({ kind: root.value.kind })
  if (root.value.id) query.set('id', root.value.id)
  if (root.value.revision) query.set('revision', root.value.revision)
  if (search.value.trim()) query.set('search', search.value.trim())
  const after = history.at(-1)
  if (after) query.set('after', after)
  if (report.value && page) query.set('base_version', String(report.value.base_version))
  pending.value = true
  error.value = undefined
  try {
    const result = await admin.get<Report>(`dependencies?${query}`)
    if (current !== sequence) return
    report.value = result
    pages.value = history
  } catch (e) {
    if (current !== sequence) return
    const status = e instanceof APIError ? e.status : 0
    report.value = undefined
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
function short(revision: string) {
  return revision.replace(/^sha256:/, '').slice(0, 12)
}
</script>
<template>
  <Button
    v-if="!hideTrigger && access.can('apis:read')"
    @click="show()"
    >{{ t(kind === 'global' ? 'inventory.global' : 'deps.title') }}</Button
  >
  <WorkspaceDrawer
    :visible="visible"
    :title="t(kind === 'global' ? 'inventory.global' : 'deps.title')"
    width="min(780px, 100vw)"
    mask-closable
    @cancel="close"
  >
    <div class="action-row">
      <Button
        v-if="root.id !== id || root.kind !== kind || root.revision !== revision"
        @click="show()"
        >{{ t('deps.origin') }}</Button
      >
      <InputSearch
        v-if="root.kind !== 'api' || access.can('applications:read')"
        v-model="search"
        allow-clear
        :max-length="60"
        :placeholder="
          t(
            root.kind === 'global'
              ? 'inventory.term'
              : root.kind === 'api'
                ? 'deps.appSearch'
                : 'deps.apiSearch',
          )
        "
        :aria-label="t('common.search')"
        :disabled="pending"
        style="max-width: 320px"
        @search="load()"
        @clear="load()"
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
    <Spin v-else-if="pending" />
    <template v-else-if="report">
      <p>{{ t('migration.release', { base: report.base_version }) }} · {{ t('deps.scope') }}</p>
      <p v-if="!report.apis.length">{{ t('deps.empty') }}</p>
      <article
        v-for="api in report.apis"
        :key="api.id"
      >
        <h3>
          <a
            :href="'#apis?id=' + api.id"
            @click="close"
            >{{ api.name }}</a
          >
        </h3>
        <code>{{ api.method }} {{ api.path }}</code>
        <div
          v-if="api.service"
          class="line"
        >
          <span>{{ t('deps.service') }}</span>
          <a
            :href="'#services?id=' + api.service.id"
            @click="close"
            >{{ api.service.key }}</a
          >
          <code :title="api.service.revision">{{ short(api.service.revision) }}</code>
          <Button
            type="text"
            v-if="root.kind !== 'service'"
            @click="show({ kind: 'service', id: api.service.id })"
            >{{ t('deps.related') }}</Button
          >
        </div>
        <div
          v-for="schema in api.schemas"
          :key="schema.id + schema.revision"
          class="line"
        >
          <span>Schema</span>
          <Button
            type="text"
            @click="show({ kind: 'schema', id: schema.id, revision: schema.revision })"
            >{{ schema.key }}</Button
          >
          <code :title="schema.revision">{{ short(schema.revision) }}</code>
        </div>
        <Button
          v-if="root.kind !== 'api' && access.can('applications:read')"
          @click="show({ kind: 'api', id: api.id })"
          >{{ t('deps.apps') }}</Button
        >
      </article>
      <template v-if="root.kind === 'api' && access.can('applications:read')">
        <h3>{{ t('deps.apps') }}</h3>
        <p class="muted">
          {{
            report.activity_from
              ? t('deps.history', { from: timestamp(report.activity_from) })
              : t('deps.grantsOnly')
          }}
        </p>
        <p v-if="!report.applications.length">{{ t('deps.empty') }}</p>
        <article
          v-for="app in report.applications"
          :key="app.id"
        >
          <div>
            <a
              :href="'#applications?id=' + app.id"
              @click="close"
              >{{ app.name }}</a
            >
            · {{ t(app.granted ? 'migration.granted' : 'migration.noGrant') }}
          </div>
          <code class="muted">{{ app.id }}</code>
          <div v-if="report.activity_from">
            <a
              :href="'#logs?api_id=' + root.id + '&application_id=' + app.id"
              @click="close"
              >{{ t('inventory.logs') }}</a
            >
            · {{ t('migration.last') }} ·
            {{ app.last_call ? timestamp(app.last_call) : t('deps.none') }}
            <template v-if="app.outcome">· {{ t(`callLogs.outcome.${app.outcome}`) }}</template>
          </div>
        </article>
      </template>
      <div
        v-if="pages.length > 1 || report.next"
        class="action-row"
      >
        <Button
          :disabled="pages.length === 1"
          @click="load(pages.slice(0, -1))"
          >{{ t('dataTable.previous') }}</Button
        >
        <span>{{ pages.length }}</span>
        <Button
          :disabled="!report.next"
          @click="report.next && load([...pages, report.next])"
          >{{ t('dataTable.next') }}</Button
        >
      </div>
    </template>
  </WorkspaceDrawer>
</template>
<style scoped>
article {
  display: grid;
  gap: 8px;
  justify-items: start;
  border-top: 1px solid var(--color-border-2);
  padding-block: 16px;
  overflow-wrap: anywhere;
  grid-template-columns: minmax(0, 1fr);
}
article h3 {
  margin: 0;
}
.line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
a {
  color: rgb(var(--primary-6));
}
</style>
