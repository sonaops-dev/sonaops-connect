<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import EnableDialog from '../EnableDialog.vue'
import UpstreamChanges from '../UpstreamChanges.vue'
import UpstreamCredentials from '../UpstreamCredentials.vue'
import UpstreamForm from '../UpstreamForm.vue'
import UpstreamRelease from '../UpstreamRelease.vue'
import { useEnable } from '../useEnable'
import { admin } from '../consoleAPI'
import type { GatewayStatus, Upstream, UpstreamConfig, UpstreamCredential, UpstreamInput, UpstreamRegistration } from '../consoleAPI'

const props = defineProps<{ heading: PageHeading }>()
const { data: upstreams, busy, error, refresh } = usePageData(() => admin.list<Upstream>('upstreams'), [])
const runtime = usePageData(() => admin.get<GatewayStatus>('gateway-status'), null)
let statusTimer: ReturnType<typeof setInterval>
onMounted(() => {
  statusTimer = setInterval(() => {
    if (!runtime.busy.value && document.visibilityState === 'visible') void runtime.refresh()
  }, 5000)
})
onUnmounted(() => clearInterval(statusTimer))
const { search, matches } = useSearch()
const filtered = computed(() => upstreams.value.filter((row) => matches([row.name, row.identifier, row.host])))
const selectedID = ref('')
const selected = computed(() => upstreams.value.find((row) => row.id === selectedID.value))
const form = ref<{ id: string; draft: UpstreamInput }>()
const networks = ref('')
const registrationKey = ref<UpstreamCredential>()
const registration = ref<{
  id: string
  name: string
  identifier: string
  has_active_credential: boolean
  pending_credential_id: string
}>()
const signingUpstream = computed(() => selected.value ?? registration.value)
const dialog = ref<'publish' | 'rollback' | 'credentials' | 'probe'>()
interface ProbeResult {
  code: string
  latency_ms: number
  status?: number
}
const result = ref<ProbeResult>()
const { busy: saving, error: actionError, run } = useAction()
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)

function endpoint(config: UpstreamConfig) {
  const host = config.host.includes(':') ? '[' + config.host + ']' : config.host
  const defaultPort = config.scheme === 'https' ? 443 : 80
  return config.scheme + '://' + host + (config.port === defaultPort ? '' : ':' + config.port)
}

function openForm(row?: Upstream) {
  actionError.value = ''
  networks.value = row?.allow_cidrs?.join('\n') ?? ''
  form.value = {
    id: row?.id ?? '',
    draft: {
      identifier: row?.identifier,
      name: row?.name ?? '',
      address: row ? endpoint(row) : '',
      description: row?.description ?? '',
      allow_cidrs: [],
      timeout_ms: row?.timeout_ms ?? 0,
      health_path: row?.health_path ?? '',
      breaker_failures: row?.breaker_failures ?? 0,
      breaker_cooldown_ms: row?.breaker_cooldown_ms ?? 0,
    },
  }
}

function save() {
  const entry = form.value
  if (!entry) return
  const draft = { ...entry.draft, allow_cidrs: networks.value.split(/[\s,]+/).filter(Boolean) }
  const path = entry.id ? 'upstreams/' + entry.id : 'upstreams'
  return run(async () => {
    if (entry.id) {
      await admin.send(path, 'PUT', draft)
    } else {
      const registered = await admin.send<UpstreamRegistration>(path, 'POST', draft)
      selectedID.value = registered.id
      registrationKey.value = registered.credential
      registration.value = {
        id: registered.id,
        name: draft.name,
        identifier: registered.identifier,
        has_active_credential: false,
        pending_credential_id: registered.credential.id,
      }
      dialog.value = 'credentials'
    }
    form.value = undefined
    await refresh()
  }, entry.id ? 'Draft saved' : 'Upstream registered')
}

function closeCredentials() {
  registrationKey.value = undefined
  registration.value = undefined
  dialog.value = undefined
}

function reload() {
  return Promise.all([refresh(), runtime.refresh()])
}

function test(row: Upstream) {
  dialog.value = 'probe'
  result.value = undefined
  return run(async () => {
    result.value = await admin.send<ProbeResult>('upstreams/' + row.id + '/test', 'POST', {})
  })
}

const probeMessages: Record<string, string> = {
  ok: 'Connection succeeded',
  egress_denied: 'Destination denied by the gateway network policy',
  dns_failed: 'The gateway could not resolve the hostname',
  timeout: 'The health check timed out',
  connection_failed: 'The gateway could not connect',
  tls_failed: 'TLS verification failed',
  unexpected_status: 'The health check returned an unexpected HTTP status',
}

function releaseSaved() {
  dialog.value = undefined
  void reload()
}
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="reload"
  >
    <template #actions>
      <Button v-if="selected" @click="selectedID = ''">All upstreams</Button>
      <Button v-else type="primary" @click="openForm()">Register upstream</Button>
    </template>
    <section class="panel padded">
      <div class="action-row">
        <h2>Gateway configuration</h2>
        <span v-if="runtime.data.value?.error" class="pill danger">Load failed</span>
        <span v-else-if="runtime.data.value?.desired_generation && runtime.data.value.generation !== runtime.data.value.desired_generation" class="pill warn">Applying release</span>
      </div>
      <p v-if="runtime.error.value" role="status">{{ runtime.error.value }}</p>
      <p v-else-if="!runtime.data.value && runtime.busy.value" role="status">Checking gateway…</p>
      <template v-else-if="runtime.data.value">
        <p>
          Instance <code>{{ runtime.data.value.instance_id }}</code>
          <template v-if="runtime.data.value.release_id">
            · Loaded release #{{ runtime.data.value.release_id }}
            · Generation {{ runtime.data.value.generation }}
            · Format {{ runtime.data.value.schema_version }}
          </template>
          <template v-else> · No published release loaded</template>
        </p>
        <p v-if="runtime.data.value.error" role="alert">
          Generation {{ runtime.data.value.attempted_generation }}: {{ runtime.data.value.error }}
        </p>
      </template>
    </section>

    <template v-if="selected">
      <section class="panel">
        <div class="panel-title">
          <div>
            <div class="action-row">
              <h2>{{ selected.name }}</h2>
              <span class="pill" :class="selected.enabled ? 'good' : 'danger'">{{ selected.enabled ? 'Enabled' : 'Disabled' }}</span>
              <span class="pill" :class="selected.published ? 'good' : 'warn'">{{ selected.published ? 'Published' : 'Draft only' }}</span>
            </div>
            <p>JWT audience <code>{{ selected.identifier }}</code></p>
            <p v-if="selected.description">{{ selected.description }}</p>
          </div>
          <div class="action-row">
            <Button @click="openForm(selected)">Edit draft</Button>
            <Button @click="test(selected)">Test connection</Button>
            <Button type="primary" @click="dialog = 'publish'">Preview release</Button>
          </div>
        </div>
        <div class="upstream-detail">
          <div>
            <h3>Draft address</h3>
            <code>{{ endpoint(selected) }}</code>
          </div>
          <div>
            <h3>Published address</h3>
            <code>{{ selected.published_config ? endpoint(selected.published_config) : '—' }}</code>
          </div>
          <div>
            <h3>Signing key</h3>
            <span :class="['pill', selected.has_active_credential ? 'good' : 'warn']">
              {{ selected.has_active_credential ? 'Active key' : 'No active key' }}
            </span>
          </div>
        </div>
        <div class="upstream-detail-actions action-row">
          <Button @click="dialog = 'credentials'">Signing credentials</Button>
          <Button :disabled="!selected.published" @click="dialog = 'rollback'">Roll back upstream</Button>
          <Button :status="selected.enabled ? 'danger' : 'normal'" @click="toggle(selected.id, selected.name, selected.enabled)">
            {{ selected.enabled ? 'Disable upstream' : 'Enable upstream' }}
          </Button>
          <a href="#audit">Audit log</a>
        </div>
      </section>
      <section class="panel">
        <div class="panel-title"><h2>Draft changes</h2></div>
        <div class="upstream-content">
          <UpstreamChanges :current="selected.published_config" :next="selected" next-label="Draft" />
        </div>
      </section>
      <section class="panel">
        <div class="panel-title"><h2>Referenced APIs</h2><a href="#apis">Manage APIs</a></div>
        <div v-if="selected.referenced_apis?.length" class="table-wrap">
          <DataTable :rows="selected.referenced_apis" :columns="['API', 'References']">
            <template #default="{ row, column }">
              <strong v-if="column === 0">{{ row.name }}</strong>
              <div v-else class="action-row">
                <span v-if="row.draft" class="pill warn">Draft</span>
                <span v-if="row.published" class="pill good">Published</span>
              </div>
            </template>
          </DataTable>
        </div>
        <EmptyState v-else title="No API references" detail="Select this upstream when defining an API." />
      </section>
    </template>

    <section v-else class="panel">
      <div v-if="upstreams.length" class="toolbar">
        <input v-model="search" type="search" placeholder="Filter this list" aria-label="Filter this list" />
      </div>
      <div class="table-wrap">
        <DataTable v-if="filtered.length" :rows="filtered" :columns="['Upstream', 'Draft address', 'Status', 'Actions']">
          <template #default="{ row, column }">
            <template v-if="column === 0"><strong>{{ row.name }}</strong><small>{{ row.identifier }}</small></template>
            <code v-if="column === 1">{{ endpoint(row) }}</code>
            <div v-if="column === 2" class="action-row">
              <span class="pill" :class="row.published ? 'good' : 'warn'">{{ row.published ? 'Published' : 'Draft only' }}</span>
              <span v-if="!row.enabled" class="pill danger">Disabled</span>
            </div>
            <Button v-if="column === 3" type="text" @click="selectedID = row.id">Manage</Button>
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? 'No matching upstreams' : 'No upstreams registered'"
          :detail="search ? 'Try a different name, audience, or host.' : 'Register your first upstream, test its connection, then publish its configuration.'"
        />
      </div>
    </section>

    <template #dialogs>
      <Modal
        v-if="form"
        :title="form.id ? 'Edit upstream draft' : 'Register upstream'"
        :submit="form.id ? 'Save draft' : 'Register'"
        :busy="saving"
        :error="actionError"
        wide
        @close="form = undefined"
        @submit="save"
      >
        <UpstreamForm v-model:networks="networks" :draft="form.draft" :editing="Boolean(form.id)" />
      </Modal>
      <Modal
        v-if="dialog === 'probe'"
        title="Connection test"
        :busy="saving"
        :error="actionError"
        @close="dialog = undefined"
      >
        <p class="muted">The gateway tests the draft address or configured health check path.</p>
        <p v-if="saving" role="status">Testing connection…</p>
        <template v-else-if="result">
          <strong role="status">{{ probeMessages[result.code] || 'Connection test failed' }}</strong>
          <p>{{ result.latency_ms }} ms<span v-if="result.status"> · HTTP {{ result.status }}</span></p>
        </template>
      </Modal>
      <UpstreamRelease
        v-if="selected && (dialog === 'publish' || dialog === 'rollback')"
        :upstream="selected"
        :rollback="dialog === 'rollback'"
        @close="dialog = undefined"
        @released="releaseSaved"
      />
      <UpstreamCredentials
        v-if="signingUpstream && dialog === 'credentials'"
        :upstream="signingUpstream"
        :initial-key="registrationKey"
        @close="closeCredentials"
        @hide-key="registrationKey = undefined"
        @changed="refresh"
      />
      <EnableDialog
        v-if="pendingStatus"
        entity="upstreams"
        :item="pendingStatus"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>

<style scoped>
.upstream-content,
.upstream-detail,
.upstream-detail-actions {
  padding: 16px 20px;
}
.upstream-detail {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 230px), 1fr));
  gap: 16px;
}
.upstream-detail h3 {
  font-size: 13px;
  margin-bottom: 6px;
}
.upstream-detail code {
  overflow-wrap: anywhere;
}
.upstream-detail-actions {
  border-top: 1px solid var(--line);
}
</style>
