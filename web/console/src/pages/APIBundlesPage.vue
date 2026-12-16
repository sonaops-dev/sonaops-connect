<script setup lang="ts">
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
  Tag,
  Textarea,
} from '@arco-design/web-vue'
import CandidateReview from '../api/CandidateReview.vue'
import MockRecovery from '../api/MockRecovery.vue'
import type { ReviewablePlan } from '../../../shared/src/api'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import PageView from '../../../shared/src/PageView.vue'
import { timestamp } from '../../../shared/src/api'
import { useAction, usePageData, type PageHeading } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { admin, type Upstream, type Version } from '../consoleAPI'

defineProps<{ heading: PageHeading }>()

interface BundleChange {
  key: string
  action: 'create' | 'update' | 'unchanged'
  method: string
  path: string
  changed_fields?: string[]
  exposed_fields?: string[]
  warnings?: string[]
  overwritten_draft_fields?: string[]
  source_upstream?: string
  target_upstream?: string
  affected_developers?: number
  affected_applications?: number
}

interface ImportPlan extends ReviewablePlan {
  id: string
  name: string
  revision: string
  status: 'planned' | 'published'
  base_version_id: number
  changes: BundleChange[]
  expires_at: string
  published_version_id?: number
}

const { data, busy, error, refresh, status } = usePageData(
  async () => {
    const [changeSets, releases, upstreams] = await Promise.all([
      admin.list<ImportPlan>('change-sets'),
      admin.list<Version>('versions'),
      admin.list<Upstream>('upstreams'),
    ])
    return { changeSets, releases, upstreams }
  },
  { changeSets: [], releases: [], upstreams: [] },
)
providePageVisibility(status, refresh)
const { busy: working, error: actionError, run } = useAction()
const bundleDocument = ref<unknown>()
const sourceUpstreams = ref<string[]>([])
const upstreamBindings = ref<Record<string, string>>({})
const selectedFile = ref<File>()
const fileInput = ref<HTMLInputElement>()
const savedImport = ref('')
const importSignature = computed(() =>
  JSON.stringify([bundleDocument.value, upstreamBindings.value]),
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
const focused = ref<ImportPlan>()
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
  const latest = data.value.changeSets.find((entry) => entry.id === plan.id)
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
const importPublished = ref(false)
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
function discardChanges(dirty: boolean) {
  return !dirty || window.confirm(t('draftSafety.discard'))
}
function canLeave() {
  if (working.value || review.value?.isBusy()) return false
  return discardChanges(importDirty.value || exportDirty.value || reviewDirty.value)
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
function closeReview() {
  if (!working.value && !review.value?.isBusy() && discardChanges(reviewDirty.value)) {
    focused.value = undefined
    note.value = ''
    reviewRevision.value = undefined
  }
}
function closeExport() {
  if (!working.value && discardChanges(exportDirty.value)) exportDialog.value = false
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

function restoreSelectedFile() {
  if (!fileInput.value) return
  const transfer = new DataTransfer()
  if (selectedFile.value) transfer.items.add(selectedFile.value)
  fileInput.value.files = transfer.files
}
function loadFile(file?: File) {
  if (!file) {
    restoreSelectedFile()
    return
  }
  if (!discardChanges(importDirty.value)) {
    restoreSelectedFile()
    return
  }
  return run(async () => {
    try {
      if (file.size > 4 * 1024 * 1024) throw new Error(t('apiBundles.selectABundleSmallerThan4Mib'))
      let document
      try {
        document = JSON.parse(await file.text())
      } catch {
        throw new Error(t('apiBundles.selectAValidSonaopsJsonBundle'))
      }
      if (!Array.isArray(document?.apis))
        throw new Error(t('apiBundles.theBundleMustContainAnApiList'))
      bundleDocument.value = document
      selectedFile.value = file
      upstreamBindings.value = {}
      savedImport.value = ''
      importPublished.value = false
      sourceUpstreams.value = [
        ...new Set<string>(
          document.apis
            .map((api: { upstream_key?: string }) => api?.upstream_key)
            .filter((key: unknown) => typeof key === 'string'),
        ),
      ].sort()
    } catch (error) {
      restoreSelectedFile()
      throw error
    }
  })
}
function inspect() {
  if (status.value !== 'ready' || mappingChanged.value || !bundleDocument.value) return
  importPublished.value = false
  const snapshot = JSON.parse(JSON.stringify(data.value.upstreams)) as Upstream[]
  return run(async () => {
    const upstream_bindings = Object.fromEntries(
      Object.entries(upstreamBindings.value).filter(([, target]) => target),
    )
    reviewRevision.value = undefined
    note.value = ''
    focused.value = await admin.send<ImportPlan>('bundles/plan', 'POST', {
      bundle: bundleDocument.value,
      upstream_bindings,
    })
    reviewUpstreams.value = upstreamSnapshot(focused.value, snapshot)
    savedImport.value = importSignature.value
    await refresh()
  })
}
function openPlan(plan: ImportPlan) {
  if (status.value !== 'ready') return
  actionError.value = ''
  note.value = ''
  reviewRevision.value = undefined
  focused.value = plan
  reviewUpstreams.value = upstreamSnapshot(plan)
}
function publish() {
  const plan = focused.value
  if (blocked.value || !plan || plan.status !== 'planned' || !reviewRevision.value) return
  return run(async () => {
    await admin.send('change-sets/' + plan.id + '/publish', 'POST', {
      revision: reviewRevision.value,
      note: note.value,
    })
    focused.value = undefined
    importPublished.value = true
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
function changeExportVersion(value: unknown) {
  if (status.value !== 'ready') return
  if (typeof value !== 'number' || value === versionID.value) return
  if (!discardChanges(selectedKeys.value.length > 0)) {
    versionSelectKey.value++
    return
  }
  versionID.value = value
  void loadReleasedAPIs()
}
function download() {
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
    :title="heading.title"
    :description="heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <template #actions
      ><Button
        type="primary"
        :disabled="status !== 'ready' || !data.releases.length"
        @click="openExport"
        >{{ t('apiBundles.exportApis') }}</Button
      ></template
    >
    <section class="panel padded">
      <h2>{{ t('apiBundles.importAConfigurationBundle') }}</h2>
      <Steps
        :current="focused?.status === 'published' || importPublished ? 3 : focused ? 2 : 1"
        size="small"
        class="import-steps"
      >
        <Step :title="t('apiBundles.chooseBundle')" />
        <Step :title="t('apiBundles.reviewChanges')" />
        <Step :title="t('apiBundles.publish')" />
      </Steps>
      <div class="action-row">
        <label
          >{{ t('apiBundles.bundleFile')
          }}<input
            ref="fileInput"
            type="file"
            accept=".json,application/json"
            :disabled="working"
            @change="loadFile(($event.target as HTMLInputElement).files?.[0])"
        /></label>
        <Button
          :disabled="status !== 'ready' || mappingChanged || !bundleDocument"
          :loading="working"
          @click="inspect"
          >{{ t('importCandidates.previewImport') }}</Button
        >
      </div>
      <p
        v-if="selectedFile"
        class="muted"
      >
        {{ selectedFile.name }}
      </p>
      <fieldset v-if="sourceUpstreams.length">
        <legend>{{ t('apiBundles.targetUpstreams') }}</legend>
        <div
          v-for="source in sourceUpstreams"
          :key="source"
          style="display: grid; gap: 6px; font-size: 13px"
        >
          <span
            ><code>{{ source }}</code></span
          ><Select
            v-model="upstreamBindings[source]"
            :disabled="working || status !== 'ready'"
            :aria-label="t('apiBundles.targetFor', { name: source })"
            allow-clear
            :placeholder="t('apiBundles.matchByIdentifier')"
            :options="
              publishedUpstreams.map((entry) => ({
                label: entry.name + ' · ' + entry.identifier,
                value: entry.identifier,
              }))
            "
          />
        </div>
      </fieldset>
      <Alert
        v-if="mappingChanged && status === 'ready'"
        type="warning"
        >{{ t('apiBundles.mappingChanged') }}</Alert
      >
      <Alert
        v-if="actionError && !focused && !exportDialog"
        type="error"
        >{{ actionError }}</Alert
      >
    </section>
    <section class="panel padded">
      <h2>{{ t('apiBundles.changeSets') }}</h2>
      <div
        v-if="data.changeSets.length"
        class="table-wrap"
      >
        <DataTable
          :rows="data.changeSets"
          :columns="[
            t('apiBundles.bundle'),
            t('common.status'),
            t('apiBundles.targetBase'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row, column }">
            <strong v-if="column === 0">{{ row.name }}</strong>
            <Tag
              v-else-if="column === 1"
              :color="row.status === 'published' ? 'green' : 'orange'"
              >{{ row.status }}</Tag
            >
            <template v-else-if="column === 2">#{{ row.base_version_id }}</template>
            <Button
              v-else
              type="text"
              :disabled="status !== 'ready'"
              @click="openPlan(row)"
              >{{ t('apiBundles.review') }}</Button
            >
          </template>
        </DataTable>
      </div>
      <EmptyState
        v-else
        :title="t('apiBundles.noImportsToReview')"
        :detail="t('apiBundles.chooseABundleToPreviewItsChanges')"
      />
    </section>
    <template #dialogs>
      <MockRecovery
        v-if="recoveryMock"
        :mock="recoveryMock"
        @close="closeRecoveryMock"
      />
      <Modal
        v-if="focused"
        :visible="showDialogs"
        :title="t('apiBundles.reviewBundle', { name: focused.name })"
        :busy="working || !!review?.isBusy()"
        :submit-disabled="blocked"
        :error="actionError"
        :submit="
          focused.status === 'planned' && reviewRevision
            ? t('apiBundles.publishChanges')
            : undefined
        "
        wide
        @close="closeReview"
        @submit="publish"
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
          v-else-if="reviewChanged"
          type="warning"
          >{{ t('apiBundles.snapshotChanged') }}</Alert
        >
        <p>
          {{ t('apiBundles.targetBaseRelease', { id: focused.base_version_id }) }} ·
          {{ focused.status }}
        </p>
        <p v-if="focused.published_version_id">
          {{ t('apiBundles.publishedRelease', { id: focused.published_version_id }) }}.
        </p>
        <p v-else>{{ t('apiBundles.reviewBy', { time: timestamp(focused.expires_at) }) }}.</p>
        <ul class="changes">
          <li
            v-for="change in focused.changes"
            :key="change.key"
          >
            <strong>{{ change.key }}</strong> · {{ change.action }} ·
            <code>{{ change.method }} {{ change.path }}</code>
            <p v-if="change.changed_fields?.length">
              {{
                t('apiBundles.changedConfiguration', { fields: change.changed_fields.join(', ') })
              }}
            </p>
            <p v-if="change.exposed_fields?.length">
              {{ t('apiBundles.newPublicFields', { fields: change.exposed_fields.join(', ') }) }}
            </p>
            <p v-if="change.source_upstream && change.source_upstream !== change.target_upstream">
              {{
                t('apiBundles.upstream', {
                  name: change.source_upstream + ' → ' + change.target_upstream,
                })
              }}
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
      </Modal>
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
.import-steps {
  margin: 16px 0;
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
