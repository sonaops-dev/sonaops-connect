<script setup lang="ts">
import DependencyExplorer from '../DependencyExplorer.vue'
import ProductPrerequisite from '../ProductPrerequisite.vue'
import ProductFilter from '../ProductFilter.vue'
import StatusText from '../../../shared/src/StatusText.vue'
import { provideLimitValidation } from '../../../shared/src/limitValidation'
import { confirmDiscard } from '../../../shared/src/decision'
import HttpMethod from '../../../shared/src/HttpMethod.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  Alert,
  Button,
  Doption,
  Dropdown,
  Input,
  Message,
  Select,
  Tag,
  Textarea,
} from '@arco-design/web-vue'
import { APIError, timestamp, uiMessage } from '../../../shared/src/api'
import { IconPlus } from '@arco-design/web-vue/es/icon'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { captureWorkspacePosition, useListPosition } from '../../../shared/src/workspaceScroll'
import PageView from '../../../shared/src/PageView.vue'
import ApiDirectoryRows from '../api/ApiDirectoryRows.vue'
import type { APIRoute } from '../../../shared/src/api'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { countCodePoints, displayNameLimit, sliceCodePoints } from '../../../shared/src/displayText'
import type { PageHeading } from '../../../shared/src/pageData'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import EnableDialog from '../EnableDialog.vue'
import { missingServiceTargets } from '../api/editor'
import { businessPath } from '../api/publicRoutePath'
import RouteStarter from '../api/RouteStarter.vue'
import QualityTarget from '../api/QualityTarget.vue'
import MigrationImpact from '../api/MigrationImpact.vue'
import ApiDraftEditor from '../api/ApiDraftEditor.vue'
import ApiReadDetails from '../api/ApiReadDetails.vue'
import ApiLifecycle from '../api/ApiLifecycle.vue'
import TaskTemplate from '../api/TaskTemplate.vue'
import ImportCandidates from '../api/ImportCandidates.vue'
import CandidateReview from '../api/CandidateReview.vue'
import MockRecovery from '../api/MockRecovery.vue'
import EffectiveGovernanceView from '../api/EffectiveGovernance.vue'
import TestEvidence from '../api/TestEvidence.vue'
import TestWorkbench from '../api/TestWorkbench.vue'
import { managementRequest, type ManagementResponse } from '../managementAPI'
import { admin } from '../consoleAPI'
import type { APIListItem, APIListQuery, Group, GroupChoice, ServiceChoice } from '../consoleAPI'
import { useApiDirectory } from '../api/useApiDirectory'
import { useApiDraft } from '../api/useApiDraft'
import { useApiWorkbenchService } from '../api/useApiWorkbenchService'
import { useResourceData } from '../useResourceData'
import { useApiReleaseReview, type ApiReleasePlan } from '../api/useApiReleaseReview'
import { useEnable } from '../useEnable'
import { acceptsService, productHref, productLabel, useProducts } from '../products'

const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
const emit = defineEmits<{ navigate: [page: string, params: URLSearchParams, replace?: boolean] }>()
const linkedAPIID = computed(() => props.params.get('id') || '')
const serviceFilter = computed(() => props.params.get('service') || '')
const access = useConsoleAccess()
const { data: products, status: productsStatus, selectedProduct } = useProducts()

function apiParams(id = '', service = serviceFilter.value) {
  const params = new URLSearchParams()
  if (selectedProduct.value) params.set('product_id', selectedProduct.value)
  if (id) params.set('id', id)
  if (service) params.set('service', service)
  return params
}
function apiHref(id = '') {
  const query = apiParams(id).toString()
  return '#apis' + (query ? '?' + query : '')
}

const invalidQuantity = provideLimitValidation()
const editor = useApiDraft(invalidQuantity)
const { route, id: routeID, dirty } = editor
type CopyPreview = ManagementResponse<'/apis/{id}/copy-preview', 'get'>
const copyPreview = ref<Pick<CopyPreview, 'source' | 'requires_review'>>()
const { review: importReview } = editor
const saveImportReview = computed(() => importReview.value?.save)
const draftEditor = ref<InstanceType<typeof ApiDraftEditor>>()
const testingID = ref('')
const detailID = computed(() => {
  const id = routeID.value || linkedAPIID.value || testingID.value
  return id && access.can('apis:read', 'api', id) ? id : ''
})

async function readAPI(id: string) {
  if (!id || !access.can('apis:read', 'api', id)) return
  try {
    return await admin.get<APIRoute & { id: string }>('apis/' + id)
  } catch (error) {
    if (error instanceof APIError && [403, 404].includes(error.status)) return
    throw error
  }
}

const detail = useResourceData(detailID, readAPI)
const bindings = usePageData(
  async () => {
    const [groups, services] = await Promise.all([
      access.can('api-groups:read') ? admin.list<Group>('api-groups') : Promise.resolve([]),
      access.can('services:read')
        ? admin.list<ServiceChoice>('service-choices')
        : Promise.resolve([]),
    ])
    return { groups, services }
  },
  { groups: [] as GroupChoice[], services: [] as ServiceChoice[] },
)
const data = computed(() => {
  const { groups, services } = bindings.data.value
  const api = detail.data.value
  if (!api || groups.some((group) => group.id === api.group_id)) return { groups, services }
  return {
    groups: [
      ...groups,
      {
        id: api.group_id,
        name: api.group || t('apiTesting.missingGroup'),
        product_id: api.product_id ?? '',
        product: api.product,
        key: api.group_key,
      },
    ],
    services,
  }
})
const status = computed(() => {
  const bindingStatus = bindings.status.value
  const detailStatus = detail.status.value
  if (detailStatus === 'unauthenticated' || detailStatus === 'forbidden') return detailStatus
  return bindingStatus === 'ready' ? detailStatus : bindingStatus
})
const busy = computed(() => bindings.busy.value || detail.busy.value)
const error = computed(() => bindings.error.value || detail.error.value)
providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const importOpen = ref(false)
const taskOpen = ref(false)
type DraftForm = {
  hasChanges: () => boolean
  dependencies: () => { group: string; service: string }
}
const importForm = ref<DraftForm>()
const taskForm = ref<DraftForm>()
const testing = computed(() =>
  detail.data.value?.id === testingID.value ? detail.data.value : undefined,
)

function canTestAPI(id?: string) {
  return !!id && (access.can('apis:simulate', 'api', id) || access.can('apis:test', 'api', id))
}

const restricted = computed(() => !['ready', 'refreshing', 'stale'].includes(status.value))
const { pendingStatus, toggle, statusSaved } = useEnable(lifecycleSaved)
const { draftSearch, search, applySearch, clearSearch } = useSearch()
const groupsInContext = computed(() =>
  data.value.groups.filter(
    (group) => !selectedProduct.value || group.product_id === selectedProduct.value,
  ),
)
const canSelectBinding = computed(() =>
  groupsInContext.value.some((group) =>
    data.value.services.some((service) => acceptsService(group.product_id, service)),
  ),
)
const copyBindings = computed(() => ({
  groups: bindings.data.value.groups.filter((group) =>
    access.can('apis:write', 'api_group', group.id),
  ),
  services: bindings.data.value.services.filter((service) =>
    access.can('apis:write', 'service', service.id),
  ),
}))
function canCopy(row: APIListItem) {
  return (
    access.can('apis:read', 'api', row.id) &&
    access.can('apis:write') &&
    copyBindings.value.groups.some((group) =>
      copyBindings.value.services.some((service) => acceptsService(group.product_id, service)),
    )
  )
}
const emptyFilters: {
  method: APIListQuery['method'] | ''
  group: string
  publication: APIListQuery['publication_status'] | ''
} = { method: '', group: '', publication: '' }
const draftFilters = ref({ ...emptyFilters })
const appliedFilters = ref({ ...emptyFilters })
const directoryFilters = computed<APIListQuery>(() => ({
  search: search.value || undefined,
  product_id: selectedProduct.value || undefined,
  group_id: appliedFilters.value.group || undefined,
  service_id: serviceFilter.value || undefined,
  method: appliedFilters.value.method || undefined,
  publication_status: appliedFilters.value.publication || undefined,
}))
const directory = useApiDirectory(directoryFilters)
const {
  data: directoryPage,
  status: directoryStatus,
  error: directoryError,
  busy: directoryBusy,
  batch,
} = directory
const entries = computed(() => directoryPage.value.items)
const listStatus = computed(() => (status.value === 'ready' ? directoryStatus.value : status.value))
const listBusy = computed(() => busy.value || directoryBusy.value)
async function refresh() {
  await Promise.all([
    bindings.refresh(),
    detail.refresh(),
    directory.refresh(),
    testDetails.refresh(),
  ])
}
const advancedFilters = ref(false)
const activeFilterCount = computed(() => Object.values(appliedFilters.value).filter(Boolean).length)

watch(selectedProduct, () => {
  const compatible = (id: string) => !id || groupsInContext.value.some((group) => group.id === id)
  if (!compatible(draftFilters.value.group)) draftFilters.value.group = ''
  if (!compatible(appliedFilters.value.group)) appliedFilters.value.group = ''
})
const hasFilters = computed(
  () =>
    Boolean(serviceFilter.value || search.value) ||
    Object.values(appliedFilters.value).some(Boolean),
)
function applyFilters() {
  applySearch()
  appliedFilters.value = { ...draftFilters.value }
}
function clearFilters() {
  clearSearch()
  draftFilters.value = { ...emptyFilters }
  appliedFilters.value = { ...emptyFilters }
  if (serviceFilter.value || linkedAPIID.value) emit('navigate', 'apis', apiParams('', ''))
}
const dependencyExplorer = ref<{ show: () => void }>()
const routeStarter = ref<{ start: () => void }>()
const {
  plan,
  planIds,
  changes,
  releaseNote,
  noteTooLong,
  expired,
  reviewPanel,
  reviewRevision,
  reviewHint,
  recoveryMock,
  showPlan,
  resetPlan,
  canClosePlan,
  closeRecoveryMock,
} = useApiReleaseReview(status, saving, () =>
  blocked.value
    ? t(workspaceChanged.value ? 'pageView.recordChanged' : 'pageView.writeUnavailable')
    : '',
)
const dependencySnapshot = ref<Record<string, string>>({})
const dependencies = computed(() => {
  const keys = new Set<string>()
  const add = (kind: string, id?: string) => {
    if (id) keys.add(kind + ':' + id)
  }
  const addRoute = (item?: Pick<APIRoute, 'group_id' | 'service_id'>) => {
    if (!item) return
    add('group', item.group_id)
    add('service', item.service_id)
  }
  add('api', routeID.value)
  addRoute(route.value)
  add('api', testingID.value)
  addRoute(testing.value)
  for (const id of planIds.value) {
    add('api', id)
    addRoute(availableAPI(id))
  }
  add('api', pendingStatus.value?.id)
  for (const form of [importForm.value, taskForm.value]) {
    const item = form?.dependencies()
    add('group', item?.group)
    add('service', item?.service)
  }
  return [...keys].sort()
})
function availableAPI(id: string) {
  return detail.data.value?.id === id
    ? detail.data.value
    : entries.value.find((item) => item.id === id)
}
function signature(key: string) {
  const separator = key.indexOf(':')
  const kind = key.slice(0, separator)
  const id = key.slice(separator + 1)
  if (kind === 'api') {
    const api = availableAPI(id)
    if (!api) return 'null'
    const lifecycle =
      'lifecycle_state' in api
        ? api.lifecycle_state
        : 'consumer_version' in api
          ? api.consumer_version?.state
          : undefined
    return JSON.stringify([api.generation, api.enabled, api.publication_status, lifecycle])
  }
  if (kind === 'service') {
    const service = data.value.services.find((item) => item.id === id)
    if (!service) return 'null'
    return JSON.stringify([service.enabled, service.published_config?.revision])
  }
  return JSON.stringify(data.value.groups.find((item) => item.id === id) ?? null)
}
function resetDependencies() {
  dependencySnapshot.value = Object.fromEntries(
    dependencies.value.map((key) => [key, signature(key)]),
  )
}
watch(
  () => dependencies.value.join('\n'),
  () => {
    const next: Record<string, string> = {}
    for (const key of dependencies.value)
      next[key] = dependencySnapshot.value[key] ?? signature(key)
    dependencySnapshot.value = next
  },
  { immediate: true, flush: 'sync' },
)
const workspaceChanged = computed(
  () =>
    status.value === 'ready' &&
    dependencies.value.some((key) => dependencySnapshot.value[key] !== signature(key)),
)
const blocked = computed(() => status.value !== 'ready' || workspaceChanged.value)
function startWorkspace() {
  if (status.value !== 'ready' || saving.value) return false
  resetDependencies()
  return true
}
async function regenerate() {
  if (
    !plan.value ||
    blocked.value ||
    reviewPanel.value?.isBusy() ||
    (reviewPanel.value?.hasWork() && !(await confirmDiscard(t('versions.discardReview'))))
  )
    return
  const ids = [...planIds.value]
  const note = releaseNote.value
  await preview(ids)
  releaseNote.value = note
}
let returnFromPlan: ReturnType<typeof captureWorkspacePosition> | undefined
function clearPlan() {
  resetPlan()
  actionError.value = ''
  returnFromPlan?.restore()
  returnFromPlan = undefined
}
async function closePlan() {
  if (await canClosePlan()) {
    clearPlan()
  }
}
function taskCreated() {
  taskOpen.value = false
  return refresh()
}
function importCreated() {
  importOpen.value = false
  return refresh()
}
async function preview(ids: string[]) {
  if (!startWorkspace()) return
  const requested = [...ids]
  planIds.value = requested
  await run(async () => {
    const next = await admin.send<ApiReleasePlan>('publish/plan', 'POST', {
      api_ids: requested,
    })
    if (
      planIds.value.length !== requested.length ||
      planIds.value.some((id, i) => id !== requested[i])
    )
      return
    if (route.value) returnFromPlan ??= captureWorkspacePosition()
    showPlan(next)
    returnFromPlan?.reset()
  })
  if (!plan.value) planIds.value = []
}
async function publish() {
  const id = plan.value?.id
  const revision = reviewRevision.value
  if (
    blocked.value ||
    reviewPanel.value?.isBusy() ||
    !id ||
    !plan.value ||
    expired.value ||
    noteTooLong.value ||
    plan.value.validation_error ||
    !revision
  )
    return
  const successor = plan.value.candidates.find(
    (candidate) => candidate.source_api_id === routeID.value,
  )
  return run(async () => {
    await managementRequest('post', '/change-sets/{id}/publish', {
      path: { id },
      body: { revision, note: releaseNote.value },
    })
    clearPlan()
    await refresh()
    if (successor && access.can('apis:read', 'api', successor.api_id)) {
      emit('navigate', 'apis', apiParams(successor.api_id), true)
      return
    }
    if (successor && currentApi.value) open(currentApi.value, routeID.value, true)
    if (
      routeID.value &&
      currentApi.value &&
      currentApi.value.generation === route.value?.generation &&
      currentApi.value.revision === route.value?.revision
    ) {
      const key = 'api:' + routeID.value
      dependencySnapshot.value[key] = signature(key)
    }
  })
}
const filterServiceName = computed(
  () => data.value.services.find((service) => service.id === serviceFilter.value)?.name,
)
const sectionParam = computed(() => {
  const value = props.params.get('section')
  return value && ['api-request', 'api-response', 'api-policy', 'api-test'].includes(value)
    ? value
    : 'api-base'
})
const activeSection = ref('api-base')
const testDetails = useApiWorkbenchService(
  computed(
    () =>
      testing.value?.service_id ||
      (activeSection.value === 'api-test' ? route.value?.service_id : undefined),
  ),
)
const {
  service: testService,
  blocked: testServiceBlocked,
  error: testServiceError,
  busy: testServiceBusy,
} = testDetails
watch(sectionParam, (section) => {
  if (linkedAPIID.value === routeID.value) activeSection.value = section
})
function syncEditorURL() {
  if (!route.value || !routeID.value || saveImportReview.value) return
  const params = apiParams(routeID.value)
  if (activeSection.value !== 'api-base') params.set('section', activeSection.value)
  if (params.toString() !== props.params.toString()) emit('navigate', 'apis', params, true)
}
watch(activeSection, syncEditorURL)
const embeddedWorkbench = ref<{ hasWork: () => boolean; isBusy: () => boolean }>()
const standaloneWorkbench = ref<{ hasWork: () => boolean; isBusy: () => boolean }>()
function workbenchHasWork() {
  return !!embeddedWorkbench.value?.hasWork() || !!standaloneWorkbench.value?.hasWork()
}
function workbenchBusy() {
  return !!embeddedWorkbench.value?.isBusy() || !!standaloneWorkbench.value?.isBusy()
}
async function confirmEditorLeave() {
  const editorDirty = dirty.value || !!(route.value && saveImportReview.value)
  const testDirty = workbenchHasWork()
  if (editorDirty && testDirty) return await confirmDiscard(t('apiWorkbench.discardAll'))
  if (editorDirty) return await confirmDiscard(t('apIs.discardUnsavedApiChanges'))
  return !testDirty || (await confirmDiscard(t('apiWorkbench.discard')))
}
const canTestCurrent = computed(() => canTestAPI(routeID.value))
async function canLeave() {
  if (saving.value || workbenchBusy()) return false
  if (plan.value && !(await canClosePlan())) return false
  if (importForm.value?.hasChanges()) return await confirmDiscard(t('apiDraft.discardImport'))
  if (taskForm.value?.hasChanges()) return await confirmDiscard(t('apiDraft.discardTask'))
  return await confirmEditorLeave()
}
defineExpose({ canLeave })
function hideEditor() {
  editor.close()
  copyPreview.value = undefined
  if (linkedAPIID.value) emit('navigate', 'apis', apiParams())
}
async function closeEditor() {
  if (!saving.value && !workbenchBusy() && (await confirmEditorLeave())) hideEditor()
}
async function closeTest() {
  if (!workbenchBusy() && (await confirmEditorLeave())) {
    testingID.value = ''
    void directory.refreshInBackground()
  }
}
async function closeImport() {
  if (!importForm.value?.hasChanges() || (await confirmDiscard(t('apiDraft.discardImport'))))
    importOpen.value = false
}
async function closeTask() {
  if (!taskForm.value?.hasChanges() || (await confirmDiscard(t('apiDraft.discardTask'))))
    taskOpen.value = false
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (
    saving.value ||
    reviewPanel.value?.isBusy() ||
    reviewPanel.value?.hasWork() ||
    (plan.value && !!releaseNote.value.trim()) ||
    workbenchBusy() ||
    workbenchHasWork() ||
    dirty.value ||
    (route.value && saveImportReview.value) ||
    importForm.value?.hasChanges() ||
    taskForm.value?.hasChanges()
  ) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))

function open(row?: APIRoute, id = row?.id ?? '', afterSave = false) {
  if (afterSave) resetDependencies()
  else if (!startWorkspace()) return
  activeSection.value = id && id === linkedAPIID.value ? sectionParam.value : 'api-base'
  actionError.value = ''
  copyPreview.value = undefined
  const group = groupsInContext.value.length === 1 ? groupsInContext.value[0].id : undefined
  return editor.start({ id, row, group })
}

watch([linkedAPIID, serviceFilter], ([id, service], [previous, previousService]) => {
  if ((id !== previous && id !== routeID.value) || service !== previousService) {
    editor.close()
    copyPreview.value = undefined
    if (id) {
      testingID.value = ''
      importOpen.value = false
      taskOpen.value = false
      resetPlan()
      returnFromPlan = undefined
      pendingStatus.value = undefined
    }
  }
})
watch([linkedAPIID, status, detail.data], ([id, loadStatus, entry]) => {
  if (id && loadStatus === 'ready' && entry?.id === id && !route.value && !saving.value) open(entry)
})
function openTemplate(row: APIRoute) {
  if (open(row, '')) editor.requireSave()
}
function startTest(row: APIListItem) {
  if (!startWorkspace()) return
  testingID.value = row.id
}
async function copy(row: APIListItem) {
  if (!canCopy(row) || !startWorkspace()) return
  const originalURL = props.params.toString()
  await run(async () => {
    const preview = await managementRequest('get', '/apis/{id}/copy-preview', {
      path: { id: row.id },
    })
    if (props.params.toString() !== originalURL || route.value) return
    // Draft editors share the stricter handwritten route model for schemas and methods.
    const template = preview.draft as APIRoute
    const nameSpace = displayNameLimit - countCodePoints(t('workspace.copyName', { name: '' }))
    template.name = t('workspace.copyName', {
      name: sliceCodePoints(preview.source.name, nameSpace).trimEnd(),
    })
    const group = copyBindings.value.groups.find((item) => item.id === template.group_id)
    if (!group) template.group_id = ''
    if (
      !group ||
      !copyBindings.value.services.some(
        (service) =>
          service.id === template.service_id && acceptsService(group.product_id, service),
      )
    )
      template.service_id = ''
    if (open(template, '', true)) {
      copyPreview.value = { source: preview.source, requires_review: preview.requires_review }
    }
  })
}

function review(
  candidate: APIRoute,
  notices: string[],
  saveReview: (route: APIRoute) => void,
  firstReview: boolean,
) {
  if (blocked.value) return
  const imported = open(candidate, '')
  if (!imported) return
  editor.importReview(saveReview, notices, firstReview)
}

const currentApi = computed(() =>
  detail.data.value?.id === routeID.value ? detail.data.value : undefined,
)
const versionDecisions = computed(
  () => new Map(plan.value?.api_versions?.map((entry) => [entry.api_id, entry])),
)
function versionDecisionLabel(id: string) {
  const decision = versionDecisions.value.get(id)
  if (!decision) return ''
  const previous = decision.previous_version || ''
  return t(
    !previous
      ? 'apiVersion.firstRelease'
      : previous === decision.version
        ? 'apiVersion.sameRelease'
        : 'apiVersion.nextRelease',
    { previous, version: decision.version },
  )
}
async function lifecycleSaved() {
  await refresh()
  resetDependencies()
}
const testRoute = computed(() => route.value && { ...route.value, id: routeID.value || undefined })
const needsSave = computed(() => !routeID.value || dirty.value)
const showWorkbench = computed(
  () => !saveImportReview.value && (canTestCurrent.value || (!routeID.value && access.isAdmin())),
)
const testingSave = ref(false)
async function prepareTest() {
  if (saving.value || blocked.value || testingSave.value) return false
  testingSave.value = true
  try {
    await save(true)
    await nextTick()
    return (
      !actionError.value &&
      !needsSave.value &&
      !blocked.value &&
      !!currentApi.value &&
      !currentApi.value.validation_error &&
      canTestCurrent.value
    )
  } finally {
    testingSave.value = false
  }
}
function refreshEvidence() {
  void detail.refreshInBackground()
  void directory.refreshInBackground()
}

const canEditCurrent = computed(
  () =>
    !routeID.value ||
    (currentApi.value?.consumer_version?.state !== 'retired' &&
      access.can('apis:write', 'api', routeID.value)),
)
const missingTargets = computed(() => {
  const draft = route.value
  return draft
    ? missingServiceTargets(
        draft.service_request,
        new Set(draft.bindings.map((binding) => binding.target)),
      )
    : []
})
const testProblem = computed(() => {
  if (missingTargets.value.length)
    return t('apiTesting.missingTargets', { fields: missingTargets.value.join(', ') })
  return !needsSave.value ? currentApi.value?.validation_error : ''
})
const publishAllowed = computed(
  () => !!routeID.value && access.can('releases:publish', 'api', routeID.value),
)
const publishProblem = computed(() => {
  if (needsSave.value) return t('apiTesting.unsaved')
  if (!publishAllowed.value) return t('versions.publishRestricted')
  if (currentApi.value?.enabled === false) return t('apiTesting.disabled')
  const service = data.value.services.find((item) => item.id === route.value?.service_id)
  if (service && !service.enabled) return t('apiTesting.serviceDisabled')
  if (service && !service.published_config) return t('apiTesting.pendingService')
  if (currentApi.value?.publication_status === 'published') return t('apiTesting.unchanged')
  return ''
})
async function reviewSaved() {
  if (
    !publishAllowed.value ||
    publishProblem.value ||
    testProblem.value ||
    blocked.value ||
    workbenchBusy()
  )
    return
  await preview([routeID.value])
}
async function save(stay = false) {
  const draft = route.value
  if (
    (!needsSave.value && !saveImportReview.value) ||
    saving.value ||
    !draft ||
    !canEditCurrent.value ||
    workbenchBusy() ||
    blocked.value ||
    !draftEditor.value?.validate()
  )
    return
  if (editor.saveImportReview()) return
  return run(async () => {
    const id = routeID.value
    const section = activeSection.value
    const source = copyPreview.value?.source
    const { product: _product, product_id: _productID, ...definition } = draft
    const saved = await admin.send<APIRoute>(id ? 'apis/' + id : 'apis', id ? 'PUT' : 'POST', {
      ...definition,
      path: businessPath(definition.path),
      ...(source && {
        copy_source: { api_id: source.api_id, kind: source.kind, revision: source.revision },
      }),
    })
    if (route.value !== draft) return
    if (source && saved.id && !access.can('apis:read', 'api', saved.id)) {
      await access.refreshPermissions().catch(() => undefined)
      if (!access.can('apis:read', 'api', saved.id)) {
        hideEditor()
        await refresh()
        Message.success({
          content: t('workspace.copySavedWithoutAccess', {
            name: saved.name,
            key: saved.key || saved.id,
          }),
          duration: 8000,
        })
        return
      }
    }
    open(saved, saved.id ?? id, true)
    activeSection.value = stay ? 'api-test' : section
    syncEditorURL()
    await refresh()
    if (status.value === 'ready') resetDependencies()
    Message.success(t('apIs.apiDraftSaved'))
  })
}
useListPosition(() => !!(route.value || plan.value || importOpen.value || testing.value))
</script>

<template>
  <EnableDialog
    v-if="pendingStatus"
    entity="apis"
    :item="pendingStatus"
    :blocked="blocked"
    :changed="workspaceChanged"
    @close="pendingStatus = undefined"
    @saved="statusSaved"
  />
  <TaskTemplate
    v-if="taskOpen"
    ref="taskForm"
    :groups="groupsInContext"
    :services="data.services"
    :blocked="blocked"
    :restricted="restricted"
    @close="closeTask"
    @created="taskCreated"
  />
  <PageView
    :parent="{
      title: importOpen ? t('importCandidates.importAnApiContract') : heading.title,
      href: apiHref(),
      back: closeEditor,
    }"
    layout="editor"
    v-show="!plan"
    v-if="route"
    :title="routeID ? currentApi?.name || t('apiSelection.unavailableApi') : t('apIs.newApi')"
    :load-status="status"
    :load-error="error"
    :reload-busy="busy"
    :reload="routeID ? refresh : undefined"
  >
    <template
      v-if="currentApi"
      #after-title
    >
      <StatusText
        :status="
          currentApi.publication_status === 'unpublished_changes'
            ? 'warning'
            : currentApi.published
              ? 'success'
              : 'normal'
        "
        :text="
          t(
            currentApi.publication_status === 'unpublished_changes'
              ? 'workspace.unpublished'
              : currentApi.published
                ? 'serviceChanges.published'
                : 'serviceRelease.draft',
          )
        "
      />
      <StatusText
        v-if="currentApi.consumer_version"
        :status="currentApi.consumer_version.state === 'deprecated' ? 'warning' : 'normal'"
        :text="
          currentApi.consumer_version.version +
          ' · ' +
          t(
            currentApi.consumer_version.state === 'active'
              ? 'apiVersion.active'
              : currentApi.consumer_version.state === 'deprecated'
                ? 'apiVersion.deprecated'
                : 'apiVersion.retired',
          )
        "
      />
      <StatusText
        v-if="
          currentApi.consumer_version?.state === 'deprecated' &&
          currentApi.consumer_version.sunset_at
        "
        :status="
          Date.parse(currentApi.consumer_version.sunset_at) <= Date.now() ? 'warning' : 'normal'
        "
        :text="
          t(
            Date.parse(currentApi.consumer_version.sunset_at) <= Date.now()
              ? 'apiVersion.sunsetPassed'
              : 'apiVersion.sunsetAt',
          ) +
          ' · ' +
          timestamp(currentApi.consumer_version.sunset_at)
        "
      />
    </template>
    <template #actions>
      <ApiLifecycle
        v-if="currentApi?.consumer_version && access.can('apis:status', 'api', currentApi.id)"
        :key="currentApi.id"
        :api="currentApi.id"
        :version="currentApi.consumer_version"
        :enabled="currentApi.enabled ?? false"
        :blocked="blocked || saving"
        @toggle="
          currentApi &&
          startWorkspace() &&
          toggle(currentApi.id, currentApi.name, !!currentApi.enabled)
        "
        @saved="lifecycleSaved"
      />
      <DependencyExplorer
        v-if="currentApi?.published && access.can('apis:read', 'api', currentApi.id)"
        kind="api"
        :id="currentApi.id"
      />
      <QualityTarget
        v-if="
          currentApi?.published &&
          access.can('apis:read', 'api', currentApi.id) &&
          access.can('logs:read', 'api', currentApi.id)
        "
        :key="'quality' + currentApi.id"
        :api-id="currentApi.id"
        :editable="access.can('apis:write', 'api', currentApi.id)"
      />
      <MigrationImpact
        v-if="
          currentApi?.published &&
          currentApi.consumer_version &&
          access.can('apis:read', 'api', currentApi.id) &&
          access.can('logs:read', 'api', currentApi.id) &&
          access.can('applications:read')
        "
        :key="currentApi.id"
        :api-id="currentApi.id"
      />
      <span
        class="muted"
        role="status"
        v-if="canEditCurrent && activeSection !== 'api-test' && (dirty || routeID)"
        >{{ dirty ? t('workspace.dirty') : t('workspace.saved') }}</span
      >
      <Button
        v-if="canEditCurrent && (activeSection !== 'api-test' || needsSave || saveImportReview)"
        :type="
          activeSection === 'api-test' && showWorkbench && !testProblem ? 'secondary' : 'primary'
        "
        html-type="submit"
        form="api-editor-form"
        :loading="saving && !testingSave"
        :disabled="(!needsSave && !saveImportReview) || saving || workbenchBusy() || blocked"
        >{{ t(saveImportReview ? 'importCandidates.saveReview' : 'apIs.saveDraft') }}</Button
      >
    </template>
    <ApiReadDetails
      v-if="!canEditCurrent && currentApi"
      :api="currentApi"
    />
    <EmptyState v-else-if="!canEditCurrent" />
    <Alert
      v-if="canEditCurrent && actionError"
      type="error"
      role="alert"
      >{{ uiMessage(actionError) }}</Alert
    >
    <Alert
      v-if="canEditCurrent && blocked"
      type="warning"
      role="status"
      >{{ t(workspaceChanged ? 'pageView.recordChanged' : 'pageView.writeUnavailable') }}
      <Button
        v-if="status !== 'ready'"
        :disabled="busy"
        @click="refresh"
        >{{ t('oneTimeRecovery.retryRefresh') }}</Button
      ></Alert
    >
    <ApiDraftEditor
      v-if="canEditCurrent"
      ref="draftEditor"
      :api-id="routeID"
      :route="route"
      :bindings="copyPreview ? copyBindings : data"
      :blocked="blocked || saving"
      :invalid-quantity="invalidQuantity"
      :review="importReview"
      :copy-preview="copyPreview"
      v-model:section="activeSection"
      @save="save()"
    />
    <section
      v-if="canEditCurrent"
      v-show="activeSection === 'api-test'"
      id="api-test"
      class="api-test"
    >
      <p v-if="saveImportReview">{{ t('importCandidates.createBeforeTest') }}</p>
      <template v-else>
        <div
          v-if="testProblem"
          class="panel padded review-row"
          role="alert"
        >
          <span>{{ testProblem }}</span>
          <Button
            v-if="missingTargets.length"
            @click="activeSection = 'api-request'"
            >{{ t('workspace.forward') }}</Button
          >
        </div>
        <Alert
          v-if="testServiceError"
          type="error"
          role="alert"
        >
          {{ uiMessage(testServiceError) }}
          <template #action
            ><Button @click="testDetails.refresh()">{{ t('pageView.retryPage') }}</Button></template
          >
        </Alert>
        <TestWorkbench
          v-if="showWorkbench && testRoute"
          ref="embeddedWorkbench"
          :route="testRoute"
          :service="testService"
          :blocked="blocked || !!testProblem || testServiceBlocked"
          :locked="saving"
          :prepare="needsSave ? prepareTest : undefined"
          :saving="testingSave"
          :last-evidence="currentApi?.test_evidence"
          @evidence="refreshEvidence"
          embedded
        >
          <template #status>
            <TestEvidence
              v-if="!testProblem"
              :evidence="currentApi?.test_evidence"
              :notice="needsSave ? publishProblem : ''"
              :release-hint="needsSave ? '' : publishProblem || t('apiTesting.reviewRequired')"
            />
          </template>
          <template #release>
            <Button
              v-if="publishAllowed && !publishProblem && !testProblem"
              :disabled="blocked || saving || workbenchBusy()"
              :loading="saving && !testingSave"
              @click="reviewSaved"
              >{{ t('workspace.preview') }}</Button
            >
          </template>
        </TestWorkbench>
        <div
          v-else
          class="panel padded review-row"
        >
          <span
            >{{ t(routeID ? 'workspace.noTestPermission' : 'workspace.saveBeforeTestPermission') }}
            {{ publishProblem }}</span
          >
          <Button
            v-if="publishAllowed && !publishProblem && !testProblem"
            type="primary"
            :disabled="blocked || saving"
            @click="reviewSaved"
            >{{ t('workspace.preview') }}</Button
          >
        </div>
      </template>
    </section>
  </PageView>

  <ImportCandidates
    v-show="!route"
    v-if="importOpen"
    ref="importForm"
    :groups="groupsInContext"
    :services="data.services"
    :blocked="blocked"
    :load-status="status"
    :load-error="error"
    :reload-busy="busy"
    :reload="refresh"
    @review="review"
    @created="importCreated"
    @close="closeImport"
  />

  <TestWorkbench
    v-else-if="testing && canTestAPI(testing.id)"
    ref="standaloneWorkbench"
    :key="testing.id"
    :route="testing"
    :last-evidence="testing.test_evidence"
    @evidence="refreshEvidence"
    :service="testService"
    :blocked="blocked || testServiceBlocked"
    :load-status="status"
    :load-error="error || testServiceError"
    :reload-busy="busy || testServiceBusy"
    :reload="refresh"
    @close="closeTest"
  >
    <template #status>
      <TestEvidence
        v-if="testing.test_evidence"
        :evidence="testing.test_evidence"
      />
    </template>
  </TestWorkbench>

  <PageView
    layout="list"
    v-else-if="!route && !plan"
    :title="heading.title"
    :load-status="listStatus"
    :load-error="error || directoryError"
    :reload-busy="listBusy"
    :reload="refresh"
    :error="actionError"
  >
    <template #actions>
      <Dropdown
        v-if="entries.length || hasFilters || (access.can('apis:write') && canSelectBinding)"
        trigger="click"
        position="br"
      >
        <Button :disabled="status !== 'ready'">{{ t('apIs.more') }}</Button>
        <template #content>
          <Doption
            v-if="access.isAdmin() && canSelectBinding"
            @click="routeStarter?.start()"
            >{{ t('routeTemplate.useTemplate') }}</Doption
          >
          <Doption
            v-if="access.isAdmin() && canSelectBinding"
            @click="startWorkspace() && (importOpen = true)"
            >{{ t('apIs.importApi') }}</Doption
          >
          <Doption
            v-if="access.can('apis:write') && canSelectBinding"
            @click="startWorkspace() && (taskOpen = true)"
            >{{ t('task.template') }}</Doption
          >
          <Doption
            v-if="entries.length || hasFilters"
            @click="dependencyExplorer?.show()"
            >{{ t('inventory.global') }}</Doption
          >
        </template>
      </Dropdown>
      <Button
        v-if="access.isAdmin() && canSelectBinding"
        type="primary"
        :disabled="status !== 'ready'"
        @click="open()"
        ><template #icon><IconPlus /></template>{{ t('apIs.newApi') }}</Button
      >
    </template>
    <ProductPrerequisite v-if="access.isAdmin() && !products.length && !canSelectBinding" />
    <Alert
      v-else-if="access.isAdmin() && productsStatus === 'ready' && !canSelectBinding"
      type="info"
    >
      {{ t(groupsInContext.length ? 'setup.serviceRequired' : 'setup.groupRequired') }}
      <template #action>
        <Button
          :href="productHref(groupsInContext.length ? 'services' : 'api-groups', selectedProduct)"
        >
          {{ t(groupsInContext.length ? 'console.services' : 'console.apiGroups') }}
        </Button>
      </template>
    </Alert>
    <Alert
      v-if="linkedAPIID && status === 'ready'"
      type="warning"
    >
      {{ t('apiSelection.unavailableApi') }}
      <Button
        type="text"
        @click="emit('navigate', 'apis', apiParams())"
      >
        {{ t('importCandidates.backToApis') }}
      </Button>
    </Alert>
    <section
      v-if="
        entries.length ||
        products.length ||
        selectedProduct ||
        canSelectBinding ||
        !access.isAdmin() ||
        hasFilters
      "
      class="panel list-surface"
    >
      <div
        v-if="serviceFilter"
        class="action-row api-service-filter"
      >
        <span>{{ t('routeForm.service') }} · {{ filterServiceName || '-' }}</span>
        <Button
          type="text"
          @click="emit('navigate', 'apis', apiParams('', ''))"
          >{{
            t('callLogs.removeFilter', { name: filterServiceName || t('routeForm.service') })
          }}</Button
        >
      </div>
      <SearchForm
        :loading="directoryBusy"
        @search="applyFilters"
      >
        <ProductFilter class="list-toolbar__field" />
        <template #query>
          <Input
            v-model="draftSearch"
            allow-clear
            :placeholder="t('apiUx.searchPlaceholder')"
            :input-attrs="{ 'aria-label': t('apiUx.search') }"
          />
        </template>
        <template #query-actions>
          <Button
            :aria-expanded="advancedFilters"
            aria-controls="api-list-filters"
            @click="advancedFilters = !advancedFilters"
          >
            {{ t(advancedFilters ? 'callLogs.collapse' : 'callLogs.advanced') }}
            <span v-if="activeFilterCount">({{ activeFilterCount }})</span>
          </Button>
        </template>
        <template #criteria>
          <div
            id="api-list-filters"
            v-show="advancedFilters"
            class="api-list-filters"
          >
            <Select
              class="list-toolbar__field"
              v-model="draftFilters.method"
              allow-clear
              :placeholder="t('apIs.allMethods')"
              :aria-label="t('apIs.filterByMethod')"
              :options="['GET', 'POST', 'PUT', 'PATCH', 'DELETE']"
            />
            <Select
              class="list-toolbar__field"
              v-model="draftFilters.group"
              allow-clear
              :placeholder="t('apIs.allGroups')"
              :aria-label="t('apIs.filterByGroup')"
              :options="groupsInContext.map((row) => ({ label: productLabel(row), value: row.id }))"
            />
            <Select
              class="list-toolbar__field"
              v-model="draftFilters.publication"
              allow-clear
              :placeholder="t('apIs.allReleases')"
              :aria-label="t('apIs.filterByRelease')"
              :options="[
                { label: t('serviceChanges.published'), value: 'published' },
                { label: t('serviceRelease.draft'), value: 'draft' },
                { label: t('workspace.unpublished'), value: 'unpublished_changes' },
              ]"
            />
          </div>
        </template>
      </SearchForm>
      <ApiDirectoryRows
        v-if="entries.length"
        :rows="entries"
        :blocked="listStatus !== 'ready' || saving"
        :href="(row) => apiHref(row.id)"
        :can-test="(row) => canTestAPI(row.id)"
        :can-copy="canCopy"
        @test="startTest"
        @copy="copy"
        @preview="(row) => preview([row.id])"
        @toggle="(row) => startWorkspace() && toggle(row.id, row.name, row.enabled)"
      />
      <EmptyState v-else>
        <Button
          v-if="hasFilters"
          @click="clearFilters"
          >{{ t('apiUx.clearFilters') }}</Button
        >
      </EmptyState>
      <nav
        v-if="batch > 1 || directoryPage.next_cursor"
        class="api-directory-pagination"
        :aria-label="t('dataTable.pageNumber', { page: batch })"
      >
        <Button
          :disabled="batch === 1 || directoryBusy"
          @click="directory.previous"
          >{{ t('dataTable.previous') }}</Button
        >
        <span>{{ t('dataTable.pageNumber', { page: batch }) }}</span>
        <Button
          :disabled="!directoryPage.next_cursor || directoryStatus !== 'ready'"
          @click="directory.next"
          >{{ t('dataTable.next') }}</Button
        >
      </nav>
    </section>
    <template #dialogs>
      <DependencyExplorer
        v-if="entries.length || hasFilters"
        ref="dependencyExplorer"
        kind="global"
        hide-trigger
      />
      <RouteStarter
        v-if="access.isAdmin() && canSelectBinding"
        ref="routeStarter"
        :disabled="status !== 'ready'"
        :groups="groupsInContext"
        :services="data.services"
        @create="openTemplate"
      />
    </template>
  </PageView>
  <PageView
    v-if="plan"
    :parent="{
      title: route?.name || heading.title,
      resourceHref: routeID ? apiHref() : undefined,
      href: apiHref(routeID),
      back: closePlan,
    }"
    layout="editor"
    :title="t('apiTesting.preview')"
    :load-status="status"
    :load-error="error"
    :error="actionError || plan.validation_error"
  >
    <section class="panel padded publish-review">
      <div class="review-row">
        <h2>
          {{
            plan.active_version
              ? t('versions.compareToActive', { id: plan.active_version })
              : t('versions.compareToEmpty')
          }}
        </h2>
        <span class="muted">{{
          t('apiTesting.validUntil', { time: timestamp(plan.expires_at) })
        }}</span>
      </div>
      <p v-if="!changes.length">{{ t('apiTesting.unchanged') }}</p>
      <div
        v-for="row in changes"
        :key="row.id"
        class="change"
      >
        <div class="action-row">
          <Tag :color="row.kind === 'removed' ? 'red' : row.kind === 'added' ? 'green' : 'blue'">{{
            t(
              row.kind === 'added'
                ? 'versions.added'
                : row.kind === 'removed'
                  ? 'versions.removed'
                  : 'versions.changed',
            )
          }}</Tag>
          <span>{{ row.name }}</span>
          <HttpMethod :method="row.method" /><code>{{ row.path }}</code>
        </div>
        <p v-if="versionDecisions.has(row.id)">{{ versionDecisionLabel(row.id) }}</p>
        <p v-if="row.fields?.length">{{ t('apiTesting.fields') }} · {{ row.fields.join(', ') }}</p>
        <p v-if="row.affected_applications !== undefined">
          {{ t('apiTesting.affected', { count: row.affected_applications }) }}
        </p>
        <p v-if="row.exposed_fields?.length">
          {{ t('versions.newPublicResponseFields') }} · {{ row.exposed_fields.join(', ') }}
        </p>
        <Alert
          v-for="warning in row.warnings"
          :key="warning"
          type="warning"
          >{{ warning }}</Alert
        >
      </div>
      <template
        v-for="candidate in plan.candidates"
        :key="candidate.api_id"
      >
        <Alert
          v-if="candidate.definition.public_request.raw"
          type="warning"
          >{{ candidate.name }} · {{ t('raw.requestBoundary') }}</Alert
        >
        <Alert
          v-if="candidate.definition.public_response.raw"
          type="warning"
          >{{ candidate.name }} · {{ t('raw.responseBoundary') }}</Alert
        >
      </template>
      <EffectiveGovernanceView
        :policies="plan.effective_governance"
        :names="
          Object.fromEntries(
            [...entries, ...(currentApi ? [currentApi] : [])].map((a) => [a.id, a.name]),
          )
        "
      />
      <CandidateReview
        v-if="access.can('apis:simulate') || !plan.candidates.length"
        ref="reviewPanel"
        :key="plan.id"
        v-model="reviewRevision"
        :plan="plan"
        :blocked="blocked || expired || saving || !!plan.validation_error"
        external-action
      />
      <label class="release-note"
        >{{ t('workspace.releaseNote')
        }}<Textarea
          v-model="releaseNote"
          :placeholder="t('apiBundles.releaseNoteExample')"
          :auto-size="{ minRows: 2, maxRows: 6 }"
          :textarea-attrs="{ 'aria-label': t('workspace.releaseNote') }"
          :error="noteTooLong"
          :disabled="saving"
        />
        <span
          v-if="noteTooLong"
          class="error-notice"
          >{{ t('versions.noteLimit') }}</span
        >
      </label>
    </section>
    <template #footer>
      <div class="review-row">
        <span role="status">{{ reviewHint }}</span>
        <div class="action-row">
          <Button
            @click="closePlan"
            :disabled="saving || reviewPanel?.isBusy()"
            >{{ t('common.cancel') }}</Button
          >
          <Button
            v-if="expired && !blocked"
            type="primary"
            :disabled="reviewPanel?.isBusy()"
            :loading="saving"
            @click="regenerate"
            >{{ t('versions.regenerate') }}</Button
          >
          <Button
            v-else-if="!reviewRevision && access.can('releases:review')"
            type="primary"
            :disabled="
              blocked ||
              expired ||
              !reviewPanel?.canReview ||
              !!plan.validation_error ||
              reviewPanel?.isBusy()
            "
            @click="reviewPanel?.review()"
            >{{ t(plan.candidates.length ? 'review.confirm' : 'review.impact') }}</Button
          >
          <Button
            v-else-if="reviewRevision && access.can('releases:publish')"
            type="primary"
            :disabled="
              blocked || expired || noteTooLong || reviewPanel?.isBusy() || !!plan.validation_error
            "
            :loading="saving"
            @click="publish"
            >{{
              t(
                plan.api_versions?.some((entry) => entry.version !== entry.previous_version)
                  ? 'apiVersion.publishAndEnable'
                  : 'console.publishRelease',
              )
            }}</Button
          >
        </div>
      </div>
    </template>
    <template #dialogs
      ><MockRecovery
        v-if="recoveryMock"
        :mock="recoveryMock"
        @close="closeRecoveryMock"
    /></template>
  </PageView>
</template>

<style scoped>
.api-service-filter {
  padding: 8px 16px 0;
}
.api-list-filters {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}
.api-directory-pagination {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: end;
  gap: 8px;
  margin-top: 16px;
}
.api-test {
  display: grid;
  gap: 12px;
  grid-template-columns: minmax(0, 1fr);
}
.review-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
.publish-review,
.change,
.release-note {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.publish-review {
  gap: 20px;
}
.change {
  padding-block: 12px;
  border-block: 1px solid var(--color-border-2);
}
.release-note {
  max-width: 760px;
}
</style>
