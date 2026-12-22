<script setup lang="ts">
import { downloadWebhookBundle, readWebhookBundle } from './webhookBundles'
import { computed, ref } from 'vue'
import { Button, Input, InputNumber, Select } from '@arco-design/web-vue'
import { admin, type ServiceChoice } from './consoleAPI'
import { useConsoleAccess } from './access'
import { timestamp, type APIRoute, type BodyMode, type RequestSpec } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import { usePageData, useAction, type PageHeading } from '../../shared/src/pageData'
import { confirmDiscard } from '../../shared/src/decision'
import { providePageVisibility } from '../../shared/src/pageVisibility'
import Modal from '../../shared/src/Modal.vue'
import DataTable from '../../shared/src/DataTable.vue'
import PageView from '../../shared/src/PageView.vue'
import SecretInput from '../../shared/src/SecretInput.vue'
import RequestEditor from './api/RequestEditor.vue'
import RequestBindings from './api/RequestBindings.vue'
interface Draft {
  key: string
  name: string
  path: string
  service_id: string
  service_path: string
  request_mode: BodyMode
  public_request: RequestSpec
  service_request: RequestSpec
  bindings: APIRoute['bindings']
  tolerance_seconds: number
  retention_seconds: number
  max_body_bytes: number
  timeout_ms: number
  rate_per_minute: number
  generation?: number
}
interface Credential {
  id: string
  state: 'pending' | 'active' | 'retiring' | 'revoked'
  created_at: string
  expires_at?: string
}
interface Inbound extends Draft {
  id: string
  enabled: boolean
  published_revision?: string
  pending_changes: boolean
  credentials: Credential[]
}
interface Receipt {
  event_id: string
  revision_id: string
  state: 'pending' | 'accepted' | 'failed' | 'unknown'
  request_id: string
  created_at: string
  expires_at: string
  attempts: number
}
const props = defineProps<{ heading: PageHeading; history: boolean }>()
const root = 'webhooks/inbound-endpoints'
const access = useConsoleAccess()
const { data, status, refresh, error } = usePageData(() => admin.list<Inbound>(root), [])
providePageVisibility(status, refresh)
const { run, busy, error: issue } = useAction()
const selected = ref('')
const current = computed(() => data.value.find((row) => row.id === selected.value))
const draft = ref<Draft>()
const tab = ref<
  | 'importBundle'
  | 'newInbound'
  | 'edit'
  | 'credentials'
  | 'publish'
  | 'pause'
  | 'resume'
  | 'activate'
  | 'revoke'
>()
const secret = ref('')
const grace = ref(0)
const credential = ref<Credential>()
const services = ref<ServiceChoice[]>([])
const receipts = ref<Receipt[]>([])
let baseline = ''
interface BundlePreview {
  key: string
  path: string
  service_id: string
  credential_required: true
}
const preview = ref<BundlePreview>()
let bundle: unknown
function download(row: Inbound) {
  return run(() => downloadWebhookBundle(root + '/' + row.id, row.key + '.inbound'))
}
function inspect(event: Event) {
  preview.value = undefined
  bundle = undefined
  const file = (event.currentTarget as HTMLInputElement).files?.[0]
  if (!file) return
  return run(async () => {
    bundle = await readWebhookBundle(file, 'InboundEndpointBundle')
    preview.value = await admin.send<BundlePreview>(root + '/bundle/preview', 'POST', bundle)
  })
}
const limits = {
  tolerance_seconds: [30, 300],
  retention_seconds: [3600, 2592000],
  max_body_bytes: [1, 1048576],
  timeout_ms: [0, 10000],
  rate_per_minute: [0, 60000],
} as const
const modes = ['passthrough', 'validate', 'transform'] as const
function fresh(): Draft {
  return {
    key: '',
    name: '',
    path: '/api/webhooks/',
    service_id: '',
    service_path: '/',
    request_mode: 'passthrough',
    public_request: { format: 'json', body_required: true },
    service_request: { format: 'json' },
    bindings: [],
    tolerance_seconds: 300,
    retention_seconds: 86400,
    max_body_bytes: 262144,
    timeout_ms: 3000,
    rate_per_minute: 0,
  }
}
const ready = computed(() => status.value === 'ready')
async function canLeave() {
  return (
    !busy.value &&
    (!tab.value ||
      (!secret.value && (!draft.value || JSON.stringify(draft.value) === baseline)) ||
      (await confirmDiscard(t('draftSafety.discard'))))
  )
}
defineExpose({
  canLeave,
  hasUnsaved: () =>
    busy.value || !!secret.value || (!!draft.value && JSON.stringify(draft.value) !== baseline),
})
function clear() {
  preview.value = undefined
  bundle = undefined
  draft.value = undefined
  secret.value = ''
  credential.value = undefined
  tab.value = undefined
  issue.value = ''
  grace.value = 0
}
async function close() {
  if (await canLeave()) clear()
}
function open(action: NonNullable<typeof tab.value>, item?: Inbound) {
  return run(async () => {
    selected.value = item?.id ?? ''
    if (action === 'edit' || action === 'newInbound') {
      services.value = (await admin.list<ServiceChoice>('service-choices')).filter(
        (u) => u.enabled && u.published_config?.caller_identity?.type === 'signed_jwt',
      )
      mapping = undefined
      schema = undefined
      const initial = fresh()
      if (item) {
        const { id, enabled, published_revision, pending_changes, credentials, ...config } = item
        draft.value = JSON.parse(JSON.stringify(config))
      } else draft.value = initial
      baseline = JSON.stringify(draft.value)
    }
    tab.value = action
  })
}
let mapping: Pick<Draft, 'service_request' | 'bindings'> | undefined
let schema: RequestSpec['body']
function changeMode(mode: BodyMode) {
  const row = draft.value
  if (!row || mode === row.request_mode) return
  if (row.request_mode === 'transform')
    mapping = { service_request: row.service_request, bindings: row.bindings }
  if (row.public_request.body) schema = row.public_request.body
  row.request_mode = mode
  if (mode === 'passthrough') delete row.public_request.body
  else row.public_request.body ??= schema ?? { type: 'object', properties: {} }
  row.service_request =
    mode === 'transform'
      ? (mapping?.service_request ?? {
          format: 'json',
          body_required: true,
          body: { type: 'object', properties: {} },
        })
      : { format: 'json' }
  row.bindings = mode === 'transform' && mapping ? mapping.bindings : []
}
function historyFor(id: string) {
  selected.value = id
  receipts.value = []
  return run(async () => {
    receipts.value = await admin.list<Receipt>(root + '/' + id + '/receipts')
  })
}
async function reload() {
  await refresh()
  if (props.history && current.value && ready.value) await historyFor(selected.value)
}
function submit() {
  if (!ready.value) return
  return run(async () => {
    const path = root + '/' + selected.value
    const action = tab.value
    switch (action) {
      case 'importBundle':
        if (!preview.value) return
        await admin.send(root + '/bundle/import', 'POST', bundle)
        break
      case 'newInbound':
        await admin.send(root, 'POST', draft.value)
        break
      case 'edit':
        await admin.send(path, 'PUT', draft.value)
        break
      case 'publish':
        await admin.send(path + '/publish', 'POST', { generation: current.value?.generation })
        break
      case 'pause':
      case 'resume':
        await admin.send(path, 'PATCH', { enabled: action === 'resume' })
        break
      case 'credentials':
        await admin.send(path + '/credentials', 'POST', { secret: secret.value })
        break
      case 'activate':
      case 'revoke':
        await admin.send(
          path + '/credentials/' + credential.value!.id + '/' + action,
          'POST',
          action === 'activate' ? { grace_seconds: grace.value } : {},
        )
        break
      default:
        return
    }
    clear()
    await refresh()
  })
}
</script>
<template>
  <PageView
    :title="heading.title"
    :load-status="status"
    :load-error="error"
    :reload="reload"
    :reload-disabled="busy || !!tab"
    :error="!tab ? issue : ''"
  >
    <template #actions
      ><Button
        v-if="!history && access.can('inbound:write') && access.can('services:read')"
        type="primary"
        :disabled="!ready || busy"
        @click="open('newInbound')"
        >{{ t('wh.newInbound') }}</Button
      ><Button
        v-if="!history && access.can('inbound:write') && access.can('services:read')"
        :disabled="busy || !ready"
        @click="open('importBundle')"
        >{{ t('wh.importBundle') }}</Button
      ></template
    >
    <template v-if="history">
      <Select
        :placeholder="t('wh.inbound-endpoints')"
        :disabled="busy || !ready"
        allow-search
        :model-value="selected"
        :options="data.map((e) => ({ label: e.name + ' · ' + e.path, value: e.id }))"
        @change="(id) => historyFor(String(id))"
      />
      <DataTable
        v-if="current && ready"
        :rows="receipts"
        :columns="[
          t('webhookDelivery.eventID'),
          t('wh.requestId'),
          t('common.status'),
          t('webhookDelivery.attempts'),
          t('common.created'),
          t('wh.expires'),
          t('wh.revision'),
        ]"
      >
        <template #default="{ row, column }"
          ><code v-if="column === 0">{{ row.event_id }}</code
          ><code v-if="column === 1">{{ row.request_id }}</code>
          <span v-if="column === 2">{{ t(`wh.${row.state}`) }}</span>
          <span v-if="column === 3">{{ row.attempts }}</span>
          <span v-if="column === 4">{{ timestamp(row.created_at) }}</span
          ><span v-if="column === 5">{{ timestamp(row.expires_at) }}</span
          ><code v-if="column === 6">{{ row.revision_id }}</code>
        </template></DataTable
      >
    </template>
    <DataTable
      v-else
      :rows="data"
      :columns="[
        t('common.name'),
        t('routeForm.publicPath'),
        t('wh.revision'),
        t('common.status'),
        t('common.actions'),
      ]"
    >
      <template #default="{ row, column }">
        <span v-if="column === 0">{{ row.name }} · {{ row.key }}</span>
        <code v-if="column === 1">POST {{ row.path }}</code>
        <span v-if="column === 2"
          >{{ row.published_revision || '-' }} {{ row.pending_changes ? t('wh.draft') : '' }}</span
        >
        <span v-if="column === 3">{{ t(row.enabled ? 'common.enabled' : 'common.disabled') }}</span>
        <div
          v-if="column === 4"
          class="action-row"
          :inert="!ready || busy"
        >
          <Button
            v-if="
              access.can('inbound:write', 'inbound_endpoint', row.id) &&
              access.can('services:read', 'service', row.service_id)
            "
            @click="open('edit', row)"
            >{{ t('wh.editInbound') }}</Button
          >
          <Button
            v-if="row.published_revision && access.can('services:read', 'service', row.service_id)"
            @click="download(row)"
            >{{ t('apiBundles.downloadBundle') }}</Button
          >
          <Button
            v-if="access.can('inbound:credentials', 'inbound_endpoint', row.id)"
            @click="open('credentials', row)"
            >{{ t('wh.credentials') }}</Button
          >
          <Button
            v-if="
              access.can('inbound:publish', 'inbound_endpoint', row.id) &&
              access.can('services:read', 'service', row.service_id) &&
              row.pending_changes
            "
            @click="open('publish', row)"
            >{{ t('wh.publish') }}</Button
          >
          <Button
            v-if="access.can('inbound:write', 'inbound_endpoint', row.id)"
            @click="open(row.enabled ? 'pause' : 'resume', row)"
            >{{ t(row.enabled ? 'wh.pause' : 'wh.resume') }}</Button
          >
        </div></template
      >
    </DataTable>
    <template #dialogs>
      <Modal
        v-if="tab"
        :wide="!!draft"
        :title="t(tab === 'edit' ? 'wh.editInbound' : `wh.${tab}`)"
        :busy="busy"
        :error="issue"
        :submit="
          tab === 'credentials'
            ? t('wh.stage')
            : draft
              ? t('common.save')
              : t(tab === 'edit' ? 'wh.editInbound' : `wh.${tab}`)
        "
        :submit-disabled="
          !ready ||
          (tab === 'credentials' && !secret) ||
          (tab === 'importBundle' && !preview) ||
          (!!draft &&
            (!draft.service_id ||
              !draft.path.startsWith('/api/webhooks/') ||
              draft.path.length <= 14 ||
              (draft.timeout_ms > 0 && draft.timeout_ms < 100)))
        "
        @submit="submit"
        @close="close"
      >
        <template v-if="tab === 'importBundle'">
          <p>{{ t('wh.importHint') }}</p>
          <input
            type="file"
            accept="application/json,.json"
            :disabled="busy"
            @change="inspect"
          />
          <template v-if="preview"
            ><p>{{ preview.key }} · POST {{ preview.path }}</p>
            <p>{{ t('routeForm.service') }} · {{ preview.service_id }}</p></template
          >
        </template>
        <template v-else-if="draft">
          <label
            >{{ t('common.name')
            }}<Input
              v-model.trim="draft.name"
              :input-attrs="{ required: true }"
          /></label>
          <label
            >{{ t('wh.key')
            }}<Input
              v-model.trim="draft.key"
              :readonly="!!current"
              :input-attrs="{ required: true }"
          /></label>
          <label
            >POST · {{ t('routeForm.publicPath')
            }}<Input
              v-model.trim="draft.path"
              :readonly="!!current"
              :input-attrs="{ required: true, maxlength: 512 }"
          /></label>
          <div class="control-field">
            <span>{{ t('routeForm.service') }}</span>
            <Select
              :aria-label="t('routeForm.service')"
              :disabled="!!current"
              v-model="draft.service_id"
              allow-search
              :options="services.map((u) => ({ label: u.name, value: u.id }))"
            />
          </div>
          <p>{{ t('wh.fixed') }}</p>
          <label
            >POST · {{ t('routeForm.servicePath')
            }}<Input
              v-model.trim="draft.service_path"
              :input-attrs="{ required: true }"
          /></label>
          <div class="control-field">
            <span>{{ t('bodyMode.request') }}</span>
            <Select
              :aria-label="t('bodyMode.request')"
              :model-value="draft.request_mode"
              :options="modes.map((value) => ({ value, label: t(`bodyMode.${value}`) }))"
              @change="(mode) => changeMode(mode as BodyMode)"
            />
          </div>
          <p>{{ t('wh.modeHint') }}</p>
          <RequestEditor
            v-if="draft.request_mode !== 'passthrough'"
            :spec="draft.public_request"
            :title="t('routeForm.publicRequest')"
            body-allowed
            public-input
            fixed-json
          />
          <template v-if="draft.request_mode === 'transform'">
            <RequestEditor
              :spec="draft.service_request"
              :title="t('routeForm.serviceRequest')"
              body-allowed
              fixed-json
            />
            <RequestBindings :route="draft" />
          </template>
          <div class="form-grid">
            <label
              v-for="([min, max], key) in limits"
              :key="key"
              >{{ t(`wh.${key}`)
              }}<InputNumber
                :min="min"
                :max="max"
                v-model="draft[key]"
                :precision="0"
            /></label>
          </div>
        </template>
        <template v-else-if="current">
          <p>{{ current.name }} · POST {{ current.path }} → {{ current.service_path }}</p>
          <template v-if="tab === 'credentials'">
            <p>{{ t('wh.inboundHelp') }}</p>
            <div
              v-for="c in current.credentials"
              :key="c.id"
              class="action-row"
            >
              <code>{{ c.id }}</code
              >{{ t(`wh.${c.state}`) }} · {{ timestamp(c.created_at) }}
              <span v-if="c.expires_at">{{ timestamp(c.expires_at) }}</span>
              <Button
                v-if="c.state === 'pending'"
                :disabled="!!secret"
                @click="
                  () => {
                    credential = c
                    tab = 'activate'
                    secret = ''
                  }
                "
                >{{ t('wh.activate') }}</Button
              >
              <Button
                v-if="c.state !== 'revoked'"
                :disabled="!!secret"
                @click="
                  () => {
                    credential = c
                    tab = 'revoke'
                    secret = ''
                  }
                "
                >{{ t('wh.revoke') }}</Button
              >
            </div>
            <SecretInput
              v-model="secret"
              :name="t('wh.credentials')"
            />
          </template>
          <template v-if="credential">
            <code>{{ credential.id }}</code>
            <label v-if="tab === 'activate'"
              >{{ t('wh.grace')
              }}<InputNumber
                v-model="grace"
                :min="0"
                :max="3600"
                :precision="0"
            /></label>
          </template>
          <p v-if="tab === 'publish'">
            {{ t('bodyMode.request') }} · {{ t(`bodyMode.${current.request_mode}`) }}
          </p>
        </template>
      </Modal>
    </template>
  </PageView>
</template>
