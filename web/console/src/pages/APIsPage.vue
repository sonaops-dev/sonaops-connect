<script setup lang="ts">
import { confirmDiscard } from '../../../shared/src/decision'
import SuggestKey from '../SuggestKey.vue'
import HttpMethod from '../../../shared/src/HttpMethod.vue'
import { captureWorkspacePosition } from '../../../shared/src/workspaceScroll'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Alert, Badge, Button, Doption, Dropdown, Input, Select, Table } from '@arco-design/web-vue'
import Modal from '../../../shared/src/Modal.vue'
import { IconPlus } from '@arco-design/web-vue/es/icon'
import EmptyState from '../../../shared/src/EmptyState.vue'
import PageView from '../../../shared/src/PageView.vue'
import { useDesktopColumns } from '../../../shared/src/useDesktopColumns'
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
import { missingUpstreamTargets } from '../api/editor'
import { newRoute } from '../api/routeTemplates'
import RouteStarter from '../api/RouteStarter.vue'
import RouteForm from '../RouteForm.vue'
import TaskTemplate from '../api/TaskTemplate.vue'
import ImportCandidates from '../api/ImportCandidates.vue'
import CandidateReview from '../api/CandidateReview.vue'
import MockRecovery from '../api/MockRecovery.vue'
import EffectiveGovernanceView from '../api/EffectiveGovernance.vue'
import TestEvidence from '../api/TestEvidence.vue'
import TestWorkbench from '../api/TestWorkbench.vue'
import { admin } from '../consoleAPI'
import type { Group, Upstream, UpstreamChoice, WorkbenchUpstream } from '../consoleAPI'
import { useEnable } from '../useEnable'

const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
const emit = defineEmits<{ navigate: [page: string, params: URLSearchParams] }>()
const linkedAPIID = computed(() => props.params.get('id') || '')
const upstreamFilter = computed(() => props.params.get('upstream') || '')

function apiParams(id = '', upstream = upstreamFilter.value) {
  const params = new URLSearchParams()
  if (id) params.set('id', id)
  if (upstream) params.set('upstream', upstream)
  return params
}

const access = useConsoleAccess()
const { data, busy, error, status, refresh } = usePageData(
  async () => {
    const [apis, groups, upstreams] = await Promise.all([
      admin.list<APIRoute & { id: string }>('apis'),
      access.can('groups:read') ? admin.list<Group>('groups') : Promise.resolve([]),
      access.can('upstreams:read') ? admin.list<Upstream>('upstreams') : Promise.resolve([]),
    ])
    const knownGroups: Group[] = groups.length
      ? groups
      : [
          ...new Map(
            apis.map((api) => [
              api.group_id,
              {
                id: api.group_id,
                name: api.group || api.group_id,
                description: '',
                key: api.group_key,
              },
            ]),
          ).values(),
        ]
    const knownUpstreams: UpstreamChoice[] = upstreams.length
      ? upstreams
      : [
          ...new Map(
            apis.map((api) => [
              api.upstream_id,
              { id: api.upstream_id, name: api.upstream || api.upstream_id, enabled: true },
            ]),
          ).values(),
        ]
    const upstreamReferences: Record<string, Set<string>> = Object.fromEntries(
      upstreams.map((upstream) => [
        upstream.id,
        new Set(upstream.referenced_apis.map((api) => api.id)),
      ]),
    )
    return {
      apis,
      groups: knownGroups,
      upstreams: knownUpstreams,
      upstreamDetails: upstreams,
      upstreamReferences,
    }
  },
  { apis: [], groups: [], upstreams: [], upstreamDetails: [], upstreamReferences: {} },
)

providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const route = ref<APIRoute>()
const routeID = ref('')
const importOpen = ref(false)
const taskOpen = ref(false)
type DraftForm = {
  hasChanges: () => boolean
  dependencies: () => { group: string; upstream: string }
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

function upstreamForTest(id?: string): WorkbenchUpstream | undefined {
  if (!id || !access.can('upstreams:read', 'upstream', id)) return
  const upstream = data.value.upstreamDetails.find((item) => item.id === id)
  if (!upstream) return
  const result: WorkbenchUpstream = {
    name: upstream.name,
    enabled: upstream.enabled,
    applied: upstream.published_config,
  }
  if (upstream.pending_changes && access.can('upstreams:test', 'upstream', id)) {
    const {
      authentication,
      caller_identity,
      client_tls,
      governance,
      identifier,
      scheme,
      host,
      port,
      allow_cidrs,
      health_path,
      breaker_failures,
      breaker_cooldown_ms,
    } = upstream
    result.pending = {
      authentication,
      caller_identity,
      client_tls,
      governance,
      identifier,
      scheme,
      host,
      port,
      allow_cidrs,
      health_path,
      breaker_failures,
      breaker_cooldown_ms,
    }
    result.pendingGeneration = upstream.draft_generation
  }
  return result
}

const standaloneTestUpstream = computed(() => upstreamForTest(testing.value?.upstream_id))

const restricted = computed(() => !['ready', 'refreshing', 'stale'].includes(status.value))
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)
const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
const emptyFilters = { method: '', group: '', publication: '' }
const draftFilters = ref({ ...emptyFilters })
const appliedFilters = ref({ ...emptyFilters })
const hasFilters = computed(
  () =>
    Boolean(upstreamFilter.value || search.value) ||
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
  if (upstreamFilter.value || linkedAPIID.value) emit('navigate', 'apis', apiParams('', ''))
}
const reviewRevision = ref<string>()
const plan = ref<
  ReviewablePlan & {
    id: string
    revision: string
    active_version: number
    effective_governance: Record<string, EffectiveGovernance>
    added: unknown[]
    changed: unknown[]
    removed: unknown[]
    validation_error?: string
    expires_at: string
  }
>()
const releaseNote = ref('')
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
    add('upstream', item.upstream_id)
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
    add('upstream', item?.upstream)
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
  if (kind === 'upstream') {
    const upstream = data.value.upstreams.find((item) => item.id === id)
    if (!upstream) return 'null'
    return JSON.stringify([upstream.enabled, upstream.published_config?.revision])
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
async function canClosePlan() {
  if (saving.value || reviewPanel.value?.isBusy()) return false
  return (
    (!reviewPanel.value?.hasWork() && !releaseNote.value.trim()) ||
    (await confirmDiscard(t('versions.discardReview')))
  )
}
async function closePlan() {
  if (await canClosePlan()) {
    plan.value = undefined
    planIds.value = []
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
  return run(async () => {
    reviewRevision.value = undefined
    plan.value = await admin.send('publish/plan', 'POST', { api_ids: ids })
    releaseNote.value = ''
  })
}
async function publish() {
  if (
    blocked.value ||
    reviewPanel.value?.isBusy() ||
    !plan.value ||
    plan.value.validation_error ||
    !reviewRevision.value
  )
    return
  return run(async () => {
    await admin.send('change-sets/' + plan.value!.id + '/publish', 'POST', {
      revision: reviewRevision.value,
      note: releaseNote.value,
    })
    plan.value = undefined
    planIds.value = []
    await refresh()
  })
}
const currentPage = ref(1)
const filterUpstreamName = computed(
  () => data.value.upstreams.find((upstream) => upstream.id === upstreamFilter.value)?.name,
)
const entries = computed(() => {
  const id = upstreamFilter.value
  const referenced = data.value.upstreamReferences[id]
  return data.value.apis.filter(
    (row) =>
      (!id || row.upstream_id === id || referenced?.has(row.id)) &&
      matches([row.name, row.path, row.group, row.method]) &&
      (!appliedFilters.value.method || row.method === appliedFilters.value.method) &&
      (!appliedFilters.value.group || row.group_id === appliedFilters.value.group) &&
      (!appliedFilters.value.publication ||
        row.publication_status === appliedFilters.value.publication),
  )
})
watch([search, appliedFilters, upstreamFilter], () => {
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

const columns = computed(() => [
  { title: t('common.name'), dataIndex: 'name', slotName: 'name', width: 220, minWidth: 160 },
  { title: t('callLogs.method'), dataIndex: 'method', slotName: 'method', width: 106 },
  {
    title: t('routeForm.publicPath'),
    dataIndex: 'path',
    slotName: 'path',
    width: 260,
    minWidth: 180,
  },
  { title: t('apIs.group'), dataIndex: 'group', slotName: 'group', width: 150, minWidth: 100 },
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
    headerCellClass: 'table-action-column',
    bodyCellClass: 'table-action-column',
    width: 184,
    minWidth: 184,
    fixed: desktopColumns.value ? ('right' as const) : undefined,
  },
])
const tableScroll = computed(() => ({
  x: '100%',
  minWidth: columns.value.reduce(
    (total, column) => total + (resizedColumns.value[column.dataIndex ?? ''] ?? column.width),
    0,
  ),
}))
const initialRoute = ref('')
const activeSection = ref('api-base')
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
const dirty = computed(() => !!route.value && JSON.stringify(route.value) !== initialRoute.value)
const canTestCurrent = computed(() => canTestAPI(routeID.value))
async function canLeave() {
  if (saving.value || workbenchBusy()) return false
  if (plan.value && !(await canClosePlan())) return false
  if (importForm.value?.hasChanges()) return await confirmDiscard(t('apiDraft.discardImport'))
  if (taskForm.value?.hasChanges()) return await confirmDiscard(t('apiDraft.discardTask'))
  return await confirmEditorLeave()
}
defineExpose({ canLeave })
let listReturn: ReturnType<typeof captureWorkspacePosition> | undefined
watch(route, (value, previous) => {
  if (value && !previous) {
    listReturn = captureWorkspacePosition()
    listReturn.reset()
  } else if (!value && previous) {
    listReturn?.restore()
    listReturn = undefined
  }
})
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
    group: _group,
    group_key: _groupKey,
    upstream: _upstream,
    ...spec
  } = row
  const draft: APIRoute = {
    ...newRoute(),
    ...JSON.parse(JSON.stringify(spec)),
  }
  draft.bindings ??= []
  draft.outcome.errors ??= []
  return draft
}

function open(row?: APIRoute, id = row?.id ?? '', afterSave = false) {
  if (afterSave) resetDependencies()
  else if (!startWorkspace()) return
  activeSection.value = 'api-base'
  invalidFields.value = []
  actionError.value = ''
  warnings.value = []
  saveImportReview.value = undefined
  importedResponse.value = undefined
  importedRequest.value = undefined
  routeID.value = id
  route.value = row ? editableRoute(row) : newRoute()
  initialRoute.value = JSON.stringify(route.value)
  return route.value
}

watch(
  [linkedAPIID, upstreamFilter, status],
  ([id, upstream, loadStatus], [previous, previousUpstream]) => {
    if (id !== previous || upstream !== previousUpstream) {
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
  if (firstReview && !imported.public_request.raw) {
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
const editorTestUpstream = computed(() => upstreamForTest(currentApi.value?.upstream_id))
const canEditCurrent = computed(
  () => !routeID.value || access.can('apis:write', 'api', routeID.value),
)
const missingTargets = computed(() => {
  const draft = route.value
  return draft
    ? missingUpstreamTargets(
        draft.upstream_request,
        new Set(draft.bindings.map((binding) => binding.target)),
      )
    : []
})
async function reviewSaved() {
  const id = routeID.value
  if (
    !id ||
    !access.can('releases:publish', 'api', id) ||
    dirty.value ||
    blocked.value ||
    workbenchBusy() ||
    !(await confirmEditorLeave())
  )
    return
  hideEditor()
  preview([id])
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
    if (!section || section === 'api-test' || field.closest('.arco-modal')) continue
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
    [!draft.upstream_id, t('routeForm.upstream')],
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
  route,
  (draft) => {
    if (draft && invalidFields.value.length) validateEditor(draft, false)
  },
  { deep: true, flush: 'post' },
)

const saveForTest = computed(
  () =>
    activeSection.value === 'api-test' &&
    !saveImportReview.value &&
    (!routeID.value || (canTestCurrent.value && dirty.value)),
)
async function save(stay = false) {
  const draft = route.value
  if (!draft || !canEditCurrent.value || workbenchBusy() || blocked.value || !validateEditor(draft))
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
    const saved = await admin.send<APIRoute>(id ? 'apis/' + id : 'apis', id ? 'PUT' : 'POST', draft)
    open(saved, saved.id ?? id, true)
    activeSection.value = stay ? 'api-test' : section
    await refresh()
    if (status.value === 'ready') resetDependencies()
  }, t('apIs.apiDraftSaved'))
}
</script>

<template>
  <TaskTemplate
    v-if="taskOpen"
    ref="taskForm"
    :groups="data.groups"
    :upstreams="data.upstreams"
    :blocked="blocked"
    :restricted="restricted"
    @close="closeTask"
    @created="taskCreated"
  />
  <PageView
    layout="editor"
    class="registration"
    v-if="route"
    :title="
      routeID
        ? canEditCurrent
          ? [t('apIs.editApi'), route.name].filter(Boolean).join(' · ')
          : currentApi?.name || t('apiSelection.unavailableApi')
        : t('apIs.newApi')
    "
    :description="canEditCurrent ? t('apIs.configureAndSaveADraftApiContract') : ''"
    :load-status="status"
    :load-error="error"
    :reload-busy="busy"
    :reload="refresh"
  >
    <template #actions
      ><Button
        :disabled="saving"
        @click="closeEditor"
        >{{ importOpen ? t('apIs.backToCandidates') : t('importCandidates.backToApis') }}</Button
      >
      <span
        class="muted"
        role="status"
        v-if="canEditCurrent && (dirty || routeID)"
        >{{ dirty ? t('workspace.dirty') : t('workspace.saved') }}</span
      >
      <Button
        v-if="canEditCurrent"
        type="primary"
        html-type="submit"
        form="api-editor-form"
        :loading="saving"
        :disabled="workbenchBusy() || blocked"
        >{{
          t(
            saveImportReview
              ? 'importCandidates.saveReview'
              : saveForTest && routeID
                ? 'workspace.saveAndTest'
                : 'apIs.saveDraft',
          )
        }}</Button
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
          <dd>{{ currentApi.group || '—' }}</dd>
        </div>
        <div>
          <dt>{{ t('routeForm.upstream') }}</dt>
          <dd>{{ currentApi.upstream || '—' }}</dd>
        </div>
        <div>
          <dt>{{ t('apIs.release') }}</dt>
          <dd>
            {{
              t(
                currentApi.publication_status === 'unpublished_changes'
                  ? 'workspace.unpublished'
                  : currentApi.published
                    ? 'upstreamChanges.published'
                    : 'upstreamRelease.draft',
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
          <dt>{{ t('routeForm.upstreamPath') }}</dt>
          <dd class="action-row">
            <HttpMethod :method="currentApi.upstream_method" /><code>{{
              currentApi.upstream_path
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
      novalidate
      @submit.prevent="save(saveForTest)"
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
        v-model:section="activeSection"
        :invalid-sections="invalidFields.map((item) => item.section)"
        :route="route"
        :groups="data.groups"
        :upstreams="data.upstreams"
        :imported-response="importedResponse"
        :imported-request="importedRequest"
        :import-fixed="!!saveImportReview"
      >
        <template #identity>
          <label
            >{{ t('apIs.stableApiKey')
            }}<Input
              v-model="route.key"
              :readonly="Boolean(routeID)"
              :max-length="80"
              placeholder="orders.get-detail"
              ><template #suffix
                ><SuggestKey
                  v-if="!routeID"
                  v-model="route.key"
                  :name="route.name"
                  prefix="api" /></template></Input
          ></label>
        </template>
        <template #test>
          <p v-if="saveImportReview">{{ t('importCandidates.createBeforeTest') }}</p>
          <template v-else>
            <div class="review-row">
              <strong>{{ t('workspace.test') }}</strong>
              <Button
                v-if="routeID && access.can('releases:publish', 'api', routeID)"
                :disabled="dirty || blocked || saving || workbenchBusy()"
                @click="reviewSaved"
                >{{ t('workspace.publish') }}</Button
              >
            </div>
            <Alert
              v-if="!dirty && currentApi?.validation_error"
              type="warning"
              >{{ currentApi.validation_error }}</Alert
            >
            <div
              v-if="missingTargets.length"
              class="review-row"
            >
              <span
                >{{ t('workspace.unmapped') }} <code>{{ missingTargets.join(', ') }}</code></span
              >
              <Button @click="activeSection = 'api-request'">{{ t('workspace.forward') }}</Button>
            </div>
            <TestEvidence
              :evidence="currentApi?.test_evidence"
              :revision="dirty ? undefined : route.revision"
              :upstream-config-id="editorTestUpstream?.applied?.revision"
            />
            <p v-if="!routeID">{{ t('workspace.saveBeforeTestPermission') }}</p>
            <p v-else-if="!canTestCurrent">{{ t('workspace.noTestPermission') }}</p>
            <p v-else-if="dirty">{{ t('workspace.saveBeforeTest') }}</p>
            <p v-else-if="!currentApi?.validation_error">
              {{ t('workspace.testingSavedRevision') }}
            </p>
            <div
              v-if="currentApi && canTestCurrent && !currentApi.validation_error"
              v-show="!dirty || workbenchBusy()"
            >
              <TestWorkbench
                ref="embeddedWorkbench"
                :route="currentApi"
                :upstream="editorTestUpstream"
                :blocked="blocked"
                embedded
              />
            </div>
          </template>
        </template>
      </RouteForm>
    </form>
  </PageView>

  <ImportCandidates
    v-show="!route"
    v-if="importOpen"
    ref="importForm"
    :groups="data.groups"
    :upstreams="data.upstreams"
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
    :upstream="standaloneTestUpstream"
    :blocked="blocked"
    :load-status="status"
    :load-error="error"
    :reload-busy="busy"
    :reload="refresh"
    @close="closeTest"
  />

  <PageView
    layout="list"
    v-else-if="!route"
    :title="heading.title"
    :description="heading.description"
    :load-status="status"
    :load-error="error"
    :reload-busy="busy"
    :reload="status === 'initial-error' ? refresh : undefined"
  >
    <Alert
      v-if="access.isAdmin() && (!data.groups.length || !data.upstreams.length)"
      type="info"
      class="api-prerequisites"
    >
      {{ t('apiUx.prerequisites') }}
      <a
        v-if="!data.upstreams.length"
        href="#upstreams"
        >{{ t('overview.registerUpstream') }}</a
      >
      <a
        v-if="!data.groups.length"
        href="#groups"
        >{{ t('apiUx.manageGroups') }}</a
      >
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
    <section class="panel list-surface">
      <div
        v-if="upstreamFilter"
        class="action-row api-upstream-filter"
      >
        <span>{{ t('routeForm.upstream') }} · {{ filterUpstreamName || '—' }}</span>
        <Button
          type="text"
          @click="emit('navigate', 'apis', apiParams('', ''))"
          >{{
            t('callLogs.removeFilter', { name: filterUpstreamName || t('routeForm.upstream') })
          }}</Button
        >
      </div>
      <SearchForm
        :reload="refresh"
        :reload-busy="busy"
        @search="applyFilters"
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
          :options="data.groups.map((row) => ({ label: row.name, value: row.id }))"
        />
        <Select
          class="list-toolbar__field"
          v-model="draftFilters.publication"
          allow-clear
          :placeholder="t('apIs.allReleases')"
          :aria-label="t('apIs.filterByRelease')"
          :options="[
            { label: t('upstreamChanges.published'), value: 'published' },
            { label: t('upstreamRelease.draft'), value: 'draft' },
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
        <template #tools>
          <Button
            v-if="access.can('apis:write')"
            :disabled="status !== 'ready'"
            @click="startWorkspace() && (taskOpen = true)"
            >{{ t('task.template') }}</Button
          >
          <Button
            v-if="access.isAdmin()"
            :disabled="status !== 'ready'"
            @click="startWorkspace() && (importOpen = true)"
            >{{ t('apIs.importApi') }}</Button
          >
          <RouteStarter
            :existing="data.apis"
            v-if="access.isAdmin()"
            :disabled="status !== 'ready'"
            :groups="data.groups"
            :upstreams="data.upstreams"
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
            v-if="access.isAdmin()"
            type="primary"
            :disabled="status !== 'ready'"
            @click="open()"
            ><template #icon><IconPlus /></template>{{ t('apIs.newApi') }}</Button
          >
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
              <code
                class="api-path"
                :title="row.path"
                >{{ row.path }}</code
              >
              <CopyButton
                v-if="row.path"
                :value="row.path"
                :name="t('routeForm.publicPath')"
              />
            </template>
            <template #group="{ record: row }">{{ row.group || '-' }}</template>
            <template #release="{ record: row }"
              ><Badge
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
                      ? t('upstreamChanges.published')
                      : t('upstreamRelease.draft')
                "
            /></template>
            <template #availability="{ record: row }"
              ><Badge
                :status="row.enabled ? 'success' : 'normal'"
                :text="row.enabled ? t('common.enabled') : t('common.disabled')"
            /></template>
            <template #rate="{ record: row }">{{
              row.rate_per_minute
                ? row.rate_per_minute + ' / min'
                : t('upstreamChanges.platformDefault')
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
                      id: `${row.method} ${row.path} · ${row.id}`,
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
                      id: `${row.method} ${row.path} · ${row.id}`,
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
                        id: `${row.method} ${row.path} · ${row.id}`,
                      })
                    "
                    >{{ t('apIs.more') }}</Button
                  >
                  <template #content
                    ><Doption @click="copy(row)">{{ t('workspace.copy') }}</Doption
                    ><Doption @click="preview([row.id])">{{ t('workspace.publish') }}</Doption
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
          <template v-else-if="access.isAdmin()">
            <Button
              v-if="access.can('upstreams:read') && !data.upstreams.length"
              type="primary"
              href="#upstreams"
              >{{ t('overview.registerUpstream') }}</Button
            >
            <Button
              v-else
              type="primary"
              :disabled="status !== 'ready'"
              @click="open()"
              >{{ t('apIs.newApi') }}</Button
            >
          </template>
        </EmptyState>
        <TablePagination
          v-model:page="currentPage"
          v-model:page-size="pageSize"
          :total="entries.length"
        />
      </div>
    </section>
    <template #dialogs>
      <MockRecovery
        v-if="recoveryMock"
        :mock="recoveryMock"
        @close="closeRecoveryMock"
      />
      <Modal
        v-if="plan"
        :title="t('workspace.publish')"
        :submit="plan.validation_error || !reviewRevision ? undefined : t('workspace.publish')"
        :busy="saving || !!reviewPanel?.isBusy()"
        :submit-disabled="blocked"
        :error="plan.validation_error || actionError"
        @close="closePlan"
        @submit="publish"
      >
        <p
          v-if="blocked"
          role="status"
        >
          {{ t(workspaceChanged ? 'pageView.recordChanged' : 'pageView.writeUnavailable') }}
        </p>
        <p>{{ t('workspace.selectedOnly') }}</p>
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
        <p>{{ t('workspace.baseRelease') }} {{ plan.active_version }}</p>
        <pre class="code-block">{{
          JSON.stringify(
            { added: plan.added, changed: plan.changed, removed: plan.removed },
            null,
            2,
          )
        }}</pre>
        <CandidateReview
          :key="plan.id"
          ref="reviewPanel"
          v-model="reviewRevision"
          :plan="plan"
          :blocked="blocked"
        />
        <EffectiveGovernanceView
          :policies="plan.effective_governance"
          :names="Object.fromEntries(data.apis.filter((a) => a.id).map((a) => [a.id!, a.name]))"
        />
        <label
          >{{ t('workspace.releaseNote')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('workspace.releaseNote') })"
            v-model="releaseNote"
        /></label>
      </Modal>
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
</template>

<style scoped>
.api-upstream-filter {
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
  display: inline-block;
  max-width: 155px;
  overflow: hidden;
  text-overflow: ellipsis;
  vertical-align: middle;
}
.registration :deep(.page-title h1) {
  font-size: 20px;
  overflow-wrap: anywhere;
}
.api-editor-form {
  gap: 12px;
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
</style>
