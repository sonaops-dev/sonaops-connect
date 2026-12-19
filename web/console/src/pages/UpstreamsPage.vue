<script setup lang="ts">
import DependencyExplorer from '../DependencyExplorer.vue'
import StatusText from '../../../shared/src/StatusText.vue'
import { provideLimitValidation } from '../../../shared/src/limitValidation'
import { confirmDiscard } from '../../../shared/src/decision'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { watch } from 'vue'
import {
  Alert,
  Button,
  Doption,
  Dropdown,
  Form,
  Input,
  Message,
  Tooltip,
  TabPane,
  Tabs,
} from '@arco-design/web-vue'
import { APIError, timestamp, uiMessage } from '../../../shared/src/api'
import DataTable from '../../../shared/src/DataTable.vue'
import CopyButton from '../../../shared/src/CopyButton.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { captureWorkspacePosition, useListPosition } from '../../../shared/src/workspaceScroll'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import EnableDialog from '../EnableDialog.vue'
import { milliseconds } from '../upstreamComparison'
import UpstreamChanges from '../UpstreamChanges.vue'
import UpstreamCredentials from '../UpstreamCredentials.vue'
import UpstreamForm from '../UpstreamForm.vue'
import AuthProfiles from '../AuthProfiles.vue'
import InboundWebhookProfiles from '../InboundWebhookProfiles.vue'
import UpstreamApply from '../UpstreamApply.vue'
import UpstreamAPIReferences from '../UpstreamAPIReferences.vue'
import UpstreamHistory from '../UpstreamHistory.vue'
import UpstreamDeployment from '../UpstreamDeployment.vue'
import UpstreamProbeResult from '../UpstreamProbeResult.vue'
import { useEnable } from '../useEnable'
import { admin } from '../consoleAPI'
import { deploymentLabels } from '../deploymentPresentation'
import {
  callerIdentityOptions,
  upstreamAddress,
  nodeAddress,
  newNode,
  upstreamAuthOptions,
} from '../upstreamPresentation'
import type {
  Upstream,
  UpstreamCredential,
  UpstreamInput,
  UpstreamRegistration,
  UpstreamProbe,
  AuthProfile,
} from '../consoleAPI'

const access = useConsoleAccess()
const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
const emit = defineEmits<{
  navigate: [name: string, params?: URLSearchParams, replace?: boolean]
}>()
function showResource(id: string, tab = 'overview', replace = false) {
  const params = new URLSearchParams()
  if (id) params.set('id', id)
  if (id && tab !== 'overview') params.set('tab', tab)
  emit('navigate', 'upstreams', params, replace)
}
const {
  data: upstreams,
  busy,
  error,
  status,
  refresh,
  refreshInBackground,
} = usePageData(() => admin.list<Upstream>('upstreams'), [])
providePageVisibility(status, refresh)
const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
const filtered = computed(() =>
  upstreams.value.filter((row) =>
    matches([row.name, row.identifier, upstreamAddress(row.published_config ?? row)]),
  ),
)
const selectedID = ref('')
const detailTab = ref<string | number>('overview')
const selectedSnapshot = ref<Upstream>()
const actualSelected = computed(() => upstreams.value.find((row) => row.id === selectedID.value))
const selected = computed(
  () =>
    actualSelected.value ??
    (selectedSnapshot.value?.id === selectedID.value ? selectedSnapshot.value : undefined),
)
const shownConfig = computed(() => selected.value?.published_config ?? selected.value)
const shownAddress = computed(() => (shownConfig.value ? upstreamAddress(shownConfig.value) : ''))
const connectionTimeout = computed(() => {
  const timeout = shownConfig.value?.governance?.timeout_ms
  if (!timeout) return t('upstreamChanges.notConfigured')
  return milliseconds(timeout)
})
const shownAuthentication = computed(
  () =>
    upstreamAuthOptions().find((option) => option.value === shownConfig.value?.authentication.type)
      ?.label,
)
const shownCallerIdentity = computed(
  () =>
    callerIdentityOptions().find(
      (option) => option.value === shownConfig.value?.caller_identity.type,
    )?.label,
)
function profileName(id: string) {
  return (
    profiles.value.find((profile) => profile.id === id)?.name ??
    t('upstreamChanges.profileUnavailable')
  )
}
const listPage = ref(1)
const listPageSize = ref(10)
watch(search, () => {
  listPage.value = 1
})
const ready = computed(() => status.value === 'ready')
const restricted = computed(() => !['ready', 'refreshing', 'stale'].includes(status.value))
function upstreamBaseline({ deployment: _deployment, ...upstream }: Upstream) {
  return upstream
}
const operationBaseline = ref('')
const targetChanged = computed(() => {
  if (!operationBaseline.value) return false
  const current = actualSelected.value
  if (!current) return true
  if (JSON.stringify(upstreamBaseline(current)) === operationBaseline.value) return false
  const issuedId = credentialDialog.value?.expectedPendingId()
  if (dialog.value === 'credentials' && issuedId && current.pending_credential_id === issuedId) {
    const baseline = JSON.parse(operationBaseline.value) as Upstream
    const { pending_credential_id: _oldPending, ...oldFields } = baseline
    const { pending_credential_id: _newPending, ...newFields } = upstreamBaseline(current)
    return JSON.stringify(oldFields) !== JSON.stringify(newFields)
  }
  return true
})
const targetMissing = computed(
  () => !!selectedID.value && !!selectedSnapshot.value && !actualSelected.value,
)
const blocked = computed(() => !ready.value || targetChanged.value || targetMissing.value)
async function allUpstreams() {
  if (!(await canLeave())) return
  showResource('')
  selectedSnapshot.value = undefined
  operationBaseline.value = ''
}
function openDialog(next: 'apply' | 'credentials' | 'auth-profiles' | 'webhook-profiles') {
  if (!ready.value || !actualSelected.value) return
  if (next === 'apply' && !actualSelected.value.can_apply) return
  operationBaseline.value = JSON.stringify(upstreamBaseline(actualSelected.value))
  if (next === 'apply') captureDetail()
  dialog.value = next
}
async function openAudit() {
  if (selectedID.value)
    emit('navigate', 'audit', new URLSearchParams({ upstream_id: selectedID.value }))
}
function toggleSelected(row: Upstream) {
  if (!ready.value || !actualSelected.value) return
  operationBaseline.value = JSON.stringify(upstreamBaseline(actualSelected.value))
  toggle(row.id, row.name, row.enabled)
}
const form = ref<{ id: string; draft: UpstreamInput }>()
const applyDialog = ref<InstanceType<typeof UpstreamApply>>()
const historyPanel = ref<InstanceType<typeof UpstreamHistory>>()
const networks = ref('')
const initialForm = ref('')
const editorRoot = ref<HTMLElement>()
const invalidQuantity = provideLimitValidation()
function serializedDraft() {
  if (!form.value) return ''
  const { governance, authentication, ...rest } = form.value.draft
  const limits = Object.entries(governance ?? {})
    .filter(([, value]) => !!value)
    .sort(([a], [b]) => a.localeCompare(b))
  return JSON.stringify({
    ...rest,
    identifier: rest.identifier || undefined,
    allow_cidrs: networks.value
      .split(/[\s,]+/)
      .filter(Boolean)
      .sort(),
    governance: limits,
    authentication: {
      ...authentication,
      scopes: authentication.scopes?.length ? authentication.scopes : undefined,
      token_allow_cidrs: authentication.token_allow_cidrs?.length
        ? authentication.token_allow_cidrs
        : undefined,
    },
  })
}
const formDirty = computed(
  () => !!form.value && (invalidQuantity.value || serializedDraft() !== initialForm.value),
)
function focusInvalid() {
  void nextTick(() => {
    const control = editorRoot.value?.querySelector<HTMLElement>(
      '.arco-form-item-status-error input, .arco-form-item-status-error textarea, .arco-form-item-status-error [role="combobox"], input:invalid',
    )
    control?.scrollIntoView({ block: 'center' })
    control?.focus({ preventScroll: true })
  })
}
let editorOrigin: ReturnType<typeof captureWorkspacePosition> | undefined
function captureDetail() {
  editorOrigin = captureWorkspacePosition()
  editorOrigin.reset()
}
function endEditing() {
  form.value = undefined
  operationBaseline.value = ''
  restoreDetail()
}
function restoreDetail() {
  editorOrigin?.restore()
  editorOrigin = undefined
}

const credentialDialog = ref<{
  canLeave: () => Promise<boolean>
  expectedPendingId: () => string | undefined
}>()
type ProfileEditor = {
  canLeave: () => Promise<boolean>
  hasWork: () => boolean
  isBusy: () => boolean
}
const authProfileDialog = ref<ProfileEditor>()
const webhookProfileDialog = ref<ProfileEditor>()
async function canLeave() {
  return (
    !applyDialog.value?.isBusy() &&
    !historyPanel.value?.isBusy() &&
    (!applyDialog.value?.hasWork() || (await confirmDiscard(t('upstreams.discardApplyReview')))) &&
    !saving.value &&
    (!formDirty.value || (await confirmDiscard(t('draftGuard.upstream')))) &&
    ((await credentialDialog.value?.canLeave()) ?? true) &&
    ((await authProfileDialog.value?.canLeave()) ?? true) &&
    ((await webhookProfileDialog.value?.canLeave()) ?? true)
  )
}
defineExpose({ canLeave })
async function closeForm() {
  if (await canLeave()) endEditing()
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (
    formDirty.value ||
    saving.value ||
    applyDialog.value?.hasWork() ||
    applyDialog.value?.isBusy() ||
    historyPanel.value?.isBusy() ||
    authProfileDialog.value?.hasWork() ||
    authProfileDialog.value?.isBusy() ||
    webhookProfileDialog.value?.hasWork() ||
    webhookProfileDialog.value?.isBusy()
  ) {
    event.preventDefault()
    event.returnValue = ''
  }
}
let polling: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  window.addEventListener('beforeunload', beforeUnload)
  polling = setInterval(() => {
    if (!selectedID.value && !form.value && document.visibilityState === 'visible')
      void refreshInBackground()
  }, 5000)
})
onUnmounted(() => {
  window.removeEventListener('beforeunload', beforeUnload)
  clearInterval(polling)
})
const profiles = ref<AuthProfile[]>([])
async function loadProfiles(id: string) {
  if (!access.can('upstreams:read', 'upstream', id)) return
  const next = await admin.list<AuthProfile>('upstreams/' + id + '/auth-profiles')
  if (selectedID.value === id) profiles.value = next
}
watch(selectedID, (id) => {
  profiles.value = []
  if (id) void loadProfiles(id).catch(() => undefined)
})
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
const dialog = ref<'apply' | 'credentials' | 'probe' | 'auth-profiles' | 'webhook-profiles'>()
const result = ref<UpstreamProbe>()
const testedAt = ref('')

const { busy: saving, error: actionError, run } = useAction()
watch(
  () => props.params,
  (params) => {
    const id = params.get('id') || ''
    const tab = params.get('tab')
    if (selectedID.value !== id) {
      selectedSnapshot.value = upstreams.value.find((u) => u.id === id)
      selectedID.value = id
      result.value = undefined
    }
    if (!saving.value) {
      form.value = undefined
      dialog.value = undefined
      operationBaseline.value = ''
    }
    detailTab.value = tab && ['auth', 'history', 'apis'].includes(tab) ? tab : 'overview'
  },
  { immediate: true },
)
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)

function openForm(row?: Upstream) {
  if (!ready.value || (row && !actualSelected.value)) return
  operationBaseline.value = row ? JSON.stringify(upstreamBaseline(row)) : ''
  actionError.value = ''
  if (row)
    void loadProfiles(row.id).catch(() => {
      if (selectedID.value === row.id) profiles.value = []
    })
  if (row && !form.value) captureDetail()
  networks.value = row?.allow_cidrs?.join('\n') ?? ''
  form.value = {
    id: row?.id ?? '',
    draft: {
      identifier: row?.identifier,
      generation: row?.draft_generation,
      authentication: row
        ? JSON.parse(JSON.stringify(row.authentication))
        : { type: 'signed_identity' },
      caller_identity: row
        ? JSON.parse(JSON.stringify(row.caller_identity))
        : { type: 'signed_jwt' },
      client_tls: row?.client_tls ? JSON.parse(JSON.stringify(row.client_tls)) : undefined,
      governance: row?.governance ? JSON.parse(JSON.stringify(row.governance)) : undefined,
      name: row?.name ?? '',
      scheme: row?.scheme ?? 'https',
      nodes: row ? row.nodes.map((node) => ({ ...node })) : [newNode('https')],
      balance: row?.balance ?? 'weighted_round_robin',
      health_interval_ms: row?.health_interval_ms ?? 10000,
      health_timeout_ms: row?.health_timeout_ms ?? 2000,
      unhealthy_threshold: row?.unhealthy_threshold ?? 3,
      healthy_threshold: row?.healthy_threshold ?? 2,
      description: row?.description ?? '',
      allow_cidrs: [],
      health_path: row?.health_path ?? '',
      breaker_failures: row?.breaker_failures ?? 0,
      breaker_cooldown_ms: row?.breaker_cooldown_ms ?? 0,
    },
  }
  initialForm.value = serializedDraft()
  void nextTick(() => {
    const pane = editorRoot.value?.closest<HTMLElement>('.page-view__body')
    if (pane) pane.scrollTop = 0
    editorRoot.value?.querySelector<HTMLInputElement>('input')?.focus({ preventScroll: true })
  })
}

async function useLatestConfiguration() {
  if (!(await canLeave()) || !actualSelected.value || !ready.value) return
  openForm(actualSelected.value)
}

async function save() {
  const entry = form.value
  if (!entry || blocked.value || saving.value || (entry.id && !formDirty.value)) return
  if (invalidQuantity.value) {
    editorRoot.value?.querySelector('input:invalid')?.dispatchEvent(new Event('reveal-field'))
    return focusInvalid()
  }
  const draft = { ...entry.draft, allow_cidrs: networks.value.split(/[\s,]+/).filter(Boolean) }
  const signing = draft.caller_identity.type === 'signed_jwt'
  const path = entry.id ? 'upstreams/' + entry.id : 'upstreams'
  return run(async () => {
    if (entry.id) {
      try {
        await admin.send(path, 'PUT', draft)
      } catch (error) {
        if (error instanceof APIError && error.status === 409) {
          await refresh()
          if (targetChanged.value) return
        }
        throw error
      }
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
      showResource(registered.id)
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
    if (entry.id) {
      showResource(entry.id, 'overview', true)
      editorOrigin = undefined
    }
    endEditing()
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
  } = upstreamBaseline(current)
  if (JSON.stringify(oldFields) !== JSON.stringify(newFields) || current.pending_credential_id)
    return
  const expected =
    change.action === 'activate'
      ? current.active_credential_id === change.id && current.has_active_credential
      : current.active_credential_id === baseline.active_credential_id &&
        current.has_active_credential === baseline.has_active_credential
  if (expected) operationBaseline.value = JSON.stringify(upstreamBaseline(current))
}
async function closeDialog() {
  const applying = dialog.value === 'apply'
  if (applying && !(await canLeave())) return
  if (dialog.value === 'auth-profiles' && selectedID.value)
    void loadProfiles(selectedID.value).catch(() => undefined)
  dialog.value = undefined
  operationBaseline.value = ''
  if (applying) restoreDetail()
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

async function reload() {
  if (
    saving.value ||
    applyDialog.value?.isBusy() ||
    (!form.value && dialog.value !== 'apply' && !(await canLeave()))
  )
    return
  return refresh()
}

async function test(row: Upstream) {
  if (!ready.value || !actualSelected.value) return
  dialog.value = 'probe'
  result.value = undefined
  return run(async () => {
    result.value = await admin.send<UpstreamProbe>('upstreams/' + row.id + '/test', 'POST', {})
    testedAt.value = new Date().toISOString()
    await refresh()
  })
}

function configurationRestored() {
  showResource(selectedID.value, 'overview', true)
  void refresh()
}

function configurationApplied() {
  dialog.value = undefined
  editorOrigin?.reset()
  editorOrigin = undefined
  operationBaseline.value = ''
  void refresh()
}
useListPosition(() => !!(selected.value || form.value))
</script>

<template>
  <PageView
    :parent="
      !restricted && (selected || form || dialog === 'apply')
        ? {
            title: (form || dialog === 'apply') && selected ? selected.name : heading.title,
            resourceHref: (form || dialog === 'apply') && selected ? '#upstreams' : undefined,
            href: (form || dialog === 'apply') && selected ? '#upstreams?' + params : '#upstreams',
            back: form ? closeForm : dialog === 'apply' ? closeDialog : allUpstreams,
          }
        : undefined
    "
    :class="{ 'upstream-editor': form || dialog === 'apply' }"
    :layout="selected || form ? 'editor' : 'list'"
    :title="
      restricted
        ? props.heading.title
        : form
          ? form.id
            ? t('upstreams.editConfiguration')
            : t('overview.registerUpstream')
          : dialog === 'apply'
            ? t('upstreams.reviewTitle')
            : (selected?.name ?? props.heading.title)
    "
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :error="form ? actionError : undefined"
    :reload="
      (!form && dialog !== 'apply') || status === 'stale' || status === 'initial-error'
        ? reload
        : undefined
    "
    :reload-disabled="saving"
  >
    <template
      v-if="(selected || form) && dialog !== 'apply'"
      #after-title
    >
      <StatusText
        v-if="form && formDirty"
        status="warning"
        :text="t('workspace.dirty')"
      />
      <div
        v-if="selected && !form"
        class="action-row"
      >
        <StatusText
          :status="selected.enabled ? 'success' : 'danger'"
          :text="t(selected.enabled ? 'common.enabled' : 'common.disabled')"
        />
        <StatusText
          v-if="!selected.published"
          status="normal"
          :text="t('upstreams.notPublished')"
        />
        <StatusText
          v-if="selected.pending_changes"
          status="warning"
          :text="t('upstreams.pendingChanges')"
        />
      </div>
    </template>
    <template
      v-if="dialog !== 'apply'"
      #actions
      ><template v-if="!form && !selected && access.isAdmin()">
        <Button
          type="primary"
          :disabled="blocked"
          @click="openForm()"
          :aria-label="t('overview.registerUpstream')"
          >{{ t('overview.registerUpstream') }}</Button
        >
      </template>
      <template v-if="form">
        <Button
          type="primary"
          html-type="submit"
          form="upstream-editor-form"
          :loading="saving"
          :disabled="blocked || (!!form.id && !formDirty)"
          >{{ form.id ? t('upstreams.savePending') : t('upstreams.register') }}</Button
        >
      </template>
      <template v-else-if="selected">
        <Button
          v-if="access.can('upstreams:test', 'upstream', selected.id)"
          :disabled="blocked"
          @click="test(selected)"
        >
          {{ t('upstreams.testConnection') }}
        </Button>
        <Dropdown
          v-if="access.can('upstreams:write', 'upstream', selected.id) || access.can('audit:read')"
          trigger="click"
          position="br"
        >
          <Button :aria-label="t('upstreams.moreActions')">{{ t('apIs.more') }}</Button>
          <template #content>
            <Doption
              v-if="access.can('upstreams:write', 'upstream', selected.id)"
              :disabled="blocked"
              @click="toggleSelected(selected)"
            >
              {{ t(selected.enabled ? 'upstreams.disableUpstream' : 'upstreams.enableUpstream') }}
            </Doption>
            <Doption
              v-if="access.can('audit:read')"
              @click="openAudit"
            >
              {{ t('console.auditLog') }}
            </Doption>
          </template>
        </Dropdown>
        <Button
          v-if="access.can('upstreams:write', 'upstream', selected.id)"
          :type="
            selected.can_apply && selected.pending_changes && detailTab === 'overview'
              ? 'secondary'
              : 'primary'
          "
          :disabled="blocked"
          :aria-label="t('upstreams.editConfiguration')"
          @click="openForm(selected)"
        >
          {{ t('upstreams.editConfiguration') }}
        </Button>
      </template>
    </template>
    <div
      v-if="form"
      ref="editorRoot"
      class="editor-content"
    >
      <Alert
        v-if="targetChanged || targetMissing"
        type="warning"
        role="status"
      >
        {{ t('pageView.recordChanged') }}
        <template
          v-if="actualSelected"
          #action
        >
          <Button
            :disabled="!ready || saving"
            @click="useLatestConfiguration"
            >{{ t('upstreamForm.useLatest') }}</Button
          >
        </template>
      </Alert>
      <Form
        id="upstream-editor-form"
        :key="form.draft.generation ?? 'new'"
        :model="form.draft"
        :disabled="saving"
        layout="vertical"
        @submit-success="save"
        @submit-failed="focusInvalid"
      >
        <UpstreamForm
          v-model:networks="networks"
          :draft="form.draft"
          :editing="!!form.id"
          :profiles="profiles"
        />
      </Form>
    </div>
    <template v-if="selected && dialog === 'apply'">
      <Alert
        v-if="targetChanged || targetMissing"
        type="warning"
        >{{ t('pageView.recordChanged') }}</Alert
      >
      <UpstreamApply
        ref="applyDialog"
        :upstream="selected"
        :profiles="profiles"
        :blocked="blocked"
        @applied="configurationApplied"
      />
    </template>
    <div
      v-if="selected"
      v-show="!form && dialog !== 'apply'"
    >
      <Alert
        v-if="targetChanged || targetMissing"
        type="warning"
        role="status"
        >{{ t('pageView.recordChanged') }}</Alert
      >
      <p
        v-if="selected.description"
        class="service-status muted"
      >
        {{ selected.description }}
      </p>
      <Tabs
        :active-key="detailTab"
        @change="showResource(selectedID, String($event))"
        lazy-load
        class="upstream-tabs"
      >
        <TabPane
          key="overview"
          :title="t('common.overview')"
        >
          <div class="upstream-tab-content">
            <div
              v-if="shownConfig"
              class="connection-overview"
            >
              <section class="service-card">
                <h2>{{ t('upstreamForm.connection') }}</h2>
                <dl class="service-fields">
                  <div class="endpoint">
                    <dt>
                      {{
                        t(
                          selected.published
                            ? 'upstreams.publishedAddress'
                            : 'upstreamForm.serviceAddress',
                        )
                      }}
                    </dt>
                    <dd
                      v-for="node in shownConfig.nodes"
                      :key="nodeAddress(shownConfig.scheme, node)"
                    >
                      <code>{{ nodeAddress(shownConfig.scheme, node) }}</code>
                      <span
                        >{{ t(`nodes.${node.role}`) }} · {{ t('nodes.weight') }}
                        {{ node.weight }}</span
                      >
                      <CopyButton
                        :value="nodeAddress(shownConfig.scheme, node)"
                        :name="t('upstreamForm.serviceAddress')"
                      />
                    </dd>
                  </div>
                  <div>
                    <dt>{{ t('upstreamForm.upstreamIdentifier') }}</dt>
                    <dd>
                      <code>{{ shownConfig.identifier }}</code
                      ><CopyButton
                        v-if="shownConfig.identifier"
                        :value="shownConfig.identifier"
                        :name="t('upstreamForm.upstreamIdentifier')"
                      />
                    </dd>
                  </div>
                  <div>
                    <dt>{{ t('nodes.balance') }}</dt>
                    <dd>{{ t(`nodes.${shownConfig.balance}`) }}</dd>
                  </div>
                  <div
                    v-for="key in [
                      'health_interval_ms',
                      'health_timeout_ms',
                      'unhealthy_threshold',
                      'healthy_threshold',
                    ] as const"
                    :key="key"
                  >
                    <dt>{{ t(`nodes.${key}`) }}</dt>
                    <dd>{{ shownConfig[key] }}</dd>
                  </div>
                  <div>
                    <dt>{{ t('upstreamChanges.healthCheckPath') }}</dt>
                    <dd>
                      <code v-if="shownConfig.health_path">{{ shownConfig.health_path }}</code>
                      <code v-else>HEAD /</code>
                    </dd>
                  </div>
                  <div>
                    <dt>{{ t('backendAuth.title') }}</dt>
                    <dd>{{ shownAuthentication }}</dd>
                  </div>
                  <div>
                    <dt>{{ t('upstreamChanges.allowedCidrs') }}</dt>
                    <dd>
                      <code v-if="shownConfig.allow_cidrs?.length">{{
                        shownConfig.allow_cidrs.join(', ')
                      }}</code>
                      <span v-else>{{ t('common.unrestricted') }}</span>
                    </dd>
                  </div>
                </dl>
              </section>
              <div class="operations">
                <section
                  v-if="result && testedAt"
                  class="service-card"
                >
                  <h2>{{ t('upstreams.connectionTest') }} · {{ timestamp(testedAt) }}</h2>
                  <UpstreamProbeResult :result="result" />
                  <small>{{ t('upstreams.probeScopeHint') }}</small>
                </section>
                <UpstreamDeployment
                  v-if="selected.published && detailTab === 'overview'"
                  :key="selected.id + ':' + selected.published_config?.revision"
                  class="service-card"
                  :upstream-id="selected.id"
                  :target-address="shownAddress"
                />
                <section class="service-card">
                  <h2>{{ t('workspace.policy') }}</h2>
                  <dl class="policy-fields">
                    <div>
                      <dt>{{ t('governance.upstreamTimeoutCap') }}</dt>
                      <dd>{{ connectionTimeout }}</dd>
                    </div>
                    <div>
                      <dt>{{ t('upstreamForm.circuitBreakerFailures') }}</dt>
                      <dd>
                        {{ shownConfig.breaker_failures || t('upstreamChanges.platformDefault') }}
                      </dd>
                    </div>
                    <div>
                      <dt>{{ t('upstreamForm.circuitBreakerCooldown') }}</dt>
                      <dd>
                        {{
                          shownConfig.breaker_cooldown_ms
                            ? milliseconds(shownConfig.breaker_cooldown_ms)
                            : t('upstreamChanges.platformDefault')
                        }}
                      </dd>
                    </div>
                  </dl>
                </section>
              </div>
            </div>
            <section
              v-if="selected.pending_changes"
              class="panel"
            >
              <div class="panel-title">
                <h2>{{ t('upstreams.pendingChanges') }}</h2>
                <Button
                  v-if="selected.can_apply"
                  type="primary"
                  :disabled="blocked"
                  :aria-label="t('upstreams.previewApply')"
                  @click="openDialog('apply')"
                >
                  {{ t('upstreams.previewApply') }}
                </Button>
              </div>
              <div class="upstream-content">
                <p class="muted change-description">
                  {{
                    t(
                      selected.can_apply
                        ? 'upstreams.preflightHelp'
                        : 'upstreams.applyPermissionRequired',
                    )
                  }}
                </p>
                <UpstreamChanges
                  :current="selected.published_config"
                  :next="selected"
                  :current-label="t('upstreams.targetConfiguration')"
                  :next-label="t('upstreams.proposedConfig')"
                  :profiles="profiles"
                />
              </div>
            </section>
          </div>
        </TabPane>
        <TabPane
          key="apis"
          :title="t('upstreams.referencedApiCount', { count: selected.referenced_apis.length })"
        >
          <DependencyExplorer
            kind="upstream"
            :id="selected.id"
          />
          <UpstreamAPIReferences
            :key="selected.id"
            :upstream-id="selected.id"
            :references="selected.referenced_apis"
            :can-read="access.can('apis:read')"
            :is-admin="access.isAdmin()"
          />
        </TabPane>
        <TabPane
          key="auth"
          :title="t('upstreams.authenticationAndCredentials')"
        >
          <section class="panel">
            <div class="upstream-detail">
              <div>
                <h3>{{ t('backendAuth.title') }}</h3>
                <span>{{ shownAuthentication }}</span>
              </div>
              <div>
                <h3>{{ t('backendAuth.identity') }}</h3>
                <span>{{ shownCallerIdentity }}</span>
              </div>
              <div v-if="shownConfig?.authentication.profile_id">
                <h3>{{ t('backendAuth.profile') }}</h3>
                <span>{{ profileName(shownConfig.authentication.profile_id) }}</span>
              </div>
              <div v-if="shownConfig?.client_tls">
                <h3>{{ t('backendAuth.clientCertificateProfile') }}</h3>
                <span>{{ profileName(shownConfig.client_tls.profile_id) }}</span>
              </div>
              <div
                v-if="
                  selected.caller_identity.type === 'signed_jwt' ||
                  selected.published_config?.caller_identity.type === 'signed_jwt'
                "
              >
                <h3>{{ t('upstreams.signingKey') }}</h3>
                <StatusText
                  :status="selected.has_active_credential ? 'success' : 'warning'"
                  :text="
                    t(
                      selected.has_active_credential
                        ? 'upstreams.activeKey'
                        : 'upstreams.noActiveKey',
                    )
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
                  (selected.caller_identity.type === 'signed_jwt' ||
                    selected.published_config?.caller_identity.type === 'signed_jwt') &&
                  access.can('credentials:rotate', 'upstream', selected.id)
                "
                :disabled="blocked"
                @click="openDialog('credentials')"
                >{{ t('upstreamCredentials.signingCredentials') }}</Button
              >
            </div>
          </section>
        </TabPane>
        <TabPane
          key="history"
          :title="t('upstreams.history')"
        >
          <UpstreamHistory
            :key="selected.id + ':' + selected.published_config?.revision"
            ref="historyPanel"
            :upstream="selected"
            :profiles="profiles"
            :can-restore="
              access.can('upstreams:restore', 'upstream', selected.id) &&
              access.can('upstreams:write', 'upstream', selected.id)
            "
            :blocked="blocked"
            @restored="configurationRestored"
          />
        </TabPane>
      </Tabs>
    </div>

    <section
      v-if="!selected && !form"
      class="panel list-surface"
    >
      <Alert
        v-if="ready && selectedID"
        type="warning"
      >
        {{ t('upstreams.thisUpstreamIsUnavailable') }}
        <a href="#upstreams">{{ heading.title }}</a>
      </Alert>
      <SearchForm @search="applySearch">
        <template #query>
          <Input
            v-model="draftSearch"
            :placeholder="t('common.filterList')"
            :input-attrs="{ 'aria-label': t('common.filterList') }"
            allow-clear
          />
        </template>
      </SearchForm>
      <div class="table-wrap">
        <DataTable
          :column-widths="[undefined, undefined, 220]"
          v-if="filtered.length"
          v-model:page="listPage"
          v-model:page-size="listPageSize"
          :rows="filtered"
          :columns="[t('routeForm.upstream'), t('upstreamForm.serviceAddress'), t('common.status')]"
        >
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><a :href="'#upstreams?id=' + row.id">{{ row.name }}</a></template
            >
            <code v-if="column === 1">{{ upstreamAddress(row.published_config ?? row) }}</code>
            <div
              v-if="column === 2"
              class="action-row"
            >
              <StatusText
                v-if="row.published && row.deployment"
                :status="deploymentLabels[row.deployment.status].status"
                :text="t(deploymentLabels[row.deployment.status].text)"
              />
              <StatusText
                v-else
                status="normal"
                :text="row.published ? t('deployment.submitted') : t('upstreams.notPublished')"
              />
              <StatusText
                v-if="row.published && row.pending_changes"
                status="warning"
                :text="t('upstreams.pendingChanges')"
              />
              <StatusText
                v-if="!row.enabled"
                status="danger"
                :text="t('common.disabled')"
              />
            </div>
          </template>
        </DataTable>
        <EmptyState v-else>
          <Button
            v-if="search"
            @click="clearSearch"
            >{{ t('apiUx.clearFilters') }}</Button
          >
        </EmptyState>
      </div>
    </section>

    <template
      v-if="dialog === 'apply'"
      #footer
    >
      <div class="review-actions">
        <Button
          :disabled="applyDialog?.isBusy()"
          @click="closeDialog"
          >{{ t('common.cancel') }}</Button
        >
        <Button
          v-if="applyDialog?.retryVisible"
          type="primary"
          :loading="applyDialog.refreshing"
          :disabled="blocked || applyDialog.isBusy()"
          @click="applyDialog.refreshPreview()"
          >{{ t('upstreams.refreshPreview') }}</Button
        >
        <Button
          v-else
          type="primary"
          :disabled="!applyDialog?.canSubmit || applyDialog?.isBusy()"
          :loading="applyDialog?.isBusy()"
          @click="applyDialog?.apply()"
          >{{ t('upstreams.confirmApply') }}</Button
        >
      </div>
    </template>
    <template #dialogs>
      <Modal
        v-if="registrationUnknown"
        :visible="!restricted"
        :title="t('upstreamRegistrationRecovery.title')"
        :busy="saving"
        @close="registrationUnknown = undefined"
      >
        <p>
          <span>{{ registrationUnknown.name }}</span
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
      <Modal
        v-if="dialog === 'probe'"
        :visible="!restricted"
        :title="t('upstreams.connectionTest')"
        :busy="saving"
        :error="actionError"
        @close="closeDialog"
      >
        <p class="muted">{{ t('upstreams.connectionTestHelp') }}</p>
        <p
          v-if="saving"
          role="status"
        >
          {{ t('upstreams.testingConnection') }}
        </p>
        <UpstreamProbeResult
          v-else-if="result"
          :result="result"
        />
      </Modal>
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
.review-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  flex-wrap: wrap;
  background: var(--color-bg-2);
  border-top: 1px solid var(--color-border-2);
  padding: 12px 20px;
}
.editor-content {
  display: grid;
  gap: 16px;
  grid-template-columns: minmax(0, 1fr);
  padding-bottom: 16px;
}
.upstream-editor {
  width: min(100%, 1040px);
  margin-inline: auto;
}

.service-status {
  margin: 0 0 12px;
  line-height: 22px;
  overflow-wrap: anywhere;
}
.upstream-tabs {
  container: detail / inline-size;
}
.upstream-tabs :deep(.arco-tabs-nav) {
  background: var(--color-bg-2);
  border-radius: 8px;
  padding-inline: 4px;
}
.upstream-tabs :deep(.arco-tabs-content) {
  padding-block-start: 16px;
}
.upstream-tab-content,
.connection-overview,
.operations {
  display: grid;
  gap: 16px;
  grid-template-columns: minmax(0, 1fr);
  align-content: start;
}
.service-card,
.upstream-tabs :deep(.history-content) {
  padding: 20px;
  background: var(--color-bg-2);
  border-radius: 8px;
  min-width: 0;
}
.upstream-tabs :deep(.panel) {
  border: none;
  border-radius: 8px;
}
.service-card h2 {
  display: flex;
  align-items: center;
  gap: 8px;
}
.service-fields,
.policy-fields {
  margin: 16px 0 0;
  display: grid;
  gap: 16px;
  line-height: 22px;
  overflow-wrap: anywhere;
}
.service-fields {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.service-card dt {
  color: var(--color-text-2);
}
.service-card dd {
  margin: 4px 0 0;
}
.endpoint {
  grid-column: 1/-1;
  border-bottom: 1px solid var(--color-border-2);
  padding-bottom: 12px;
}
.endpoint dd {
  display: flex;
  align-items: center;
  gap: 8px;
}
.endpoint code {
  user-select: all;
}
.policy-fields {
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
}
.policy-fields > div {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px 16px;
}
.policy-fields dd {
  margin: 0;
}
.policy-fields dt {
  flex: 0 1 160px;
}
@container detail (min-width: 900px) {
  .connection-overview {
    grid-template-columns: minmax(0, 3fr) minmax(360px, 2fr);
    align-items: start;
  }
}
@container detail (max-width: 500px) {
  .service-fields {
    grid-template-columns: minmax(0, 1fr);
  }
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
  font-weight: 400;
  margin-bottom: 4px;
}
.upstream-detail code {
  overflow-wrap: anywhere;
}
.change-description {
  margin: 0 0 8px;
}
</style>
