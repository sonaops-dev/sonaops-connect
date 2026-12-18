<script setup lang="ts">
import PageRefreshNotice from '../../../shared/src/PageRefreshNotice.vue'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { watch } from 'vue'
import {
  Alert,
  Badge,
  Button,
  Doption,
  Dropdown,
  Form,
  Input,
  Message,
  TabPane,
  Tabs,
} from '@arco-design/web-vue'
import { APIError, uiMessage } from '../../../shared/src/api'
import { captureWorkspacePosition } from '../../../shared/src/workspaceScroll'
import DataTable from '../../../shared/src/DataTable.vue'
import CopyButton from '../../../shared/src/CopyButton.vue'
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
const props = defineProps<{ heading: PageHeading }>()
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
  return timeout % 1000 ? `${timeout} ms` : `${timeout / 1000} s`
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
function selectUpstream(row: Upstream) {
  selectedSnapshot.value = row
  selectedID.value = row.id
  operationBaseline.value = ''
}
function allUpstreams() {
  if (!canLeave()) return
  selectedID.value = ''
  selectedSnapshot.value = undefined
  operationBaseline.value = ''
}
function openDialog(next: 'apply' | 'credentials' | 'auth-profiles' | 'webhook-profiles') {
  if (!ready.value || !actualSelected.value) return
  if (next === 'apply' && !actualSelected.value.can_apply) return
  operationBaseline.value = JSON.stringify(upstreamBaseline(actualSelected.value))
  dialog.value = next
}
function openAudit() {
  if (canLeave()) location.hash = 'audit'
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
    !applyDialog.value?.isBusy() &&
    !historyPanel.value?.isBusy() &&
    (!applyDialog.value?.hasWork() || window.confirm(t('upstreams.discardApplyReview'))) &&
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
    if (!selectedID.value && document.visibilityState === 'visible') void refreshInBackground()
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
  detailTab.value = 'overview'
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
const { busy: saving, error: actionError, run } = useAction()
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)

function openForm(row?: Upstream) {
  if (!ready.value || (row && !actualSelected.value)) return
  operationBaseline.value = row ? JSON.stringify(upstreamBaseline(row)) : ''
  actionError.value = ''
  if (row) void run(() => loadProfiles(row.id))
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
      address: row ? upstreamAddress(row) : '',
      description: row?.description ?? '',
      allow_cidrs: [],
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
function closeDialog() {
  if (dialog.value === 'apply' && !canLeave()) return
  if (dialog.value === 'auth-profiles' && selectedID.value)
    void loadProfiles(selectedID.value).catch(() => undefined)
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
  return refresh()
}

function test(row: Upstream) {
  if (!ready.value || !actualSelected.value) return
  dialog.value = 'probe'
  result.value = undefined
  return run(async () => {
    result.value = await admin.send<UpstreamProbe>('upstreams/' + row.id + '/test', 'POST', {})
    await refresh()
  })
}

function configurationRestored() {
  detailTab.value = 'overview'
  void refresh()
}

function configurationApplied() {
  dialog.value = undefined
  operationBaseline.value = ''
  void refresh()
}
</script>

<template>
  <PageView
    :layout="selected ? 'editor' : 'list'"
    :title="selected?.name ?? props.heading.title"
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
      <Button @click="allUpstreams">{{ t('upstreams.backToList') }}</Button>
      <Button
        v-if="access.can('upstreams:write', 'upstream', selected.id)"
        type="primary"
        :disabled="blocked"
        @click="openForm(selected)"
      >
        {{ t('upstreams.editConfiguration') }}
      </Button>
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
    </template>
    <template v-if="selected">
      <Alert
        v-if="targetChanged || targetMissing"
        type="warning"
        role="status"
        >{{ t('pageView.recordChanged') }}</Alert
      >
      <div class="service-status">
        <div class="action-row">
          <Badge
            :status="selected.enabled ? 'success' : 'danger'"
            :text="t(selected.enabled ? 'common.enabled' : 'common.disabled')"
          />
          <Badge
            v-if="!selected.published"
            status="normal"
            :text="t('upstreams.notPublished')"
          />
          <Badge
            v-if="selected.pending_changes"
            status="warning"
            :text="t('upstreams.pendingChanges')"
          />
        </div>
        <p
          v-if="selected.description"
          class="muted"
        >
          {{ selected.description }}
        </p>
      </div>
      <Tabs
        v-model:active-key="detailTab"
        lazy-load
        class="upstream-tabs"
      >
        <TabPane
          key="overview"
          :title="t('common.overview')"
        >
          <div class="upstream-tab-content">
            <section
              class="panel connection-overview"
              :class="{ 'connection-overview--deployed': selected.published }"
            >
              <div class="connection-overview__settings">
                <div>
                  <h2>{{ t('upstreamForm.serviceAddress') }}</h2>
                  <div class="connection-overview__address">
                    <code>{{ shownAddress }}</code>
                    <CopyButton
                      :value="shownAddress"
                      :name="t('upstreamForm.serviceAddress')"
                    />
                  </div>
                </div>
                <dl class="connection-overview__metadata">
                  <div>
                    <dt>{{ t('upstreamForm.upstreamIdentifier') }}</dt>
                    <dd>
                      <code>{{ selected.identifier }}</code>
                    </dd>
                  </div>
                  <div>
                    <dt>{{ t('upstreamChanges.healthCheckPath') }}</dt>
                    <dd>
                      <code v-if="shownConfig?.health_path">{{ shownConfig.health_path }}</code>
                      <span v-else>{{ t('upstreamChanges.notConfigured') }}</span>
                    </dd>
                  </div>
                  <div>
                    <dt>{{ t('governance.upstreamTimeoutCap') }}</dt>
                    <dd>{{ connectionTimeout }}</dd>
                  </div>
                </dl>
              </div>
              <UpstreamDeployment
                v-if="selected.published && detailTab === 'overview'"
                :key="selected.id + ':' + selected.published_config?.revision"
                class="connection-overview__rollout"
                :upstream-id="selected.id"
                :target-address="shownAddress"
              />
            </section>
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
                <Badge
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
    </template>

    <section
      v-if="!selected"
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
            t('upstreamForm.serviceAddress'),
            t('common.status'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><span>{{ row.name }}</span></template
            >
            <code v-if="column === 1">{{ upstreamAddress(row.published_config ?? row) }}</code>
            <div
              v-if="column === 2"
              class="action-row"
            >
              <Badge
                v-if="row.published && row.deployment"
                :status="deploymentLabels[row.deployment.status].status"
                :text="t(deploymentLabels[row.deployment.status].text)"
              />
              <Badge
                v-else
                status="normal"
                :text="row.published ? t('deployment.submitted') : t('upstreams.notPublished')"
              />
              <Badge
                v-if="row.published && row.pending_changes"
                status="warning"
                :text="t('upstreams.pendingChanges')"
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
        :title="form.id ? t('upstreams.editUpstreamConfiguration') : t('overview.registerUpstream')"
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
            >{{ form?.id ? t('upstreams.savePending') : t('upstreams.register') }}</Button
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
      <UpstreamApply
        v-if="selected && dialog === 'apply'"
        ref="applyDialog"
        :upstream="selected"
        :profiles="profiles"
        :blocked="blocked"
        :restricted="restricted"
        @close="closeDialog"
        @applied="configurationApplied"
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
.service-status {
  display: grid;
  gap: 6px;
  overflow-wrap: anywhere;
}
.service-status p {
  margin: 0;
}
.upstream-tabs :deep(.arco-tabs-nav) {
  margin: 0 0 12px;
}
.upstream-tab-content {
  display: grid;
  gap: 12px;
}
.connection-overview {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
}
.connection-overview--deployed {
  grid-template-columns: minmax(0, 1fr) minmax(240px, 30%);
}
.connection-overview__settings {
  display: grid;
  align-content: start;
  gap: 20px;
  padding: 24px;
  min-width: 0;
}
.connection-overview__settings h2 {
  margin: 0 0 8px;
  font-size: 14px;
  font-weight: 600;
}
.connection-overview__address {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 10px 6px 12px;
  min-width: 0;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: var(--color-fill-1);
}
.connection-overview__address code {
  font-size: 16px;
  font-weight: 500;
  overflow-wrap: anywhere;
  user-select: all;
}
.connection-overview__address :deep(.copy-button) {
  flex: none;
}
.connection-overview__metadata {
  display: flex;
  flex-wrap: wrap;
  gap: 14px 26px;
  margin: 0;
  min-width: 0;
}
.connection-overview__metadata > div {
  min-width: min(100%, 125px);
  max-width: 100%;
}
.connection-overview__metadata dt {
  margin-bottom: 4px;
  font-size: 12px;
  color: var(--color-text-2);
}
.connection-overview__metadata dd {
  margin: 0;
  overflow-wrap: anywhere;
}
.connection-overview__rollout {
  align-self: stretch;
  min-width: 0;
  padding: 24px;
  border-inline-start: 1px solid var(--line);
}
@container workspace (max-width: 710px) {
  .connection-overview--deployed {
    grid-template-columns: minmax(0, 1fr);
  }
  .connection-overview__rollout {
    border-inline-start: 0;
    border-block-start: 1px solid var(--line);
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
  font-size: 13px;
  margin-bottom: 6px;
}
.upstream-detail code {
  overflow-wrap: anywhere;
}
.change-description {
  margin: 0 0 8px;
}
</style>
