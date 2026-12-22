<script setup lang="ts">
import ProductFilter from '../ProductFilter.vue'
import ProductPrerequisite from '../ProductPrerequisite.vue'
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
  Select,
  Message,
  Tooltip,
} from '@arco-design/web-vue'
import { APIError, uiMessage } from '../../../shared/src/api'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { captureWorkspacePosition, useListPosition } from '../../../shared/src/workspaceScroll'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import EnableDialog from '../EnableDialog.vue'
import ServiceCredentials from '../ServiceCredentials.vue'
import ServiceForm from '../ServiceForm.vue'
import ServiceDetails from '../ServiceDetails.vue'
import AuthProfiles from '../AuthProfiles.vue'
import ServiceApply from '../ServiceApply.vue'
import ServiceProbeResult from '../ServiceProbeResult.vue'
import { useEnable } from '../useEnable'
import { useResourceData } from '../useResourceData'
import { servicePayload, useServiceDraft } from '../useServiceDraft'
import { useServiceProbe } from '../useServiceProbe'
import { acceptsService, useProducts } from '../products'
import { admin } from '../consoleAPI'
import { deploymentLabels } from '../deploymentPresentation'
import { serviceAddress } from '../servicePresentation'
import { managementRequest } from '../managementAPI'
import type { Service, ServiceCredential, ServiceRegistration, AuthProfile } from '../consoleAPI'

const access = useConsoleAccess()
const { data: products, selectedProduct } = useProducts()
const writableProducts = computed(() =>
  products.value
    .filter((product) => access.can('products:write', 'product', product.id))
    .map((product) => ({ value: product.id, label: product.name })),
)
function initialOwner() {
  if (writableProducts.value.some((product) => product.value === selectedProduct.value))
    return selectedProduct.value
  return writableProducts.value.length === 1 ? writableProducts.value[0].value : ''
}
const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
const emit = defineEmits<{
  navigate: [name: string, params?: URLSearchParams, replace?: boolean]
}>()
function serviceParams(id: string, tab = 'overview') {
  const params = new URLSearchParams()
  if (selectedProduct.value) params.set('product_id', selectedProduct.value)
  if (id) params.set('id', id)
  if (id && tab !== 'overview') params.set('tab', tab)
  return params
}
function showResource(id: string, tab = 'overview', replace = false) {
  emit('navigate', 'services', serviceParams(id, tab), replace)
}
function serviceHref(id = '') {
  const query = serviceParams(id).toString()
  return '#services' + (query ? '?' + query : '')
}
const {
  data: services,
  busy,
  error,
  status,
  refresh,
  refreshInBackground,
} = usePageData(() => admin.list<Service>('services'), [])
providePageVisibility(status, refresh)
const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
const filtered = computed(() =>
  services.value.filter(
    (row) =>
      (!selectedProduct.value || acceptsService(selectedProduct.value, row)) &&
      matches([
        row.name,
        row.identifier,
        row.owner_product,
        serviceAddress(row.published_config ?? row),
      ]),
  ),
)
const selectedID = computed(() => props.params.get('id') || '')
const detailTab = computed(() => {
  const tab = props.params.get('tab') || ''
  return ['auth', 'history', 'apis'].includes(tab) ? tab : 'overview'
})
const selectedSnapshot = ref<Service>()
const actualSelected = computed(() => services.value.find((row) => row.id === selectedID.value))
const selected = computed(() => {
  if (status.value === 'unauthenticated' || status.value === 'forbidden') return
  return (
    actualSelected.value ??
    (selectedSnapshot.value?.id === selectedID.value ? selectedSnapshot.value : undefined)
  )
})
watch(
  [selectedID, actualSelected, status],
  ([id, item, loadStatus], [previous]) => {
    if (id !== previous || loadStatus === 'unauthenticated' || loadStatus === 'forbidden')
      selectedSnapshot.value = undefined
    if (item && ['ready', 'refreshing', 'stale'].includes(loadStatus)) selectedSnapshot.value = item
  },
  { immediate: true },
)
const listPage = ref(1)
const listPageSize = ref(10)
watch([search, selectedProduct], () => {
  listPage.value = 1
})
const ready = computed(() => status.value === 'ready')
const restricted = computed(() => !['ready', 'refreshing', 'stale'].includes(status.value))
function serviceBaseline({ deployment: _deployment, ...service }: Service) {
  return service
}
const operationBaseline = ref('')
const targetChanged = computed(() => {
  if (!operationBaseline.value) return false
  const current = actualSelected.value
  if (!current) return true
  if (JSON.stringify(serviceBaseline(current)) === operationBaseline.value) return false
  const issuedId = credentialDialog.value?.expectedPendingId()
  if (dialog.value === 'credentials' && issuedId && current.pending_credential_id === issuedId) {
    const baseline = JSON.parse(operationBaseline.value) as Service
    const { pending_credential_id: _oldPending, ...oldFields } = baseline
    const { pending_credential_id: _newPending, ...newFields } = serviceBaseline(current)
    return JSON.stringify(oldFields) !== JSON.stringify(newFields)
  }
  return true
})
const targetMissing = computed(
  () => !!selectedID.value && !!selectedSnapshot.value && !actualSelected.value,
)
const blocked = computed(() => !ready.value || targetChanged.value || targetMissing.value)
async function allServices() {
  if (!(await canLeave())) return
  showResource('')
  selectedSnapshot.value = undefined
  operationBaseline.value = ''
}
function openDialog(next: 'apply' | 'credentials' | 'auth-profiles') {
  if (!ready.value || !actualSelected.value) return
  if (next === 'apply' && !actualSelected.value.can_apply) return
  operationBaseline.value = JSON.stringify(serviceBaseline(actualSelected.value))
  if (next === 'apply') captureDetail()
  dialog.value = next
}
async function openAudit() {
  if (selectedID.value)
    emit('navigate', 'audit', new URLSearchParams({ service_id: selectedID.value }))
}
function toggleSelected(row: Service) {
  if (!ready.value || !actualSelected.value) return
  operationBaseline.value = JSON.stringify(serviceBaseline(actualSelected.value))
  toggle(row.id, row.name, row.enabled)
}
const applyDialog = ref<InstanceType<typeof ServiceApply>>()
const details = ref<InstanceType<typeof ServiceDetails>>()
const editorRoot = ref<HTMLElement>()
const invalidQuantity = provideLimitValidation()
const editor = useServiceDraft(invalidQuantity)
const { form, dirty: formDirty } = editor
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
  editor.close()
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
async function canLeave() {
  return (
    !applyDialog.value?.isBusy() &&
    !details.value?.isBusy() &&
    (!applyDialog.value?.hasWork() || (await confirmDiscard(t('services.discardApplyReview')))) &&
    !saving.value &&
    !probeBusy.value &&
    (!formDirty.value || (await confirmDiscard(t('draftGuard.service')))) &&
    ((await credentialDialog.value?.canLeave()) ?? true) &&
    ((await authProfileDialog.value?.canLeave()) ?? true)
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
    probeBusy.value ||
    applyDialog.value?.hasWork() ||
    applyDialog.value?.isBusy() ||
    details.value?.isBusy() ||
    authProfileDialog.value?.hasWork() ||
    authProfileDialog.value?.isBusy()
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
const profileID = computed(() =>
  selectedID.value && access.can('services:read', 'service', selectedID.value)
    ? selectedID.value
    : '',
)
const profileDetails = useResourceData(profileID, (id) =>
  admin.list<AuthProfile>('services/' + id + '/auth-profiles'),
)
const profiles = computed(() => profileDetails.data.value ?? [])
const registrationKey = ref<ServiceCredential>()
const registrationUnknown = ref<{ name: string; identifier?: string; signing: boolean }>()
const registration = ref<{
  id: string
  name: string
  identifier: string
  has_active_credential: boolean
  pending_credential_id: string
}>()
const signingService = computed(() => {
  const row = selected.value
  const recent = registration.value
  return recent && recent.id !== row?.id ? recent : (row ?? recent)
})
const dialog = ref<'apply' | 'credentials' | 'probe' | 'auth-profiles'>()
const probe = useServiceProbe(selectedID, refresh)
const { busy: probeBusy, error: probeError, evidence: probeEvidence } = probe
const { busy: saving, error: actionError, run } = useAction()
watch(selectedID, (id) => {
  if (saving.value && registration.value?.id === id) return
  editor.close()
  dialog.value = undefined
  operationBaseline.value = ''
  editorOrigin = undefined
  actionError.value = ''
})
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)

function openForm(row?: Service) {
  if (!ready.value || (row && !actualSelected.value)) return
  operationBaseline.value = row ? JSON.stringify(serviceBaseline(row)) : ''
  actionError.value = ''
  if (row && !profileDetails.busy.value) void profileDetails.refreshInBackground()
  if (row && !form.value) captureDetail()
  editor.open(row, initialOwner())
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
  if (
    !entry ||
    blocked.value ||
    saving.value ||
    (entry.id ? !formDirty.value : !entry.draft.owner_product_id)
  )
    return
  if (invalidQuantity.value) {
    editorRoot.value?.querySelector('input:invalid')?.dispatchEvent(new Event('reveal-field'))
    return focusInvalid()
  }
  const draft = servicePayload(entry)
  const { edit_generation, owner_product_id, identifier, ...configuration } = draft
  const signing = draft.caller_identity.type === 'signed_jwt'
  return run(async () => {
    if (entry.id) {
      if (edit_generation === undefined) return
      try {
        await managementRequest('put', '/services/{id}', {
          path: { id: entry.id },
          body: { ...configuration, edit_generation },
        })
      } catch (error) {
        if (error instanceof APIError && error.status === 409) {
          await refresh()
          if (targetChanged.value) return
        }
        throw error
      }
    } else {
      if (!owner_product_id) return
      let registered: ServiceRegistration
      try {
        registered = await managementRequest('post', '/services', {
          body: { ...configuration, owner_product_id, identifier },
        })
      } catch (err) {
        if (err instanceof APIError && err.status < 500) throw err
        registrationUnknown.value = { name: draft.name, identifier: draft.identifier, signing }
        await refresh()
        return
      }
      if (entry !== form.value) return
      registrationKey.value = registered.credential ?? undefined
      if (registered.credential)
        registration.value = {
          id: registered.id,
          name: draft.name,
          identifier: registered.identifier,
          has_active_credential: false,
          pending_credential_id: registered.credential.id,
        }
      if (registered.credential) dialog.value = 'credentials'
      showResource(registered.id)
    }
    if (entry.id) {
      if (entry !== form.value || selectedID.value !== entry.id) return
      showResource(entry.id, 'overview', true)
      editorOrigin = undefined
    }
    endEditing()
    await refresh()
    Message.success(entry.id ? t('services.draftSaved') : t('services.serviceRegistered'))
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
  const serviceID = selectedID.value
  const pendingBeforeRefresh = actualSelected.value?.pending_credential_id
  await refresh()
  const current = actualSelected.value
  if (
    !change ||
    pendingBeforeRefresh !== change.id ||
    status.value !== 'ready' ||
    dialog.value !== 'credentials' ||
    !current ||
    selectedID.value !== serviceID ||
    operationBaseline.value !== baselineText ||
    !baselineText
  )
    return
  const baseline = JSON.parse(baselineText) as Service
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
  } = serviceBaseline(current)
  if (JSON.stringify(oldFields) !== JSON.stringify(newFields) || current.pending_credential_id)
    return
  const expected =
    change.action === 'activate'
      ? current.active_credential_id === change.id && current.has_active_credential
      : current.active_credential_id === baseline.active_credential_id &&
        current.has_active_credential === baseline.has_active_credential
  if (expected) operationBaseline.value = JSON.stringify(serviceBaseline(current))
}
async function closeDialog() {
  const applying = dialog.value === 'apply'
  if (applying && !(await canLeave())) return
  if (dialog.value === 'auth-profiles') void profileDetails.refresh()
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

function test(row: Service) {
  if (!ready.value || !actualSelected.value || saving.value) return
  dialog.value = 'probe'
  void probe.test(row.id)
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
            resourceHref: (form || dialog === 'apply') && selected ? serviceHref() : undefined,
            href: (form || dialog === 'apply') && selected ? '#services?' + params : serviceHref(),
            back: form ? closeForm : dialog === 'apply' ? closeDialog : allServices,
          }
        : undefined
    "
    :class="{ 'service-editor': form || dialog === 'apply' }"
    :layout="selected || form ? 'editor' : 'list'"
    :title="
      restricted
        ? props.heading.title
        : form
          ? form.id
            ? t('services.editConfiguration')
            : t('overview.registerService')
          : dialog === 'apply'
            ? t('services.reviewTitle')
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
      v-if="dialog !== 'apply'"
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
          :text="t('services.notPublished')"
        />
        <StatusText
          v-if="selected.pending_changes"
          status="warning"
          :text="t('services.pendingChanges')"
        />
      </div>
    </template>
    <template
      v-if="dialog !== 'apply'"
      #actions
      ><template
        v-if="!form && !selected && access.can('services:write') && writableProducts.length"
      >
        <Button
          type="primary"
          :disabled="blocked"
          @click="openForm()"
          :aria-label="t('overview.registerService')"
          >{{ t('overview.registerService') }}</Button
        >
      </template>
      <template v-if="form">
        <Button
          type="primary"
          html-type="submit"
          form="service-editor-form"
          :loading="saving"
          :disabled="blocked || (form.id ? !formDirty : !form.draft.owner_product_id)"
          >{{ form.id ? t('services.savePending') : t('services.register') }}</Button
        >
      </template>
      <template v-else-if="selected">
        <Button
          v-if="access.can('services:test', 'service', selected.id)"
          :disabled="blocked"
          @click="test(selected)"
        >
          {{ t('services.testConnection') }}
        </Button>
        <Dropdown
          v-if="access.can('services:write', 'service', selected.id) || access.can('audit:read')"
          trigger="click"
          position="br"
        >
          <Button :aria-label="t('services.moreActions')">{{ t('apIs.more') }}</Button>
          <template #content>
            <Doption
              v-if="access.can('services:write', 'service', selected.id)"
              :disabled="blocked"
              @click="toggleSelected(selected)"
            >
              {{ t(selected.enabled ? 'services.disableService' : 'services.enableService') }}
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
          v-if="access.can('services:write', 'service', selected.id)"
          :type="
            selected.can_apply && selected.pending_changes && detailTab === 'overview'
              ? 'secondary'
              : 'primary'
          "
          :disabled="blocked"
          :aria-label="t('services.editConfiguration')"
          @click="openForm(selected)"
        >
          {{ t('services.editConfiguration') }}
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
            >{{ t('serviceForm.useLatest') }}</Button
          >
        </template>
      </Alert>
      <Form
        id="service-editor-form"
        :key="form.draft.edit_generation ?? 'new'"
        :model="form.draft"
        :disabled="saving"
        layout="vertical"
        @submit-success="save"
        @submit-failed="focusInvalid"
      >
        <div
          class="control-field"
          v-if="!form.id"
        >
          <span>{{ t('products.owner') }}</span>
          <Select
            v-model="form.draft.owner_product_id"
            allow-search
            :aria-label="t('products.owner')"
            :placeholder="t('products.select')"
            :options="writableProducts"
          />
        </div>
        <p v-else-if="selected?.owner_product">
          {{ t('products.owner') }} · {{ selected.owner_product }}
        </p>
        <ServiceForm
          v-model:networks="form.networks"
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
      <ServiceApply
        ref="applyDialog"
        :key="selected.id"
        :service="selected"
        :profiles="profiles"
        :blocked="blocked"
        @applied="configurationApplied"
      />
    </template>
    <ServiceDetails
      v-if="selected"
      v-show="!form && dialog !== 'apply'"
      :key="selected.id"
      ref="details"
      :selected="selected"
      :profiles="profiles"
      :detail-tab="detailTab"
      :blocked="blocked"
      :changed="targetChanged || targetMissing"
      :probe-evidence="probeEvidence"
      @tab="showResource(selectedID, $event)"
      @open="openDialog"
      @restored="configurationRestored"
    />

    <ProductPrerequisite
      v-if="!selected && !form && access.can('services:write') && !writableProducts.length"
    />
    <section
      v-if="
        !selected &&
        !form &&
        (services.length ||
          selectedID ||
          products.length ||
          selectedProduct ||
          !access.can('services:write'))
      "
      class="panel list-surface"
    >
      <Alert
        v-if="ready && selectedID"
        type="warning"
      >
        {{ t('services.thisServiceIsUnavailable') }}
        <a :href="serviceHref()">{{ heading.title }}</a>
      </Alert>
      <SearchForm @search="applySearch">
        <ProductFilter class="list-toolbar__field" />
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
          :column-widths="[undefined, 160, undefined, 220]"
          v-if="filtered.length"
          v-model:page="listPage"
          v-model:page-size="listPageSize"
          :rows="filtered"
          :columns="[
            t('routeForm.service'),
            t('products.owner'),
            t('serviceForm.serviceAddress'),
            t('common.status'),
          ]"
        >
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><a :href="serviceHref(row.id)">{{ row.name }}</a></template
            >
            <span v-if="column === 1">{{ row.owner_product || '-' }}</span>
            <code v-if="column === 2">{{ serviceAddress(row.published_config ?? row) }}</code>
            <div
              v-if="column === 3"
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
                :text="row.published ? t('deployment.submitted') : t('services.notPublished')"
              />
              <StatusText
                v-if="row.published && row.pending_changes"
                status="warning"
                :text="t('services.pendingChanges')"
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
          >{{ t('services.refreshPreview') }}</Button
        >
        <Button
          v-else
          type="primary"
          :disabled="!applyDialog?.canSubmit || applyDialog?.isBusy()"
          :loading="applyDialog?.isBusy()"
          @click="applyDialog?.apply()"
          >{{ t('services.confirmApply') }}</Button
        >
      </div>
    </template>
    <template #dialogs>
      <Modal
        v-if="registrationUnknown"
        :visible="!restricted"
        :title="t('serviceRegistrationRecovery.title')"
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
                ? 'serviceRegistrationRecovery.signing'
                : 'serviceRegistrationRecovery.general',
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
        :title="t('services.connectionTest')"
        :busy="probeBusy"
        :error="probeError"
        @close="closeDialog"
      >
        <p class="muted">{{ t('services.connectionTestHelp') }}</p>
        <p
          v-if="probeBusy"
          role="status"
        >
          {{ t('services.testingConnection') }}
        </p>
        <ServiceProbeResult
          v-else-if="probeEvidence"
          :result="probeEvidence.result"
        />
      </Modal>
      <AuthProfiles
        v-if="selected && dialog === 'auth-profiles'"
        ref="authProfileDialog"
        :service-id="selected.id"
        :blocked="blocked"
        :restricted="restricted"
        @close="closeDialog"
      />
      <ServiceCredentials
        v-if="signingService && dialog === 'credentials'"
        ref="credentialDialog"
        :service="signingService"
        :blocked="blocked"
        :restricted="restricted"
        :initial-key="registrationKey"
        @close="closeCredentials"
        @hide-key="registrationKey = undefined"
        @changed="refreshCredentials"
      />
      <EnableDialog
        v-if="pendingStatus"
        entity="services"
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
.service-editor {
  width: min(100%, 1040px);
  margin-inline: auto;
}
</style>
