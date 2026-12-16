<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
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
import type { ReviewablePlan } from '../../../shared/src/api'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import PageView from '../../../shared/src/PageView.vue'
import { timestamp } from '../../../shared/src/api'
import { useAction, usePageData, type PageHeading } from '../../../shared/src/pageData'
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

const { data, busy, error, refresh } = usePageData(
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
const focused = ref<ImportPlan>()
const reviewRevision = ref<string>()
const importPublished = ref(false)
const exportDialog = ref(false)
const versionID = ref(0)
const selectedKeys = ref<string[]>([])
const bundleName = ref('')
const note = ref('')
const review = useTemplateRef('review')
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
  if (!bundleDocument.value) return
  importPublished.value = false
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
    savedImport.value = importSignature.value
    await refresh()
  })
}
function openPlan(plan: ImportPlan) {
  actionError.value = ''
  note.value = ''
  reviewRevision.value = undefined
  focused.value = plan
}
function publish() {
  const plan = focused.value
  if (!plan || plan.status !== 'planned' || !reviewRevision.value) return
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
  actionError.value = ''
  versionID.value = activeVersion.value ?? 0
  initialExportVersion.value = versionID.value
  selectedKeys.value = []
  bundleName.value = ''
  exportDialog.value = true
  void loadReleasedAPIs()
}
function changeExportVersion(value: unknown) {
  if (typeof value !== 'number' || value === versionID.value) return
  if (!discardChanges(selectedKeys.value.length > 0)) {
    versionSelectKey.value++
    return
  }
  versionID.value = value
  void loadReleasedAPIs()
}
function download() {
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
    :busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <template #actions
      ><Button
        type="primary"
        :disabled="!data.releases.length"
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
          :disabled="!bundleDocument"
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
            :disabled="working"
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
      <Modal
        v-if="focused"
        :title="t('apiBundles.reviewBundle', { name: focused.name })"
        :busy="working || !!review?.isBusy()"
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
        :title="t('apiBundles.exportPublishedApis')"
        :submit="t('apiBundles.downloadBundle')"
        :busy="working"
        :error="actionError"
        wide
        @close="closeExport"
        @submit="download"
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
