<script setup lang="ts">
import PageRefreshNotice from '../../../shared/src/PageRefreshNotice.vue'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { watch } from 'vue'
import { Alert, Badge, Button, Form, Input, Message } from '@arco-design/web-vue'
import { APIError, uiMessage } from '../../../shared/src/api'
import { captureWorkspacePosition } from '../../../shared/src/workspaceScroll'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import EnableDialog from '../EnableDialog.vue'
import UpstreamChanges from '../UpstreamChanges.vue'
import UpstreamCredentials from '../UpstreamCredentials.vue'
import UpstreamForm from '../UpstreamForm.vue'
import AuthProfiles from '../AuthProfiles.vue'
import InboundWebhookProfiles from '../InboundWebhookProfiles.vue'
import UpstreamRelease from '../UpstreamRelease.vue'
import { useEnable } from '../useEnable'
import { admin } from '../consoleAPI'
import type {
  GatewayStatus,
  Upstream,
  UpstreamConfig,
  UpstreamCredential,
  UpstreamInput,
  UpstreamRegistration,
  AuthProfile,
} from '../consoleAPI'

const access = useConsoleAccess()
const props = defineProps<{ heading: PageHeading }>()
const {
  data: upstreams,
  busy,
  error,
  status,
  refresh,
} = usePageData(() => admin.list<Upstream>('upstreams'), [])
providePageVisibility(status, refresh)
const runtime = usePageData(
  () =>
    access.can('gateway:read') ? admin.get<GatewayStatus>('gateway-status') : Promise.resolve(null),
  null,
)
let statusTimer: ReturnType<typeof setInterval>
onMounted(() => {
  statusTimer = setInterval(() => {
    if (access.can('gateway:read') && !runtime.busy.value && document.visibilityState === 'visible')
      void runtime.refresh()
  }, 5000)
})
onUnmounted(() => clearInterval(statusTimer))
const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
const filtered = computed(() =>
  upstreams.value.filter((row) => matches([row.name, row.identifier, row.host])),
)
const selectedID = ref('')
const selectedSnapshot = ref<Upstream>()
const actualSelected = computed(() => upstreams.value.find((row) => row.id === selectedID.value))
const selected = computed(
  () =>
    actualSelected.value ??
    (selectedSnapshot.value?.id === selectedID.value ? selectedSnapshot.value : undefined),
)
const listPage = ref(1)
const listPageSize = ref(10)
let listPosition: ReturnType<typeof captureWorkspacePosition> | undefined
watch(search, () => {
  listPage.value = 1
})
watch(selected, (value, previous) => {
  if (value && !previous) {
    listPosition = captureWorkspacePosition()
    listPosition.reset()
  } else if (!value && previous) {
    listPosition?.restore()
    listPosition = undefined
  }
})
const ready = computed(() => status.value === 'ready')
const restricted = computed(() => !['ready', 'refreshing', 'stale'].includes(status.value))
const operationBaseline = ref('')
const targetChanged = computed(() => {
  if (!operationBaseline.value) return false
  const current = actualSelected.value
  if (!current) return true
  if (JSON.stringify(current) === operationBaseline.value) return false
  const issuedId = credentialDialog.value?.expectedPendingId()
  if (dialog.value === 'credentials' && issuedId && current.pending_credential_id === issuedId) {
    const baseline = JSON.parse(operationBaseline.value) as Upstream
    const { pending_credential_id: _oldPending, ...oldFields } = baseline
    const { pending_credential_id: _newPending, ...newFields } = current
    return JSON.stringify(oldFields) !== JSON.stringify(newFields)
  }
  return true
})
const targetMissing = computed(
  () => !!selectedID.value && !!selectedSnapshot.value && !actualSelected.value,
)
const blocked = computed(() => !ready.value || targetChanged.value || targetMissing.value)
function selectUpstream(row: Upstream) {
  selectedSnapshot.value = row
  selectedID.value = row.id
  operationBaseline.value = ''
}
function allUpstreams() {
  selectedID.value = ''
  selectedSnapshot.value = undefined
  operationBaseline.value = ''
}
function openDialog(
  next: 'publish' | 'rollback' | 'credentials' | 'auth-profiles' | 'webhook-profiles',
) {
  if (!ready.value || !actualSelected.value) return
  operationBaseline.value = JSON.stringify(actualSelected.value)
  dialog.value = next
}
function toggleSelected(row: Upstream) {
  if (!ready.value || !actualSelected.value) return
  operationBaseline.value = JSON.stringify(actualSelected.value)
  toggle(row.id, row.name, row.enabled)
}
const form = ref<{ id: string; draft: UpstreamInput }>()
const networks = ref('')
const initialForm = ref('')
const formDirty = computed(
  () => !!form.value && JSON.stringify([form.value, networks.value]) !== initialForm.value,
)
const credentialDialog = ref<{
  canLeave: () => boolean
  expectedPendingId: () => string | undefined
}>()
type ProfileEditor = { canLeave: () => boolean; hasWork: () => boolean; isBusy: () => boolean }
const authProfileDialog = ref<ProfileEditor>()
const webhookProfileDialog = ref<ProfileEditor>()
function canLeave() {
  return (
    !saving.value &&
    (!formDirty.value || window.confirm(t('draftGuard.upstream'))) &&
    (credentialDialog.value?.canLeave() ?? true) &&
    (authProfileDialog.value?.canLeave() ?? true) &&
    (webhookProfileDialog.value?.canLeave() ?? true)
  )
}
defineExpose({ canLeave })
function closeForm() {
  if (canLeave()) {
    form.value = undefined
    operationBaseline.value = ''
  }
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (
    formDirty.value ||
    saving.value ||
    authProfileDialog.value?.hasWork() ||
    authProfileDialog.value?.isBusy() ||
    webhookProfileDialog.value?.hasWork() ||
    webhookProfileDialog.value?.isBusy()
  ) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onUnmounted(() => window.removeEventListener('beforeunload', beforeUnload))
const profiles = ref<AuthProfile[]>([])
async function loadProfiles(id: string) {
  profiles.value = await admin.list<AuthProfile>('upstreams/' + id + '/auth-profiles')
}
const registrationKey = ref<UpstreamCredential>()
const registrationUnknown = ref<{ name: string; identifier?: string; signing: boolean }>()
const registration = ref<{
  id: string
  name: string
  identifier: string
  has_active_credential: boolean
  pending_credential_id: string
}>()
const signingUpstream = computed(() => selected.value ?? registration.value)
const dialog = ref<
  'publish' | 'rollback' | 'credentials' | 'probe' | 'auth-profiles' | 'webhook-profiles'
>()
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
  if (!ready.value || (row && !actualSelected.value)) return
  operationBaseline.value = row ? JSON.stringify(row) : ''
  actionError.value = ''
  profiles.value = []
  if (row) void run(() => loadProfiles(row.id))
  networks.value = row?.allow_cidrs?.join('\n') ?? ''
  form.value = {
    id: row?.id ?? '',
    draft: {
      identifier: row?.identifier,
      authentication: row
        ? JSON.parse(JSON.stringify(row.authentication))
        : { type: 'signed_identity' },
      caller_identity: row
        ? JSON.parse(JSON.stringify(row.caller_identity))
        : { type: 'signed_jwt' },
      client_tls: row?.client_tls ? JSON.parse(JSON.stringify(row.client_tls)) : undefined,
      governance: row?.governance ? JSON.parse(JSON.stringify(row.governance)) : undefined,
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
  initialForm.value = JSON.stringify([form.value, networks.value])
}

function save() {
  const entry = form.value
  if (!entry || blocked.value) return
  const draft = { ...entry.draft, allow_cidrs: networks.value.split(/[\s,]+/).filter(Boolean) }
  const signing = draft.caller_identity.type === 'signed_jwt'
  const path = entry.id ? 'upstreams/' + entry.id : 'upstreams'
  return run(async () => {
    if (entry.id) {
      await admin.send(path, 'PUT', draft)
    } else {
      let registered: UpstreamRegistration
      try {
        registered = await admin.send<UpstreamRegistration>(path, 'POST', draft)
      } catch (err) {
        if (err instanceof APIError && err.status < 500) throw err
        registrationUnknown.value = { name: draft.name, identifier: draft.identifier, signing }
        await refresh()
        return
      }
      selectedID.value = registered.id
      registrationKey.value = registered.credential
      if (registered.credential)
        registration.value = {
          id: registered.id,
          name: draft.name,
          identifier: registered.identifier,
          has_active_credential: false,
          pending_credential_id: registered.credential.id,
        }
      if (registered.credential) dialog.value = 'credentials'
    }
    form.value = undefined
    operationBaseline.value = ''
    await refresh()
    Message.success(entry.id ? t('upstreams.draftSaved') : t('upstreams.upstreamRegistered'))
  })
}

function closeCredentials() {
  registrationKey.value = undefined
  registration.value = undefined
  dialog.value = undefined
  operationBaseline.value = ''
}
async function refreshCredentials(change?: { action: 'activate' | 'discard'; id: string }) {
  const baselineText = operationBaseline.value
  const upstreamID = selectedID.value
  const pendingBeforeRefresh = actualSelected.value?.pending_credential_id
  await refresh()
  const current = actualSelected.value
  if (
    !change ||
    pendingBeforeRefresh !== change.id ||
    status.value !== 'ready' ||
    dialog.value !== 'credentials' ||
    !current ||
    selectedID.value !== upstreamID ||
    operationBaseline.value !== baselineText ||
    !baselineText
  )
    return
  const baseline = JSON.parse(baselineText) as Upstream
  const {
    pending_credential_id: _oldPending,
    active_credential_id: _oldActive,
    has_active_credential: _oldHasActive,
    ...oldFields
  } = baseline
  const {
    pending_credential_id: _newPending,
    active_credential_id: _newActive,
    has_active_credential: _newHasActive,
    ...newFields
  } = current
  if (JSON.stringify(oldFields) !== JSON.stringify(newFields) || current.pending_credential_id)
    return
  const expected =
    change.action === 'activate'
      ? current.active_credential_id === change.id && current.has_active_credential
      : current.active_credential_id === baseline.active_credential_id &&
        current.has_active_credential === baseline.has_active_credential
  if (expected) operationBaseline.value = JSON.stringify(current)
}
function closeDialog() {
  dialog.value = undefined
  operationBaseline.value = ''
}
function finishStatus() {
  operationBaseline.value = ''
  statusSaved()
}
function closeStatus() {
  pendingStatus.value = undefined
  operationBaseline.value = ''
}

function retryRegistrationRefresh() {
  return run(refresh)
}

function reload() {
  if (!canLeave()) return
  return Promise.all([refresh(), runtime.refresh()])
}

function test(row: Upstream) {
  if (!ready.value || !actualSelected.value) return
  dialog.value = 'probe'
  result.value = undefined
  return run(async () => {
    result.value = await admin.send<ProbeResult>('upstreams/' + row.id + '/test', 'POST', {})
  })
}

const probeMessages = computed<Record<string, string>>(() => ({
  ok: t('upstreams.connectionSucceeded'),
  egress_denied: t('upstreams.destinationDeniedByTheGatewayNetworkPolicy'),
  dns_failed: t('upstreams.theGatewayCouldNotResolveTheHostname'),
  timeout: t('upstreams.theHealthCheckTimedOut'),
  connection_failed: t('upstreams.theGatewayCouldNotConnect'),
  tls_failed: t('upstreams.tlsVerificationFailed'),
  unexpected_status: t('upstreams.theHealthCheckReturnedAnUnexpectedHttpStatus'),
}))

function releaseSaved() {
  closeDialog()
  void reload()
}
</script>

<template>
  <PageView
    :layout="selected ? 'editor' : 'list'"
    :title="props.heading.title"
    :description="props.heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="selected || status === 'initial-error' ? reload : undefined"
  >
    <template
      v-if="selected"
      #actions
    >
      <Button
        v-if="selected"
        @click="allUpstreams"
        >{{ t('upstreams.allUpstreams') }}</Button
      >
    </template>
    <section class="panel padded">
      <div class="action-row">
        <h2>{{ t('upstreams.gatewayConfiguration') }}</h2>
        <Badge
          v-if="runtime.data.value?.error"
          status="danger"
          :text="t('upstreams.loadFailed')"
        />
        <Badge
          v-else-if="
            runtime.data.value?.desired_generation &&
            runtime.data.value.generation !== runtime.data.value.desired_generation
          "
          status="processing"
          :text="t('upstreams.applyingRelease')"
        />
      </div>
      <Alert
        v-if="runtime.error.value"
        type="error"
        >{{ runtime.error.value }}</Alert
      >
      <p
        v-else-if="!runtime.data.value && runtime.busy.value"
        role="status"
      >
        {{ t('settings.checkingGateway') }}
      </p>
      <template v-else-if="runtime.data.value">
        <details>
          <summary>
            {{
              runtime.data.value.release_id
                ? t('apiUx.loadedRelease') + ' #' + runtime.data.value.release_id
                : t('apiUx.noReleaseLoaded')
            }}
          </summary>
          <p>
            {{ t('upstreams.instance') }} <code>{{ runtime.data.value.instance_id }}</code>
            <template v-if="runtime.data.value.release_id">
              · {{ t('apiUx.loadedRelease') }} #{{ runtime.data.value.release_id }} ·
              {{ t('upstreams.generation') }} {{ runtime.data.value.generation }} ·
              {{ t('apiUx.format') }} {{ runtime.data.value.schema_version }}
            </template>
            <template v-else> · {{ t('apiUx.noReleaseLoaded') }}</template>
          </p>
        </details>
        <p
          v-if="runtime.data.value.error"
          role="alert"
        >
          {{ t('upstreams.generation') }} {{ runtime.data.value.attempted_generation }}:
          {{ runtime.data.value.error }}
        </p>
      </template>
    </section>

    <template v-if="selected">
      <Alert
        v-if="targetChanged || targetMissing"
        type="warning"
        role="status"
        >{{ t('pageView.recordChanged') }}</Alert
      >
      <section class="panel upstream-summary">
        <div class="panel-title">
          <div>
            <div class="action-row">
              <h2>{{ selected.name }}</h2>
              <Badge
                :status="selected.enabled ? 'success' : 'normal'"
                :text="selected.enabled ? t('common.enabled') : t('common.disabled')"
              />
              <Badge
                :status="selected.published ? 'success' : 'normal'"
                :text="
                  selected.published ? t('upstreamChanges.published') : t('upstreams.draftOnly')
                "
              />
            </div>
            <p v-if="selected.caller_identity.type === 'signed_jwt'">
              {{ t('upstreamChanges.jwtAudience') }} <code>{{ selected.identifier }}</code>
            </p>
            <p v-if="selected.description">{{ selected.description }}</p>
          </div>
          <div class="action-row">
            <Button
              v-if="access.can('upstreams:write', 'upstream', selected.id)"
              :disabled="blocked"
              @click="openForm(selected)"
              >{{ t('upstreams.editDraft') }}</Button
            >
            <Button
              v-if="access.can('upstreams:test', 'upstream', selected.id)"
              :disabled="blocked"
              @click="test(selected)"
              >{{ t('upstreams.testConnection') }}</Button
            >
            <Button
              v-if="access.can('upstreams:publish', 'upstream', selected.id)"
              type="primary"
              :disabled="blocked"
              @click="openDialog('publish')"
              >{{ t('upstreams.previewRelease') }}</Button
            >
          </div>
        </div>
        <div class="upstream-detail">
          <div>
            <h3>{{ t('upstreams.draftAddress') }}</h3>
            <code>{{ endpoint(selected) }}</code>
          </div>
          <div>
            <h3>{{ t('upstreams.publishedAddress') }}</h3>
            <code>{{ selected.published_config ? endpoint(selected.published_config) : '-' }}</code>
          </div>
          <div v-if="selected.caller_identity.type === 'signed_jwt'">
            <h3>{{ t('upstreams.signingKey') }}</h3>
            <Badge
              :status="selected.has_active_credential ? 'success' : 'warning'"
              :text="
                selected.has_active_credential
                  ? t('upstreams.activeKey')
                  : t('upstreams.noActiveKey')
              "
            />
          </div>
        </div>
        <div class="upstream-detail-actions action-row">
          <Button
            v-if="access.can('credentials:rotate', 'upstream', selected.id)"
            :disabled="blocked"
            @click="openDialog('auth-profiles')"
            >{{ t('backendAuth.profiles') }}</Button
          >
          <Button
            v-if="access.can('upstreams:read', 'upstream', selected.id)"
            :disabled="blocked"
            @click="openDialog('webhook-profiles')"
            >{{ t('workspace.webhook.profiles') }}</Button
          >
          <Button
            v-if="
              selected.caller_identity.type === 'signed_jwt' &&
              access.can('credentials:rotate', 'upstream', selected.id)
            "
            :disabled="blocked"
            @click="openDialog('credentials')"
            >{{ t('upstreamCredentials.signingCredentials') }}</Button
          >
          <Button
            v-if="access.can('upstreams:rollback', 'upstream', selected.id)"
            :disabled="!selected.published || blocked"
            @click="openDialog('rollback')"
            >{{ t('upstreamRelease.rollBackUpstream') }}</Button
          >
          <Button
            v-if="access.can('upstreams:write', 'upstream', selected.id)"
            :status="selected.enabled ? 'danger' : 'normal'"
            :disabled="blocked"
            @click="toggleSelected(selected)"
          >
            {{ selected.enabled ? t('upstreams.disableUpstream') : t('upstreams.enableUpstream') }}
          </Button>
          <a href="#audit">{{ t('console.auditLog') }}</a>
        </div>
      </section>
      <section class="panel">
        <div class="panel-title">
          <h2>{{ t('upstreams.draftChanges') }}</h2>
        </div>
        <div class="upstream-content">
          <UpstreamChanges
            :current="selected.published_config"
            :next="selected"
            next-label="Draft"
          />
        </div>
      </section>
      <section class="panel">
        <div class="panel-title">
          <h2>{{ t('upstreams.referencedApis') }}</h2>
          <a href="#apis">{{ t('overview.manageApis') }}</a>
        </div>
        <div
          v-if="selected.referenced_apis?.length"
          class="table-wrap"
        >
          <DataTable
            :rows="selected.referenced_apis"
            :columns="['API', t('upstreams.references')]"
          >
            <template #default="{ row, column }">
              <span v-if="column === 0">{{ row.name }}</span>
              <div
                v-else
                class="action-row"
              >
                <Badge
                  v-if="row.draft"
                  status="warning"
                  :text="t('upstreamRelease.draft')"
                />
                <Badge
                  v-if="row.published"
                  status="processing"
                  :text="t('upstreamChanges.published')"
                />
              </div>
            </template>
          </DataTable>
        </div>
        <EmptyState v-else />
      </section>
    </template>

    <section
      v-else
      class="panel list-surface"
    >
      <SearchForm
        :reload="reload"
        :reload-busy="busy"
        @search="applySearch"
      >
        <template #query>
          <Input
            v-model="draftSearch"
            :placeholder="t('common.filterList')"
            :input-attrs="{ 'aria-label': t('common.filterList') }"
            allow-clear
          />
        </template>
        <template
          v-if="access.isAdmin()"
          #tools
        >
          <Button
            type="primary"
            :disabled="blocked"
            @click="openForm()"
            >{{ t('overview.registerUpstream') }}</Button
          >
        </template>
      </SearchForm>
      <div class="table-wrap">
        <DataTable
          :action-column-width="120"
          :column-widths="[undefined, undefined, 220]"
          v-if="filtered.length"
          v-model:page="listPage"
          v-model:page-size="listPageSize"
          :rows="filtered"
          :columns="[
            t('routeForm.upstream'),
            t('upstreams.draftAddress'),
            t('common.status'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><span>{{ row.name }}</span></template
            >
            <code v-if="column === 1">{{ endpoint(row) }}</code>
            <div
              v-if="column === 2"
              class="action-row"
            >
              <Badge
                :status="row.published ? 'success' : 'normal'"
                :text="row.published ? t('upstreamChanges.published') : t('upstreams.draftOnly')"
              />
              <Badge
                v-if="!row.enabled"
                status="danger"
                :text="t('common.disabled')"
              />
            </div>
            <Button
              v-if="column === 3"
              type="text"
              :disabled="blocked"
              :aria-label="
                t('rowActions.resource', {
                  action: t('upstreams.manage'),
                  name: row.name,
                  id: row.identifier,
                })
              "
              @click="selectUpstream(row)"
              >{{ t('upstreams.manage') }}</Button
            >
          </template>
        </DataTable>
        <EmptyState v-else>
          <Button
            v-if="!search && access.isAdmin()"
            type="primary"
            :disabled="blocked"
            @click="openForm()"
            >{{ t('overview.registerUpstream') }}</Button
          >
          <Button
            v-else-if="search"
            @click="clearSearch"
            >{{ t('apiUx.clearFilters') }}</Button
          >
        </EmptyState>
      </div>
    </section>

    <template #dialogs>
      <Modal
        v-if="registrationUnknown"
        :visible="!restricted"
        :title="t('upstreamRegistrationRecovery.title')"
        :busy="saving"
        @close="registrationUnknown = undefined"
      >
        <p>
          <strong>{{ registrationUnknown.name }}</strong
          ><template v-if="registrationUnknown.identifier">
            · <code>{{ registrationUnknown.identifier }}</code></template
          >
        </p>
        <p>
          {{
            t(
              registrationUnknown.signing
                ? 'upstreamRegistrationRecovery.signing'
                : 'upstreamRegistrationRecovery.general',
            )
          }}
        </p>
        <Alert
          v-if="error"
          type="error"
          role="alert"
        >
          {{ t('webhookRecovery.refreshFailed') }} {{ uiMessage(error) }}
          <Button
            :disabled="saving"
            @click="retryRegistrationRefresh"
            >{{ t('oneTimeRecovery.retryRefresh') }}</Button
          >
        </Alert>
      </Modal>
      <WorkspaceDrawer
        v-if="form"
        :visible="!restricted"
        :title="form.id ? t('upstreams.editUpstreamDraft') : t('overview.registerUpstream')"
        :width="'min(760px, 100vw)'"
        :busy="saving"
        @cancel="closeForm"
      >
        <PageRefreshNotice :disabled="saving" />
        <Form
          id="upstream-editor-form"
          :model="{}"
          layout="vertical"
          class="dialog-form"
          @submit="save"
        >
          <Alert
            v-if="blocked"
            type="warning"
            role="status"
            >{{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}</Alert
          >
          <UpstreamForm
            v-model:networks="networks"
            :draft="form.draft"
            :editing="Boolean(form.id)"
            :profiles="profiles"
          />
          <Alert
            v-if="actionError"
            type="error"
            role="alert"
            >{{ actionError }}</Alert
          >
        </Form>

        <template #actions
          ><Button
            type="primary"
            html-type="submit"
            form="upstream-editor-form"
            :disabled="blocked"
            :loading="saving"
            >{{ form?.id ? t('apIs.saveDraft') : t('upstreams.register') }}</Button
          ></template
        >
      </WorkspaceDrawer>
      <Modal
        v-if="dialog === 'probe'"
        :visible="!restricted"
        :title="t('upstreams.connectionTest')"
        :busy="saving"
        :error="actionError"
        @close="closeDialog"
      >
        <p class="muted">{{ t('upstreams.theGatewayTestsTheDraftAddressOrConfigured') }}</p>
        <p
          v-if="saving"
          role="status"
        >
          {{ t('upstreams.testingConnection') }}
        </p>
        <template v-else-if="result">
          <strong role="status">{{
            probeMessages[result.code] || t('upstreams.connectionTestFailed')
          }}</strong>
          <p>
            {{ result.latency_ms }} ms<span v-if="result.status"> · HTTP {{ result.status }}</span>
          </p>
        </template>
      </Modal>
      <UpstreamRelease
        v-if="selected && (dialog === 'publish' || dialog === 'rollback')"
        :upstream="selected"
        :rollback="dialog === 'rollback'"
        :blocked="blocked"
        :restricted="restricted"
        @close="closeDialog"
        @released="releaseSaved"
      />
      <AuthProfiles
        v-if="selected && dialog === 'auth-profiles'"
        ref="authProfileDialog"
        :upstream-id="selected.id"
        :blocked="blocked"
        :restricted="restricted"
        @close="closeDialog"
      />
      <InboundWebhookProfiles
        v-if="selected && dialog === 'webhook-profiles'"
        ref="webhookProfileDialog"
        :upstream-id="selected.id"
        :blocked="blocked"
        :restricted="restricted"
        :can-write="access.can('upstreams:write', 'upstream', selected.id)"
        :can-rotate="access.can('credentials:rotate', 'upstream', selected.id)"
        @close="closeDialog"
      />
      <UpstreamCredentials
        v-if="signingUpstream && dialog === 'credentials'"
        ref="credentialDialog"
        :upstream="signingUpstream"
        :blocked="blocked"
        :restricted="restricted"
        :initial-key="registrationKey"
        @close="closeCredentials"
        @hide-key="registrationKey = undefined"
        @changed="refreshCredentials"
      />
      <EnableDialog
        v-if="pendingStatus"
        entity="upstreams"
        :item="pendingStatus"
        :blocked="blocked"
        :visible="!restricted"
        :changed="ready && targetChanged"
        @close="closeStatus"
        @saved="finishStatus"
      />
    </template>
  </PageView>
</template>

<style scoped>
.upstream-summary .panel-title > div {
  min-width: 0;
  max-width: 100%;
}
.upstream-summary .panel-title h2,
.upstream-summary .panel-title p {
  min-width: 0;
  max-width: 100%;
  overflow-wrap: anywhere;
}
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
