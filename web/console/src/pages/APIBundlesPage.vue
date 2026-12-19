<script setup lang="ts">
import BundleComparison from '../BundleComparison.vue'
import StatusText from '../../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../../shared/src/decision'
import { t } from '../../../shared/src/locale'
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import {
  Alert,
  Button,
  Checkbox,
  CheckboxGroup,
  Input,
  Select,
  Step,
  Steps,
  Textarea,
  Upload,
} from '@arco-design/web-vue'
import CandidateReview from '../api/CandidateReview.vue'
import MockRecovery from '../api/MockRecovery.vue'
import type { ReviewablePlan } from '../../../shared/src/api'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import PageView from '../../../shared/src/PageView.vue'
import { APIError, timestamp } from '../../../shared/src/api'
import { useAction, usePageData, type PageHeading } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { admin, type Upstream, type Version } from '../consoleAPI'

defineProps<{ heading: PageHeading }>()

type DiagnosticAction =
  | 'resolveSchema'
  | 'resolveGroup'
  | 'renameGroup'
  | 'bindUpstream'
  | 'fixDependencies'
  | 'resolveAPI'
  | 'resolveDraft'
  | 'changeRoute'
  | 'checkMapping'
  | 'checkRelease'
  | 'versionAPI'
interface BundleReport {
  diagnostics: {
    code: string
    severity: 'error' | 'info'
    resource_key: string
    path: string
    action: DiagnosticAction
  }[]
  truncated: boolean
}
interface BundleChange {
  upstream_revision: string
  schemas: { key: string; revision: string; action: 'reuse' | 'publish' | 'create' }[]
  key: string
  name: string
  action: 'create' | 'update' | 'unchanged'
  method: string
  path: string
  changed_fields?: string[]
  exposed_fields?: string[]
  warnings?: string[]
  overwritten_draft_fields?: string[]
  source_upstream: string
  target_upstream: string
  affected_developers?: number
  affected_applications?: number
}

interface ImportSummary {
  id: string
  name: string
  status: 'planned' | 'published'
  base_version_id: number
  expires_at: string
  published_version_id?: number
}

interface ImportPlan extends ReviewablePlan, ImportSummary {
  revision: string
  changes: BundleChange[]
}

interface ChangeSetPage {
  rows: ImportSummary[]
  total: number
}

const page = ref(1)
const pageSize = ref(10)
const focused = ref<ImportPlan>()
async function loadCurrentPlan(id: string): Promise<ImportPlan | undefined> {
  if (!id) return
  try {
    return await admin.get<ImportPlan>('change-sets/' + id)
  } catch (err) {
    if (!(err instanceof APIError) || err.status !== 404) throw err
  }
}

const { data, busy, error, refresh, status } = usePageData(
  async () => {
    const checkedPlan = focused.value
    const query = new URLSearchParams({
      kind: 'bundle',
      page: String(page.value),
      page_size: String(pageSize.value),
    })
    const [changeSets, releases, upstreams, currentPlan] = await Promise.all([
      admin.get<ChangeSetPage>('change-sets?' + query),
      admin.list<Version>('versions'),
      admin.list<Upstream>('upstreams'),
      loadCurrentPlan(checkedPlan?.id ?? ''),
    ])
    return { changeSets, releases, upstreams, checkedPlan, currentPlan }
  },
  {
    changeSets: { rows: [], total: 0 } as ChangeSetPage,
    releases: [],
    upstreams: [],
    checkedPlan: undefined as ImportPlan | undefined,
    currentPlan: undefined as ImportPlan | undefined,
  },
)
watch([page, pageSize], () => void refresh(), { flush: 'post' })
providePageVisibility(status, refresh)
const { busy: working, error: actionError, run } = useAction()
const bundleDocument = ref<unknown>()
const signedCases = ref<{ name: string; text: string }>()
function loadCases(file?: File) {
  if (!file) return
  return run(async () => {
    signedCases.value = undefined
    if (file.size > 256 * 1024 || !file.size) throw new Error(t('apiBundles.invalidSuite'))
    const text = await file.text()
    signedCases.value = { name: file.name, text }
  })
}
const sourceUpstreams = ref<string[]>([])
const upstreamBindings = ref<Record<string, string>>({})
const selectedFile = ref<File>()
const importOpen = ref(false)
const importStep = ref(1)
const savedImport = ref('')
const importSignature = computed(() =>
  JSON.stringify([bundleDocument.value, upstreamBindings.value, signedCases.value?.text]),
)
const report = ref<BundleReport>()
watch(
  importSignature,
  () => {
    report.value = undefined
  },
  { flush: 'sync' },
)
const importDirty = computed(
  () => !!bundleDocument.value && importSignature.value !== savedImport.value,
)
const publishedUpstreams = computed(() =>
  data.value.upstreams.filter((entry) => entry.enabled && entry.published),
)
const mappingChanged = computed(() =>
  Object.values(upstreamBindings.value).some(
    (target) => target && !publishedUpstreams.value.some((entry) => entry.identifier === target),
  ),
)
const actionLabel = {
  create: 'apiBundles.createApi',
  update: 'apiBundles.updateApi',
  unchanged: 'apiBundles.unchangedApi',
} as const
const reviewUpstreams = ref('')
function upstreamSnapshot(plan: ImportPlan, upstreams = data.value.upstreams) {
  const keys = [
    ...new Set(
      plan.changes.map((change) => change.target_upstream).filter((key): key is string => !!key),
    ),
  ].sort()
  const targets = keys.map((key) => {
    const entry = upstreams.find((upstream) => upstream.identifier === key)
    return {
      key,
      upstream: entry
        ? {
            id: entry.id,
            enabled: entry.enabled,
            published: entry.published,
            config: entry.published_config,
          }
        : null,
    }
  })
  return JSON.stringify(targets, (_key, value) =>
    value && typeof value === 'object' && !Array.isArray(value)
      ? Object.fromEntries(Object.entries(value).sort(([a], [b]) => a.localeCompare(b)))
      : value,
  )
}
const reviewChanged = computed(() => {
  const plan = focused.value
  if (!plan || plan.status !== 'planned') return false
  const latest = data.value.checkedPlan === plan ? data.value.currentPlan : plan
  return (
    (activeVersion.value ?? 0) !== plan.base_version_id ||
    !latest ||
    latest.revision !== plan.revision ||
    latest.status !== plan.status ||
    reviewUpstreams.value !== upstreamSnapshot(plan)
  )
})
const blocked = computed(() => status.value !== 'ready' || reviewChanged.value)
const showDialogs = computed(
  () =>
    status.value !== 'unauthenticated' &&
    status.value !== 'forbidden' &&
    status.value !== 'initial-loading' &&
    status.value !== 'initial-error',
)
const exportChanged = computed(
  () => !!versionID.value && !data.value.releases.some((entry) => entry.id === versionID.value),
)
const reviewRevision = ref<string>()
const exportDialog = ref(false)
const versionID = ref(0)
const selectedKeys = ref<string[]>([])
const bundleName = ref('')
const note = ref('')
const review = useTemplateRef('review')
const recoveryMock = ref<{ url: string; token: string; method: string; expires_at: string }>()
function closeRecoveryMock() {
  review.value?.clearMock()
  recoveryMock.value = undefined
}
watch(
  status,
  (value) => {
    if (value === 'unauthenticated' || value === 'forbidden')
      recoveryMock.value = review.value?.getMock()
    else if (value === 'ready') recoveryMock.value = undefined
  },
  { flush: 'sync' },
)
const initialExportVersion = ref(0)
const versionSelectKey = ref(0)
const reviewDirty = computed(
  () => !!focused.value && (!!note.value || !!reviewRevision.value || !!review.value?.hasWork()),
)
const exportDirty = computed(
  () =>
    exportDialog.value &&
    (!!bundleName.value ||
      selectedKeys.value.length > 0 ||
      versionID.value !== initialExportVersion.value),
)
async function discardChanges(dirty: boolean) {
  return !dirty || (await confirmDiscard(t('draftSafety.discard')))
}
async function canLeave() {
  if (working.value || review.value?.isBusy()) return false
  return await discardChanges(importDirty.value || exportDirty.value || reviewDirty.value)
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (
    working.value ||
    review.value?.isBusy() ||
    importDirty.value ||
    exportDirty.value ||
    reviewDirty.value
  ) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
function resetImport() {
  focused.value = undefined
  note.value = ''
  reviewRevision.value = undefined
  signedCases.value = undefined
  bundleDocument.value = undefined
  selectedFile.value = undefined
  sourceUpstreams.value = []
  upstreamBindings.value = {}
  savedImport.value = ''
  importStep.value = 1
  actionError.value = ''
}
function openImport() {
  resetImport()
  importOpen.value = true
}
async function closeReview() {
  if (
    working.value ||
    review.value?.isBusy() ||
    !(await discardChanges(importDirty.value || reviewDirty.value))
  )
    return
  importOpen.value = false
  resetImport()
}
function planLabel(plan: ImportSummary) {
  return t(plan.status === 'published' ? 'upstreamChanges.published' : 'apiBundles.planPending')
}
async function closeExport() {
  if (!working.value && (await discardChanges(exportDirty.value))) exportDialog.value = false
}
const activeVersion = computed(() => data.value.releases.find((entry) => entry.active)?.id)
interface ReleasedAPI {
  key: string
  name: string
  method: string
  path: string
}
const releasedAPIs = ref<ReleasedAPI[]>([])
let releaseRequest = 0
async function loadReleasedAPIs() {
  if (status.value !== 'ready') return
  selectedKeys.value = []
  releasedAPIs.value = []
  const request = ++releaseRequest
  const version = versionID.value
  if (!version) return
  await run(async () => {
    const entries = await admin.list<ReleasedAPI>('versions/' + version + '/apis')
    if (request === releaseRequest) releasedAPIs.value = entries
  })
}

async function loadFile(file?: File) {
  if (!file || !(await discardChanges(importDirty.value))) return
  return run(async () => {
    if (file.size > 4 * 1024 * 1024) throw new Error(t('apiBundles.selectABundleSmallerThan4Mib'))
    let document
    try {
      document = JSON.parse(await file.text())
    } catch {
      throw new Error(t('apiBundles.selectAValidSonaopsJsonBundle'))
    }
    if (!Array.isArray(document?.apis))
      throw new Error(t('apiBundles.theBundleMustContainAnApiList'))
    signedCases.value = undefined
    bundleDocument.value = document
    selectedFile.value = file
    upstreamBindings.value = {}
    savedImport.value = ''
    sourceUpstreams.value = [
      ...new Set<string>(
        document.apis
          .map((api: { upstream_key?: string }) => api?.upstream_key)
          .filter((key: unknown) => typeof key === 'string'),
      ),
    ].sort()
  })
}
async function inspect() {
  if (status.value !== 'ready' || mappingChanged.value || !bundleDocument.value) return
  const snapshot = JSON.parse(JSON.stringify(data.value.upstreams)) as Upstream[]
  return run(async () => {
    const upstream_bindings = Object.fromEntries(
      Object.entries(upstreamBindings.value).filter(([, target]) => target),
    )
    reviewRevision.value = undefined
    note.value = ''
    const signature = importSignature.value
    report.value = undefined
    focused.value = undefined
    try {
      const result = await admin.send<ImportPlan>('bundles/plan', 'POST', {
        bundle: bundleDocument.value,
        signed_cases: signedCases.value?.text,
        upstream_bindings,
      })
      if (signature !== importSignature.value) return
      focused.value = result
    } catch (error) {
      if (signature !== importSignature.value) return
      if (error instanceof APIError && error.status === 422 && error.code === 'BUNDLE_UNRESOLVED') {
        report.value = error.details as BundleReport
        return
      }
      throw error
    }
    reviewUpstreams.value = upstreamSnapshot(focused.value, snapshot)
    savedImport.value = importSignature.value
    importStep.value = 3
    if (page.value === 1) await refresh()
    else page.value = 1
  })
}
async function openPlan(row: ImportSummary) {
  if (status.value !== 'ready') return
  return run(async () => {
    const plan = await admin.get<ImportPlan>('change-sets/' + row.id)
    resetImport()
    focused.value = plan
    reviewUpstreams.value = upstreamSnapshot(plan)
    importStep.value = 3
    importOpen.value = true
  })
}
async function publish() {
  const plan = focused.value
  if (blocked.value || !plan || plan.status !== 'planned' || !reviewRevision.value) return
  return run(async () => {
    await admin.send('change-sets/' + plan.id + '/publish', 'POST', {
      revision: reviewRevision.value,
      note: note.value,
    })
    importOpen.value = false
    resetImport()
    await refresh()
  }, t('apiBundles.changeSetPublished'))
}
function openExport() {
  if (status.value !== 'ready') return
  actionError.value = ''
  versionID.value = activeVersion.value ?? 0
  initialExportVersion.value = versionID.value
  selectedKeys.value = []
  bundleName.value = ''
  exportDialog.value = true
  void loadReleasedAPIs()
}
async function changeExportVersion(value: unknown) {
  if (status.value !== 'ready') return
  if (typeof value !== 'number' || value === versionID.value) return
  if (!(await discardChanges(selectedKeys.value.length > 0))) {
    versionSelectKey.value++
    return
  }
  versionID.value = value
  void loadReleasedAPIs()
}
async function download() {
  if (status.value !== 'ready' || exportChanged.value) return
  return run(async () => {
    if (!selectedKeys.value.length) throw new Error(t('apiBundles.selectAtLeastOneApi'))
    const bundle = await admin.send('bundles/export', 'POST', {
      name: bundleName.value,
      version_id: versionID.value,
      api_keys: selectedKeys.value,
    })
    const url = URL.createObjectURL(
      new Blob([JSON.stringify(bundle, null, 2) + '\n'], { type: 'application/json' }),
    )
    const link = document.createElement('a')
    link.href = url
    link.download = bundleName.value.replace(/[^a-zA-Z0-9._-]/g, '-') + '.sonaops.json'
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
    exportDialog.value = false
  })
}
</script>

<template>
  <PageView
    layout="list"
    :title="heading.title"
    :load-status="status"
    :load-error="error"
    :reload="refresh"
    ><template #actions>
      <BundleComparison v-if="status === 'ready'" />
      <Button
        :disabled="status !== 'ready' || !data.releases.length || working"
        @click="openExport"
      >
        {{ t('apiBundles.exportApis') }}
      </Button>
      <Button
        type="primary"
        :disabled="status !== 'ready' || working"
        @click="openImport"
      >
        {{ t('apiBundles.importAConfigurationBundle') }}
      </Button>
    </template>
    <section class="panel list-surface">
      <Alert
        v-if="actionError && !importOpen && !exportDialog"
        type="error"
        role="alert"
      >
        {{ actionError }}
      </Alert>
      <DataTable
        v-model:page="page"
        v-model:page-size="pageSize"
        :rows="data.changeSets.rows"
        :total="data.changeSets.total"
        :action-column-width="100"
        :columns="[
          t('apiBundles.bundle'),
          t('common.status'),
          t('apiBundles.targetBase'),
          t('common.actions'),
        ]"
      >
        <template #default="{ row, column }">
          <span v-if="column === 0">{{ row.name }}</span>
          <StatusText
            v-else-if="column === 1"
            :status="row.status === 'published' ? 'success' : 'normal'"
            :text="planLabel(row)"
          />
          <template v-else-if="column === 2">#{{ row.base_version_id }}</template>
          <Button
            v-else
            type="text"
            :disabled="status !== 'ready' || working"
            :aria-label="
              t('rowActions.resource', {
                action: t(row.status === 'published' ? 'audit.viewDetails' : 'apiBundles.review'),
                name: row.name,
                id: row.id,
              })
            "
            @click="openPlan(row)"
          >
            {{ t(row.status === 'published' ? 'audit.viewDetails' : 'apiBundles.review') }}
          </Button>
        </template>
        <template #empty><EmptyState /></template>
      </DataTable>
    </section>
    <template #dialogs>
      <MockRecovery
        v-if="recoveryMock"
        :mock="recoveryMock"
        @close="closeRecoveryMock"
      />
      <WorkspaceDrawer
        v-if="importOpen"
        :visible="showDialogs"
        :title="
          focused
            ? t('apiBundles.reviewBundle', { name: focused.name })
            : t('apiBundles.importAConfigurationBundle')
        "
        width="min(800px, 100vw)"
        :busy="working || !!review?.isBusy()"
        @cancel="closeReview"
      >
        <Steps
          v-if="bundleDocument || !focused"
          :current="importStep"
          size="small"
          class="import-steps"
        >
          <Step :title="t('apiBundles.chooseBundle')" />
          <Step :title="t('apiBundles.targetUpstreams')" />
          <Step :title="t('apiBundles.reviewChanges')" />
        </Steps>
        <section
          v-if="importStep === 1"
          class="import-form"
        >
          <Upload
            :file-list="[]"
            :auto-upload="false"
            :show-file-list="false"
            :limit="1"
            accept=".json,application/json"
            :disabled="working"
            @change="(_, item) => loadFile(item.file)"
          >
            <template #upload-button>
              <Button :disabled="working">{{ t('apiBundles.chooseBundle') }}</Button>
            </template>
          </Upload>
          <p
            v-if="selectedFile"
            role="status"
          >
            {{ selectedFile.name }}
          </p>
          <template v-if="selectedFile">
            <Upload
              :file-list="[]"
              :auto-upload="false"
              :show-file-list="false"
              :limit="1"
              accept=".json,application/json"
              :disabled="working"
              @change="(_, item) => loadCases(item.file)"
            >
              <template #upload-button
                ><Button :disabled="working">{{ t('apiBundles.signedFile') }}</Button></template
              >
            </Upload>
            <p v-if="signedCases">{{ signedCases.name }} · {{ t('apiBundles.pending') }}</p>
            <p v-else>{{ t('apiBundles.unsigned') }}</p>
          </template>
        </section>
        <section
          v-else-if="importStep === 2"
          class="import-form"
        >
          <p>{{ selectedFile?.name }}</p>
          <div
            class="control-field"
            v-for="source in sourceUpstreams"
            :key="source"
          >
            <code>{{ source }}</code>
            <Select
              v-model="upstreamBindings[source]"
              :disabled="working || status !== 'ready'"
              :aria-label="t('apiBundles.targetFor', { name: source })"
              allow-clear
              :placeholder="t('apiBundles.matchByIdentifier')"
              :options="
                publishedUpstreams.map((entry) => ({ label: entry.name, value: entry.identifier }))
              "
            />
          </div>
          <section
            v-if="report"
            role="alert"
          >
            <h3>{{ t('apiBundles.diagnostics') }}</h3>
            <ul>
              <li
                v-for="issue in report.diagnostics"
                :key="issue.resource_key + issue.path + issue.code"
              >
                <code>{{ issue.resource_key }} · {{ issue.path }}</code>
                <p>{{ t(`apiBundles.${issue.action}`) }}</p>
              </li>
            </ul>
            <Alert
              v-if="report.truncated"
              type="warning"
              >{{ t('apiBundles.truncated') }}</Alert
            >
          </section>
          <Alert
            v-if="mappingChanged && status === 'ready'"
            type="warning"
            >{{ t('apiBundles.mappingChanged') }}</Alert
          >
        </section>
        <Alert
          v-if="actionError"
          type="error"
          role="alert"
          >{{ actionError }}</Alert
        >
        <template v-if="focused">
          <Alert
            v-if="status !== 'ready'"
            type="warning"
            >{{ t(status === 'refreshing' ? 'pageView.refreshing' : 'pageView.stale') }}
            <Button
              v-if="status === 'stale'"
              :disabled="working"
              @click="refresh"
              >{{ t('oneTimeRecovery.retryRefresh') }}</Button
            ></Alert
          >
          <Alert
            v-else-if="reviewChanged"
            type="warning"
            >{{ t('apiBundles.snapshotChanged') }}</Alert
          >
          <p>
            {{ t('apiBundles.targetBaseRelease', { id: focused.base_version_id }) }} ·
            {{ planLabel(focused) }}
          </p>
          <Alert
            v-if="focused.source"
            type="success"
            style="overflow-wrap: anywhere"
            >{{ t('apiBundles.signed', { ...focused.source }) }}</Alert
          >
          <Alert
            v-else
            type="warning"
            >{{ t('apiBundles.unsigned') }}</Alert
          >
          <p v-if="focused.published_version_id">
            {{ t('apiBundles.publishedRelease', { id: focused.published_version_id }) }}.
          </p>
          <p v-else>{{ t('apiBundles.reviewBy', { time: timestamp(focused.expires_at) }) }}.</p>
          <ul class="changes">
            <li
              v-for="change in focused.changes"
              :key="change.key"
            >
              <span v-if="change.name">{{ change.name }} · </span>
              {{ t(actionLabel[change.action]) }} ·
              <code>{{ change.method }} {{ change.path }}</code>
              <p v-if="change.changed_fields?.length">
                {{
                  t('apiBundles.changedConfiguration', { fields: change.changed_fields.join(', ') })
                }}
              </p>
              <p v-if="change.exposed_fields?.length">
                {{ t('apiBundles.newPublicFields', { fields: change.exposed_fields.join(', ') }) }}
              </p>
              <p>
                {{
                  t('apiBundles.upstream', {
                    name: change.source_upstream + ' → ' + change.target_upstream,
                  })
                }}
              </p>
              <p>
                {{ t('apiBundles.targetRevision') }} <code>{{ change.upstream_revision }}</code>
              </p>
              <p
                v-for="pin in change.schemas"
                :key="pin.key + pin.revision"
              >
                {{ t(`apiBundles.schema_${pin.action}`) }}
                <code>{{ pin.key }}@{{ pin.revision }}</code>
              </p>
              <p v-if="change.affected_developers || change.affected_applications">
                {{
                  t('apiBundles.impact', {
                    developers: change.affected_developers ?? 0,
                    applications: change.affected_applications ?? 0,
                  })
                }}
              </p>
              <p v-if="change.overwritten_draft_fields?.length">
                {{
                  t('apiBundles.replacesDraft', {
                    fields: change.overwritten_draft_fields.join(', '),
                  })
                }}
              </p>
              <p
                v-for="warning in change.warnings"
                :key="warning"
              >
                {{ warning }}
              </p>
            </li>
          </ul>
          <CandidateReview
            v-if="focused.status === 'planned'"
            ref="review"
            :key="focused.id"
            v-model="reviewRevision"
            :plan="focused"
            :blocked="blocked"
          />
          <label v-if="focused.status === 'planned'"
            >{{ t('apiBundles.releaseNote')
            }}<Textarea
              v-model="note"
              :placeholder="t('apiBundles.releaseNoteExample')"
              :auto-size="{ minRows: 2 }"
              :max-length="500"
              :textarea-attrs="{ 'aria-label': t('apiBundles.releaseNote') }"
          /></label>
        </template>
        <template #actions>
          <Button
            v-if="importStep === 1"
            type="primary"
            :disabled="!bundleDocument || working"
            @click="importStep = 2"
            >{{ t('apiBundles.continue') }}</Button
          >
          <template v-else-if="importStep === 2">
            <Button
              :disabled="working"
              @click="importStep = 1"
              >{{ t('apiBundles.chooseBundle') }}</Button
            >
            <Button
              type="primary"
              :disabled="status !== 'ready' || mappingChanged || working"
              @click="inspect"
            >
              {{ t('importCandidates.previewImport') }}
            </Button>
          </template>
          <Button
            v-else-if="focused?.status === 'planned' && reviewRevision"
            type="primary"
            :disabled="blocked || working || !!review?.isBusy()"
            @click="publish"
          >
            {{ t('apiBundles.publishChanges') }}
          </Button>
        </template>
      </WorkspaceDrawer>
      <Modal
        v-if="exportDialog"
        :visible="showDialogs"
        :title="t('apiBundles.exportPublishedApis')"
        :submit="t('apiBundles.downloadBundle')"
        :busy="working"
        :submit-disabled="status !== 'ready' || exportChanged"
        :error="actionError"
        wide
        @close="closeExport"
        @submit="download"
      >
        <Alert
          v-if="status !== 'ready'"
          type="warning"
          >{{ t(status === 'refreshing' ? 'pageView.refreshing' : 'pageView.stale') }}
          <Button
            v-if="status === 'stale'"
            :disabled="working"
            @click="refresh"
            >{{ t('oneTimeRecovery.retryRefresh') }}</Button
          ></Alert
        >
        <Alert
          v-else-if="exportChanged"
          type="warning"
          >{{ t('apiBundles.snapshotChanged') }}</Alert
        >
        <div style="display: grid; gap: 6px; font-size: 13px">
          <span>{{ t('apiBundles.sourceRelease') }}</span
          ><Select
            :key="versionSelectKey"
            :model-value="versionID"
            :placeholder="t('upstreamRelease.selectARelease')"
            :disabled="working"
            :aria-label="t('apiBundles.sourceRelease')"
            :options="
              data.releases.map((release) => ({
                value: release.id,
                label:
                  '#' + release.id + (release.active ? ' · ' + t('credentialsDialog.active') : ''),
              }))
            "
            @change="changeExportVersion"
          />
        </div>
        <label
          >{{ t('apiBundles.bundleName')
          }}<Input
            v-model="bundleName"
            :max-length="80"
            :input-attrs="{
              'aria-label': t('apiBundles.bundleName'),
              required: true,
              pattern: '[a-z](?:[a-z0-9.]|_|-)*',
            }"
            placeholder="orders-v1"
        /></label>
        <fieldset>
          <legend>{{ t('console.apis') }}</legend>
          <p
            v-if="!working && !releasedAPIs.length"
            class="muted"
          >
            {{ t('apiBundles.thisReleaseHasNoApis') }}
          </p>
          <CheckboxGroup
            v-model="selectedKeys"
            direction="vertical"
          >
            <Checkbox
              v-for="entry in releasedAPIs"
              :key="entry.key"
              :value="entry.key"
              >{{ entry.name }} · <code>{{ entry.method }} {{ entry.path }}</code></Checkbox
            >
          </CheckboxGroup>
        </fieldset>
      </Modal>
    </template>
  </PageView>
</template>

<style scoped>
.import-form,
.import-form label {
  display: grid;
  gap: 12px;
  min-width: 0;
}
.changes {
  padding-left: 1.3rem;
}
.changes li {
  margin-bottom: 0.65rem;
}
.changes p {
  margin: 0.2rem 0;
}
</style>
