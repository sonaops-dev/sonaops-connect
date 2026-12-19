<script setup lang="ts">
import DependencyExplorer from '../DependencyExplorer.vue'
import ProductPrerequisite from '../ProductPrerequisite.vue'
import StatusText from '../../../shared/src/StatusText.vue'
import { provideLimitValidation } from '../../../shared/src/limitValidation'
import { confirmDiscard } from '../../../shared/src/decision'
import SuggestKey from '../SuggestKey.vue'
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
  Select,
  Table,
  Tag,
  Textarea,
} from '@arco-design/web-vue'
import { timestamp, type TestEvidence as EvidenceRecord } from '../../../shared/src/api'
import { IconPlus } from '@arco-design/web-vue/es/icon'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { captureWorkspacePosition, useListPosition } from '../../../shared/src/workspaceScroll'
import PageView from '../../../shared/src/PageView.vue'
import { listColumnPresentation, useDesktopColumns } from '../../../shared/src/useDesktopColumns'
import CopyButton from '../../../shared/src/CopyButton.vue'
import TablePagination from '../../../shared/src/TablePagination.vue'
import TableActions from '../../../shared/src/TableActions.vue'
import TableScrollRegion from '../../../shared/src/TableScrollRegion.vue'
import type {
  APIRoute,
  EffectiveGovernance,
  Projection,
  RequestSpec,
  ReviewablePlan,
  Schema,
} from '../../../shared/src/api'
import { useAction, usePageData } from '../../../shared/src/pageData'
import type { PageHeading } from '../../../shared/src/pageData'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import EnableDialog from '../EnableDialog.vue'
import { missingServiceTargets } from '../api/editor'
import { newRoute } from '../api/routeTemplates'
import RouteStarter from '../api/RouteStarter.vue'
import QualityTarget from '../api/QualityTarget.vue'
import MigrationImpact from '../api/MigrationImpact.vue'
import RouteForm from '../RouteForm.vue'
import TaskTemplate from '../api/TaskTemplate.vue'
import ImportCandidates from '../api/ImportCandidates.vue'
import CandidateReview from '../api/CandidateReview.vue'
import MockRecovery from '../api/MockRecovery.vue'
import EffectiveGovernanceView from '../api/EffectiveGovernance.vue'
import TestEvidence from '../api/TestEvidence.vue'
import TestWorkbench from '../api/TestWorkbench.vue'
import { admin } from '../consoleAPI'
import type { Group, Service, ServiceChoice, WorkbenchService } from '../consoleAPI'
import { useEnable } from '../useEnable'
import { acceptsService, productLabel, useProducts } from '../products'

const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
const emit = defineEmits<{ navigate: [page: string, params: URLSearchParams, replace?: boolean] }>()
const linkedAPIID = computed(() => props.params.get('id') || '')
const serviceFilter = computed(() => props.params.get('service') || '')

function apiParams(id = '', service = serviceFilter.value) {
  const params = new URLSearchParams()
  if (id) params.set('id', id)
  if (service) params.set('service', service)
  return params
}

const access = useConsoleAccess()
const { data: products, status: productsStatus, selectedProduct } = useProducts()
const { data, busy, error, status, refresh } = usePageData(
  async () => {
    const [apis, groups, services] = await Promise.all([
      admin.list<APIRoute & { id: string }>('apis'),
      access.can('api-groups:read') ? admin.list<Group>('api-groups') : Promise.resolve([]),
      access.can('services:read') ? admin.list<Service>('services') : Promise.resolve([]),
    ])
    const knownGroups: Group[] = groups.length
      ? groups
      : [
          ...new Map(
            apis.map((api) => [
              api.group_id,
              {
                id: api.group_id,
                name: api.group || t('apiTesting.missingGroup'),
                description: '',
                product_id: api.product_id ?? '',
                product: api.product,
                key: api.group_key,
              },
            ]),
          ).values(),
        ]
    const knownServices: ServiceChoice[] = services.length
      ? services
      : [
          ...new Map(
            apis.map((api) => [
              api.service_id,
              {
                id: api.service_id,
                name: api.service || t('apiTesting.missingService'),
                enabled: true,
              },
            ]),
          ).values(),
        ]
    const serviceReferences: Record<string, Set<string>> = Object.fromEntries(
      services.map((service) => [
        service.id,
        new Set(service.referenced_apis.map((api) => api.id)),
      ]),
    )
    return {
      apis,
      groups: knownGroups,
      services: knownServices,
      serviceDetails: services,
      serviceReferences,
    }
  },
  { apis: [], groups: [], services: [], serviceDetails: [], serviceReferences: {} },
)

providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const route = ref<APIRoute>()
const routeID = ref('')
const importOpen = ref(false)
const taskOpen = ref(false)
type DraftForm = {
  hasChanges: () => boolean
  dependencies: () => { group: string; service: string }
}
const importForm = ref<DraftForm>()
const taskForm = ref<DraftForm>()
const warnings = ref<string[]>([])
const saveImportReview = ref<(route: APIRoute) => void>()
const importedResponse = ref<{ schema: Schema; mapping: Projection }>()
const importedRequest = ref<{ request: RequestSpec; bindings: APIRoute['bindings'] }>()
const testingID = ref('')
const testing = computed(() => data.value.apis.find((api) => api.id === testingID.value))

function canTestAPI(id?: string) {
  return !!id && (access.can('apis:simulate', 'api', id) || access.can('apis:test', 'api', id))
}

function serviceForTest(id?: string): WorkbenchService | undefined {
  if (!id || !access.can('services:read', 'service', id)) return
  const service = data.value.serviceDetails.find((item) => item.id === id)
  if (!service) return
  const result: WorkbenchService = {
    name: service.name,
    enabled: service.enabled,
    applied: service.published_config,
  }
  if (service.pending_changes && access.can('services:test', 'service', id)) {
    const {
      authentication,
      caller_identity,
      client_tls,
      governance,
      identifier,
      scheme,
      nodes,
      balance,
      health_interval_ms,
      health_timeout_ms,
      unhealthy_threshold,
      healthy_threshold,
      allow_cidrs,
      health_path,
      breaker_failures,
      breaker_cooldown_ms,
    } = service
    result.pending = {
      authentication,
      caller_identity,
      client_tls,
      governance,
      identifier,
      scheme,
      nodes,
      balance,
      health_interval_ms,
      health_timeout_ms,
      unhealthy_threshold,
      healthy_threshold,
      allow_cidrs,
      health_path,
      breaker_failures,
      breaker_cooldown_ms,
    }
    result.pendingGeneration = service.draft_generation
  }
  return result
}

const standaloneTestService = computed(() => serviceForTest(testing.value?.service_id))

const restricted = computed(() => !['ready', 'refreshing', 'stale'].includes(status.value))
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)
const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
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
const emptyFilters = { method: '', group: '', publication: '' }
const draftFilters = ref({ ...emptyFilters })
const appliedFilters = ref({ ...emptyFilters })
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
const reviewRevision = ref<string>()
type RouteChange = {
  id: string
  name: string
  method: string
  path: string
  fields?: string[]
  warnings?: string[]
  exposed_fields?: string[]
  affected_applications?: number
}
const plan = ref<
  ReviewablePlan & {
    id: string
    revision: string
    active_version: number
    effective_governance: Record<string, EffectiveGovernance>
    added: RouteChange[]
    changed: RouteChange[]
    removed: RouteChange[]
    validation_error?: string
    expires_at: string
  }
>()
const changes = computed(() => {
  const current = plan.value
  if (!current) return []
  return (['added', 'changed', 'removed'] as const).flatMap((kind) =>
    current[kind].map((row) => ({ ...row, kind })),
  )
})
const releaseNote = ref('')
const noteTooLong = computed(() => new TextEncoder().encode(releaseNote.value).byteLength > 500)
const expired = ref(false)
watch(plan, (value, _, onCleanup) => {
  expired.value = false
  if (!value) return
  const timer = window.setTimeout(
    () => (expired.value = true),
    Math.max(0, Date.parse(value.expires_at) - Date.now()),
  )
  onCleanup(() => window.clearTimeout(timer))
})

const planIds = ref<string[]>([])
const dependencySnapshot = ref<Record<string, string>>({})
const dependencies = computed(() => {
  const keys = new Set<string>()
  const add = (kind: string, id?: string) => {
    if (id) keys.add(kind + ':' + id)
  }
  const addRoute = (item?: APIRoute) => {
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
    addRoute(data.value.apis.find((item) => item.id === id))
  }
  add('api', pendingStatus.value?.id)
  for (const form of [importForm.value, taskForm.value]) {
    const item = form?.dependencies()
    add('group', item?.group)
    add('service', item?.service)
  }
  return [...keys].sort()
})
function signature(key: string) {
  const separator = key.indexOf(':')
  const kind = key.slice(0, separator)
  const id = key.slice(separator + 1)
  if (kind === 'api') {
    const api = data.value.apis.find((item) => item.id === id)
    if (!api) return 'null'
    return JSON.stringify([api.generation, api.revision, api.enabled, api.publication_status])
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
const reviewPanel = ref<{
  canReview: boolean
  review: () => void
  hasWork: () => boolean
  isBusy: () => boolean
  getMock: () => { url: string; token: string; method: string; expires_at: string } | undefined
  clearMock: () => void
}>()
const recoveryMock = ref<{ url: string; token: string; method: string; expires_at: string }>()
watch(
  status,
  (value) => {
    if (value === 'unauthenticated' || value === 'forbidden')
      recoveryMock.value = reviewPanel.value?.getMock()
    else if (value === 'ready') recoveryMock.value = undefined
  },
  { flush: 'sync' },
)
const reviewHint = computed(() => {
  if (expired.value) return t('versions.expired')
  if (blocked.value)
    return t(workspaceChanged.value ? 'pageView.recordChanged' : 'pageView.writeUnavailable')
  if (plan.value?.validation_error) return plan.value.validation_error
  if (!access.can('releases:review')) return t('versions.reviewRestricted')
  if (reviewRevision.value)
    return access.can('releases:publish') ? t('apiTesting.ready') : t('versions.publishRestricted')
  if (plan.value?.candidates.length && !access.can('apis:simulate'))
    return t('apiTesting.noCandidatePermission')
  if (plan.value?.candidates.length && !reviewPanel.value?.canReview)
    return t('apiTesting.needSuccess')
  return t('apiTesting.verifyImpact')
})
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
async function canClosePlan() {
  if (saving.value || reviewPanel.value?.isBusy()) return false
  return (
    (!reviewPanel.value?.hasWork() && !releaseNote.value.trim()) ||
    (await confirmDiscard(t('versions.discardReview')))
  )
}
let returnFromPlan: ReturnType<typeof captureWorkspacePosition> | undefined
function clearPlan() {
  plan.value = undefined
  planIds.value = []
  releaseNote.value = ''
  reviewRevision.value = undefined
  actionError.value = ''
  returnFromPlan?.restore()
  returnFromPlan = undefined
}
async function closePlan() {
  if (await canClosePlan()) {
    clearPlan()
  }
}
function closeRecoveryMock() {
  reviewPanel.value?.clearMock()
  recoveryMock.value = undefined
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
  planIds.value = [...ids]
  await run(async () => {
    const next = await admin.send<NonNullable<typeof plan.value>>('publish/plan', 'POST', {
      api_ids: ids,
    })
    if (route.value) returnFromPlan ??= captureWorkspacePosition()
    reviewRevision.value = undefined
    plan.value = next
    returnFromPlan?.reset()
    releaseNote.value = ''
  })
  if (!plan.value) planIds.value = []
}
async function publish() {
  if (
    blocked.value ||
    reviewPanel.value?.isBusy() ||
    !plan.value ||
    expired.value ||
    noteTooLong.value ||
    plan.value.validation_error ||
    !reviewRevision.value
  )
    return
  return run(async () => {
    await admin.send('change-sets/' + plan.value!.id + '/publish', 'POST', {
      revision: reviewRevision.value,
      note: releaseNote.value,
    })
    clearPlan()
    await refresh()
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
const currentPage = ref(1)
const filterServiceName = computed(
  () => data.value.services.find((service) => service.id === serviceFilter.value)?.name,
)
const entries = computed(() => {
  const id = serviceFilter.value
  const referenced = data.value.serviceReferences[id]
  return data.value.apis.filter(
    (row) =>
      (!selectedProduct.value || row.product_id === selectedProduct.value) &&
      (!id || row.service_id === id || referenced?.has(row.id)) &&
      matches([row.name, row.path, row.group, row.product, row.method]) &&
      (!appliedFilters.value.method || row.method === appliedFilters.value.method) &&
      (!appliedFilters.value.group || row.group_id === appliedFilters.value.group) &&
      (!appliedFilters.value.publication ||
        row.publication_status === appliedFilters.value.publication),
  )
})
watch([search, appliedFilters, serviceFilter, selectedProduct], () => {
  currentPage.value = 1
})
const pageSize = ref(10)
const pageCount = computed(() => Math.max(1, Math.ceil(entries.value.length / pageSize.value)))
watch(pageCount, (count) => {
  currentPage.value = Math.min(currentPage.value, count)
})
const pageEntries = computed(() =>
  entries.value.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value),
)
const desktopColumns = useDesktopColumns()
const resizedColumns = ref<Record<string, number>>({})
function resizeColumn(key: string, width: number) {
  resizedColumns.value[key] = width
}

const columns = computed(() =>
  [
    {
      title: t('common.name'),
      dataIndex: 'name',
      slotName: 'name',
      width: 220,
      minWidth: 160,
    },
    { title: t('callLogs.method'), dataIndex: 'method', slotName: 'method', width: 106 },
    {
      title: t('routeForm.publicPath'),
      dataIndex: 'path',
      slotName: 'path',
      width: 260,
      minWidth: 180,
    },
    {
      title: t('apIs.group'),
      dataIndex: 'group',
      slotName: 'group',
      width: 150,
      minWidth: 100,
    },
    {
      title: t('apIs.release'),
      dataIndex: 'published',
      slotName: 'release',
      width: 120,
      minWidth: 100,
    },
    {
      title: t('apIs.availability'),
      dataIndex: 'enabled',
      slotName: 'availability',
      width: 130,
      minWidth: 110,
    },
    {
      title: t('apIs.rateLimit'),
      dataIndex: 'rate_per_minute',
      slotName: 'rate',
      width: 150,
      minWidth: 120,
    },
    {
      title: t('common.actions'),
      dataIndex: 'actions',
      slotName: 'actions',
      width: 184,
      minWidth: 184,
      fixed: desktopColumns.value ? ('right' as const) : undefined,
    },
  ].map((column) => ({
    ...column,
    ...listColumnPresentation(column.dataIndex === 'actions'),
    tooltip: !['actions', 'path'].includes(column.dataIndex),
  })),
)
const tableScroll = computed(() => ({
  x: '100%',
  minWidth: columns.value.reduce(
    (total, column) => total + (resizedColumns.value[column.dataIndex ?? ''] ?? column.width),
    0,
  ),
}))
const invalidQuantity = provideLimitValidation()
const initialRoute = ref('')
const sectionParam = computed(() => {
  const value = props.params.get('section')
  return value && ['api-request', 'api-response', 'api-policy', 'api-test'].includes(value)
    ? value
    : 'api-base'
})
const activeSection = ref('api-base')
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
const dirty = computed(
  () =>
    !!route.value && (invalidQuantity.value || JSON.stringify(route.value) !== initialRoute.value),
)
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
  route.value = undefined
  if (linkedAPIID.value) emit('navigate', 'apis', apiParams())
}
async function closeEditor() {
  if (!saving.value && !workbenchBusy() && (await confirmEditorLeave())) hideEditor()
}
async function closeTest() {
  if (!workbenchBusy() && (await confirmEditorLeave())) testingID.value = ''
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

function editableRoute(row: APIRoute): APIRoute {
  const {
    id: _id,
    enabled: _enabled,
    published: _published,
    publication_status: _status,
    validation_error: _validation,
    test_evidence: _evidence,
    product: _product,
    product_id: _productID,
    published_product_id: _publishedProductID,
    published_product: _publishedProduct,
    published_group_id: _publishedGroupID,
    published_group: _publishedGroup,
    group: _group,
    group_key: _groupKey,
    service: _service,
    ...spec
  } = row
  const draft: APIRoute = {
    ...JSON.parse(JSON.stringify(spec)),
  }
  draft.bindings ??= []
  draft.outcome.errors ??= []
  return draft
}

function open(row?: APIRoute, id = row?.id ?? '', afterSave = false) {
  if (afterSave) resetDependencies()
  else if (!startWorkspace()) return
  activeSection.value = id && id === linkedAPIID.value ? sectionParam.value : 'api-base'
  invalidFields.value = []
  actionError.value = ''
  warnings.value = []
  saveImportReview.value = undefined
  importedResponse.value = undefined
  importedRequest.value = undefined
  routeID.value = id
  route.value = row ? editableRoute(row) : newRoute()
  if (!row && groupsInContext.value.length === 1) route.value.group_id = groupsInContext.value[0].id
  initialRoute.value = JSON.stringify(route.value)
  return route.value
}

watch(
  [linkedAPIID, serviceFilter, status],
  ([id, service, loadStatus], [previous, previousService]) => {
    if ((id !== previous && id !== routeID.value) || service !== previousService) {
      route.value = undefined
      routeID.value = ''
      if (id) {
        testingID.value = ''
        importOpen.value = false
        taskOpen.value = false
        plan.value = undefined
        planIds.value = []
        pendingStatus.value = undefined
      }
    }
    if (!id || loadStatus !== 'ready' || route.value || saving.value) return
    const entry = data.value.apis.find((api) => api.id === id)
    if (entry && access.can('apis:read', 'api', id)) open(entry)
  },
  { immediate: true },
)
function copy(row: APIRoute) {
  const draft = open(row, '')
  if (!draft) return
  delete draft.key
  delete draft.revision
  delete draft.generation
  draft.name += ' (copy)'
  initialRoute.value = ''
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
  saveImportReview.value = saveReview
  warnings.value = notices
  if (firstReview && imported.request_mode === 'transform' && !imported.public_request.raw) {
    importedRequest.value = { request: imported.public_request, bindings: imported.bindings }
    imported.public_request = { format: 'none' }
    imported.bindings = []
  }
  const response = imported.public_response
  if (firstReview && response.format === 'json' && response.schema && response.mapping) {
    importedResponse.value = { schema: response.schema, mapping: response.mapping }
    imported.public_response = { mode: 'single', format: 'json', status: response.status }
  }
  initialRoute.value = JSON.stringify(imported)
}

const currentApi = computed(() => data.value.apis.find((api) => api.id === routeID.value))
const editorTestService = computed(() => serviceForTest(route.value?.service_id))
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
function recordEvidence(id: string, record: EvidenceRecord) {
  data.value = {
    ...data.value,
    apis: data.value.apis.map((api) => (api.id === id ? { ...api, test_evidence: record } : api)),
  }
}

const canEditCurrent = computed(
  () => !routeID.value || access.can('apis:write', 'api', routeID.value),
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
  if (editorTestService.value && !editorTestService.value.enabled)
    return t('apiTesting.serviceDisabled')
  if (editorTestService.value && !editorTestService.value.applied)
    return t('apiTesting.pendingService')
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
const editorForm = ref<HTMLFormElement>()
watch(
  editorForm,
  (form, _, cleanup) => {
    const body = form?.closest<HTMLElement>('.page-view__body')
    const nav = form?.querySelector('nav')
    if (!body || !nav || !form) return
    function measure() {
      if (!body || !nav || !form) return
      const box = body.getBoundingClientRect()
      form.style.setProperty('--panel-top', box.top + nav.getBoundingClientRect().height + 'px')
      form.style.setProperty('--panel-right', Math.max(0, innerWidth - box.right) + 'px')
    }
    const observer = new ResizeObserver(measure)
    observer.observe(body)
    observer.observe(nav)
    window.addEventListener('resize', measure)
    cleanup(() => {
      observer.disconnect()
      window.removeEventListener('resize', measure)
    })
  },
  { flush: 'post' },
)
const invalidFields = ref<{ label: string; field: HTMLElement; section: string }[]>([])

async function focusField(error: (typeof invalidFields.value)[number]) {
  activeSection.value = error.section
  void nextTick(async () => {
    error.field.dispatchEvent(new Event('reveal-field', { bubbles: true }))
    await nextTick()
    for (
      let details = error.field.closest('details');
      details;
      details = details.parentElement?.closest('details') ?? null
    ) {
      details.open = true
    }
    const target =
      error.field.querySelector<HTMLElement>('input:not([disabled]),textarea,[tabindex]') ??
      error.field
    target.focus({ preventScroll: true })
    error.field.scrollIntoView({ block: 'center' })
  })
}

function validateEditor(draft: APIRoute, moveFocus = true) {
  const form = editorForm.value
  if (!form) return true
  const fields: typeof invalidFields.value = []
  for (const field of form.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>(
    'input:invalid, textarea:invalid',
  )) {
    const section = field.closest('[id^="api-"]:is(section, #api-response)')?.id
    if (!section || field.closest('.arco-modal')) continue
    const label =
      field.getAttribute('aria-label') ??
      field.labels?.[0]?.textContent?.trim() ??
      t('forms.enterText')
    fields.push({
      label,
      field,
      section:
        section === 'api-outcomes'
          ? 'api-response'
          : section === 'api-bindings'
            ? 'api-request'
            : section,
    })
  }
  for (const [empty, label] of [
    [!draft.group_id, t('routeForm.apiGroup')],
    [!draft.service_id, t('routeForm.service')],
  ] as const) {
    if (!empty) continue
    const field = [...form.querySelectorAll<HTMLElement>('[aria-label]')].find(
      (item) => item.getAttribute('aria-label') === label,
    )
    if (field)
      fields.push({
        label,
        field,
        section: 'api-base',
      })
  }
  invalidFields.value = fields
  if (fields.length && moveFocus) void focusField(fields[0])
  return !fields.length
}

watch(
  [route, invalidQuantity],
  ([draft]) => {
    if (draft && invalidFields.value.length) validateEditor(draft, false)
  },
  { deep: true, flush: 'post' },
)

async function save(stay = false) {
  const draft = route.value
  if (
    (!needsSave.value && !saveImportReview.value) ||
    saving.value ||
    !draft ||
    !canEditCurrent.value ||
    workbenchBusy() ||
    blocked.value ||
    !validateEditor(draft)
  )
    return
  if (saveImportReview.value) {
    saveImportReview.value(draft)
    saveImportReview.value = undefined
    route.value = undefined
    return
  }
  return run(async () => {
    const id = routeID.value
    const section = activeSection.value
    const { product: _product, product_id: _productID, ...definition } = draft
    const saved = await admin.send<APIRoute>(
      id ? 'apis/' + id : 'apis',
      id ? 'PUT' : 'POST',
      definition,
    )
    open(saved, saved.id ?? id, true)
    activeSection.value = stay ? 'api-test' : section
    syncEditorURL()
    await refresh()
    if (status.value === 'ready') resetDependencies()
  }, t('apIs.apiDraftSaved'))
}
useListPosition(() => !!(route.value || plan.value || importOpen.value || testing.value))
</script>

<template>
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
      href: serviceFilter ? '#apis?' + apiParams() : '#apis',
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
      v-if="currentApi && canEditCurrent"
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
    </template>
    <template #actions>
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
    <section
      v-if="!canEditCurrent && currentApi"
      class="panel padded api-read-details"
    >
      <p v-if="currentApi.description">{{ currentApi.description }}</p>
      <dl>
        <div>
          <dt>{{ t('routeForm.apiGroup') }}</dt>
          <dd>{{ currentApi.group || '-' }}</dd>
        </div>
        <div>
          <dt>{{ t('routeForm.service') }}</dt>
          <dd>{{ currentApi.service || '-' }}</dd>
        </div>
        <div>
          <dt>{{ t('apIs.release') }}</dt>
          <dd>
            {{
              t(
                currentApi.publication_status === 'unpublished_changes'
                  ? 'workspace.unpublished'
                  : currentApi.published
                    ? 'serviceChanges.published'
                    : 'serviceRelease.draft',
              )
            }}
          </dd>
        </div>
        <div>
          <dt>{{ t('routeForm.publicPath') }}</dt>
          <dd class="action-row">
            <HttpMethod :method="currentApi.method" /><code>{{ currentApi.path }}</code>
          </dd>
        </div>
        <div>
          <dt>{{ t('routeForm.servicePath') }}</dt>
          <dd class="action-row">
            <HttpMethod :method="currentApi.service_method" /><code>{{
              currentApi.service_path
            }}</code>
          </dd>
        </div>
      </dl>
    </section>
    <EmptyState v-else-if="!canEditCurrent" />
    <Alert
      v-if="canEditCurrent && actionError"
      type="error"
      role="alert"
      >{{ actionError }}</Alert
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
    <section
      v-if="warnings.length"
      class="panel padded import-warnings"
    >
      <h2>{{ t('apIs.reviewImportedFields') }}</h2>
      <ul>
        <li
          v-for="warning in warnings"
          :key="warning"
        >
          {{ warning }}
        </li>
      </ul>
    </section>
    <form
      v-if="canEditCurrent"
      id="api-editor-form"
      ref="editorForm"
      class="dialog-form api-editor-form"
      :class="{ 'basic-info': activeSection === 'api-base' }"
      novalidate
      @submit.prevent="save()"
    >
      <section
        v-if="invalidFields.length"
        class="panel padded validation-summary"
        role="alert"
      >
        <h2>{{ t('forms.invalidFields') }}</h2>
        <ul>
          <li
            v-for="(item, index) in invalidFields"
            :key="index"
          >
            <Button
              type="text"
              @click="focusField(item)"
              >{{ item.label }}</Button
            >
          </li>
        </ul>
      </section>
      <RouteForm
        :api-id="routeID"
        :blocked="blocked || saving"
        v-model:section="activeSection"
        :invalid-sections="invalidFields.map((item) => item.section)"
        :route="route"
        :groups="data.groups"
        :services="data.services"
        :imported-response="importedResponse"
        :imported-request="importedRequest"
        :import-fixed="!!saveImportReview"
      >
        <template #identity>
          <label
            >{{ t('apIs.stableApiKey')
            }}<span
              v-if="routeID"
              class="stable-key"
              ><code>{{ route.key }}</code
              ><CopyButton
                v-if="route.key"
                :value="route.key"
                :name="t('apIs.stableApiKey')" /></span
            ><Input
              v-else
              v-model="route.key"
              :max-length="80"
              placeholder="orders.get-detail"
              ><template #suffix
                ><SuggestKey
                  v-model="route.key"
                  :name="route.name"
                  prefix="api" /></template></Input
          ></label>
        </template>
      </RouteForm>
    </form>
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
        <TestWorkbench
          v-if="showWorkbench && testRoute"
          ref="embeddedWorkbench"
          :route="testRoute"
          :service="editorTestService"
          :blocked="blocked || !!testProblem"
          :locked="saving"
          :prepare="needsSave ? prepareTest : undefined"
          :saving="testingSave"
          :last-evidence="currentApi?.test_evidence"
          @evidence="recordEvidence(routeID, $event)"
          embedded
        >
          <template #status>
            <TestEvidence
              v-if="!testProblem"
              :evidence="currentApi?.test_evidence"
              :revision="route.revision"
              :service-config-id="editorTestService?.applied?.revision"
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
    <template #dialogs> </template>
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
    :route="testing"
    :last-evidence="testing.test_evidence"
    @evidence="recordEvidence(testingID, $event)"
    :service="standaloneTestService"
    :blocked="blocked"
    :load-status="status"
    :load-error="error"
    :reload-busy="busy"
    :reload="refresh"
    @close="closeTest"
  >
    <template #status>
      <TestEvidence
        v-if="testing.test_evidence"
        :evidence="testing.test_evidence"
        :revision="testing.revision"
        :service-config-id="standaloneTestService?.applied?.revision"
      />
    </template>
  </TestWorkbench>

  <PageView
    layout="list"
    v-else-if="!route && !plan"
    :title="heading.title"
    :load-status="status"
    :load-error="error"
    :reload-busy="busy"
    :reload="refresh"
    ><template #actions>
      <DependencyExplorer
        v-if="data.apis.length"
        kind="global"
      />
      <Button
        v-if="access.can('apis:write') && canSelectBinding"
        :disabled="status !== 'ready'"
        @click="startWorkspace() && (taskOpen = true)"
        >{{ t('task.template') }}</Button
      >
      <Button
        v-if="access.isAdmin() && canSelectBinding"
        :disabled="status !== 'ready'"
        @click="startWorkspace() && (importOpen = true)"
        >{{ t('apIs.importApi') }}</Button
      >
      <RouteStarter
        :existing="data.apis"
        v-if="access.isAdmin() && canSelectBinding"
        :disabled="status !== 'ready'"
        :groups="groupsInContext"
        :services="data.services"
        @create="
          (draft) => {
            if (open()) {
              route = draft
              initialRoute = ''
            }
          }
        "
      />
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
      class="api-prerequisites"
    >
      {{ t(groupsInContext.length ? 'setup.serviceRequired' : 'setup.groupRequired') }}
      <template #action>
        <Button :href="groupsInContext.length ? '#services' : '#api-groups'">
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
      v-if="data.apis.length || canSelectBinding || !access.isAdmin()"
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
      <SearchForm @search="applyFilters">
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
        <template #query>
          <Input
            v-model="draftSearch"
            allow-clear
            :placeholder="t('apiUx.searchPlaceholder')"
            :input-attrs="{ 'aria-label': t('apiUx.search') }"
          />
        </template>
      </SearchForm>
      <div class="table-wrap">
        <TableScrollRegion
          v-if="entries.length"
          bounded
          :scroll-key="`${currentPage}/${pageSize}`"
        >
          <Table
            :data="pageEntries"
            :columns="columns"
            row-key="id"
            :bordered="false"
            :scrollbar="false"
            column-resizable
            :scroll="tableScroll"
            @column-resize="resizeColumn"
            :pagination="false"
          >
            <template #name="{ record: row }">
              <a :href="'#apis?' + apiParams(row.id).toString()">{{ row.name }}</a>
            </template>
            <template #method="{ record }"><HttpMethod :method="record.method" /></template>
            <template #path="{ record: row }">
              <div class="api-path">
                <code :title="row.path">{{ row.path }}</code>
                <CopyButton
                  v-if="row.path"
                  :value="row.path"
                  :name="t('routeForm.publicPath')"
                />
              </div>
            </template>
            <template #group="{ record: row }">{{
              [row.product, row.group].filter(Boolean).join(' · ') || '-'
            }}</template>
            <template #release="{ record: row }"
              ><StatusText
                :status="
                  row.publication_status === 'unpublished_changes'
                    ? 'warning'
                    : row.published
                      ? 'success'
                      : 'normal'
                "
                :text="
                  row.publication_status === 'unpublished_changes'
                    ? t('workspace.unpublished')
                    : row.published
                      ? t('serviceChanges.published')
                      : t('serviceRelease.draft')
                "
            /></template>
            <template #availability="{ record: row }"
              ><StatusText
                :status="row.enabled ? 'success' : 'normal'"
                :text="row.enabled ? t('common.enabled') : t('common.disabled')"
            /></template>
            <template #rate="{ record: row }">{{
              row.rate_per_minute
                ? row.rate_per_minute + ' / min'
                : t('serviceChanges.platformDefault')
            }}</template>
            <template #actions="{ record: row }"
              ><TableActions>
                <Button
                  v-if="access.can('apis:write', 'api', row.id)"
                  type="text"
                  :disabled="status !== 'ready'"
                  :aria-label="
                    t('rowActions.resource', {
                      action: t('apIs.edit'),
                      name: row.name,
                      id: `${row.method} ${row.path}`,
                    })
                  "
                  @click="emit('navigate', 'apis', apiParams(row.id))"
                  >{{ t('apIs.edit') }}</Button
                >
                <Button
                  v-if="canTestAPI(row.id)"
                  type="text"
                  :disabled="status !== 'ready'"
                  :aria-label="
                    t('rowActions.resource', {
                      action: t('apIs.testApi'),
                      name: row.name,
                      id: `${row.method} ${row.path}`,
                    })
                  "
                  @click="startWorkspace() && (testingID = row.id)"
                  >{{ t('apIs.testShort') }}</Button
                >
                <Dropdown
                  v-if="access.isAdmin()"
                  trigger="click"
                  position="br"
                >
                  <Button
                    type="text"
                    :disabled="status !== 'ready'"
                    :aria-label="
                      t('apIs.moreActionsFor', {
                        name: row.name,
                        id: `${row.method} ${row.path}`,
                      })
                    "
                    >{{ t('apIs.more') }}</Button
                  >
                  <template #content
                    ><Doption @click="copy(row)">{{ t('workspace.copy') }}</Doption
                    ><Doption
                      v-if="
                        row.enabled &&
                        row.publication_status !== 'published' &&
                        !row.validation_error
                      "
                      @click="preview([row.id])"
                      >{{ t('workspace.preview') }}</Doption
                    ><Doption
                      ><Button
                        type="text"
                        :disabled="status !== 'ready'"
                        @click="startWorkspace() && toggle(row.id, row.name, !!row.enabled)"
                        >{{
                          row.enabled ? t('enableDialog.disable') : t('enableDialog.enable')
                        }}</Button
                      ></Doption
                    ></template
                  >
                </Dropdown>
              </TableActions></template
            >
          </Table>
        </TableScrollRegion>
        <EmptyState v-else>
          <Button
            v-if="hasFilters"
            @click="clearFilters"
            >{{ t('apiUx.clearFilters') }}</Button
          >
        </EmptyState>
        <TablePagination
          v-model:page="currentPage"
          v-model:page-size="pageSize"
          :total="entries.length"
        />
      </div>
    </section>
    <template #dialogs>
      <EnableDialog
        v-if="pendingStatus"
        entity="apis"
        :item="pendingStatus"
        :blocked="blocked"
        :changed="workspaceChanged"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
  <PageView
    v-if="plan"
    :parent="{
      title: route?.name || heading.title,
      resourceHref: routeID ? (serviceFilter ? '#apis?' + apiParams() : '#apis') : undefined,
      href: routeID ? '#apis?' + apiParams(routeID) : '#apis',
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
        :names="Object.fromEntries(data.apis.map((a) => [a.id, a.name]))"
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
            >{{ t('console.publishRelease') }}</Button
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
.api-read-details dl {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr));
  gap: 16px;
  margin: 0;
}
.api-read-details dd {
  margin: 4px 0 0;
  overflow-wrap: anywhere;
}
.api-read-details dt {
  color: var(--color-text-2);
}

.import-warnings {
  margin-bottom: 16px;
}
.import-warnings ul {
  padding-inline-start: 25px;
}
.validation-summary {
  border-inline-start: 3px solid rgb(var(--danger-6));
}
.validation-summary ul {
  margin-block: 8px 0;
  padding-inline-start: 20px;
}
.api-path {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}
.api-path code {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.api-test {
  display: grid;
  gap: 12px;
  grid-template-columns: minmax(0, 1fr);
}
.stable-key {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 32px;
  overflow-wrap: anywhere;
  color: var(--color-text-2);
}
.api-editor-form.basic-info {
  background: var(--color-bg-2);
  gap: 0;
}
.api-editor-form {
  min-width: 0;
}
.api-editor-form :is(input, textarea, button, [role='combobox']) {
  scroll-margin-block: 100px 16px;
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
