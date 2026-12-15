<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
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

interface ImportPlan {
  id: string
  name: string
  revision: string
  status: 'planned' | 'published'
  base_version_id: number
  changes: BundleChange[]
  expires_at: string
  published_version_id?: number
}

const { data, busy, error, refresh } = usePageData(async () => {
  const [changeSets, releases, upstreams] = await Promise.all([
    admin.list<ImportPlan>('change-sets'),
    admin.list<Version>('versions'),
    admin.list<Upstream>('upstreams'),
  ])
  return { changeSets, releases, upstreams }
}, { changeSets: [], releases: [], upstreams: [] })
const { busy: working, error: actionError, run } = useAction()
const bundleDocument = ref<unknown>()
const sourceUpstreams = ref<string[]>([])
const upstreamBindings = ref<Record<string, string>>({})
const publishedUpstreams = computed(() => data.value.upstreams.filter((entry) => entry.enabled && entry.published))
const focused = ref<ImportPlan>()
const exportDialog = ref(false)
const versionID = ref(0)
const selectedKeys = ref<string[]>([])
const bundleName = ref('')
const note = ref('')
const activeVersion = computed(() => data.value.releases.find((entry) => entry.active)?.id)
interface ReleasedAPI { key: string; name: string; method: string; path: string }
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

function loadFile(file?: File) {
  bundleDocument.value = undefined
  sourceUpstreams.value = []
  upstreamBindings.value = {}
  if (!file) return
  return run(async () => {
    if (file.size > 4 * 1024 * 1024) throw new Error('Select a bundle smaller than 4 MiB.')
    let document
    try {
      document = JSON.parse(await file.text())
    } catch {
      throw new Error('Select a valid Sonaops JSON bundle.')
    }
    if (!Array.isArray(document?.apis)) throw new Error('The bundle must contain an API list.')
    bundleDocument.value = document
    sourceUpstreams.value = [...new Set<string>(document.apis.map((api: { upstream_key?: string }) => api?.upstream_key)
      .filter((key: unknown) => typeof key === 'string'))].sort()
  })
}
function inspect() {
  if (!bundleDocument.value) return
  return run(async () => {
    const upstream_bindings = Object.fromEntries(Object.entries(upstreamBindings.value).filter(([, target]) => target))
    focused.value = await admin.send<ImportPlan>('bundles/plan', 'POST', { bundle: bundleDocument.value, upstream_bindings })
    await refresh()
  })
}
function openPlan(plan: ImportPlan) {
  actionError.value = ''
  note.value = ''
  focused.value = plan
}
function publish() {
  const plan = focused.value
  if (!plan || plan.status !== 'planned') return
  return run(async () => {
    await admin.send('change-sets/' + plan.id + '/publish', 'POST', { revision: plan.revision, note: note.value })
    focused.value = undefined
    await refresh()
  }, 'Change set published')
}
function openExport() {
  actionError.value = ''
  versionID.value = activeVersion.value ?? 0
  selectedKeys.value = []
  bundleName.value = ''
  exportDialog.value = true
  void loadReleasedAPIs()
}
function download() {
  return run(async () => {
    if (!selectedKeys.value.length) throw new Error('Select at least one API.')
    const bundle = await admin.send('bundles/export', 'POST', {
      name: bundleName.value, version_id: versionID.value, api_keys: selectedKeys.value,
    })
    const url = URL.createObjectURL(new Blob([JSON.stringify(bundle, null, 2) + '\n'], { type: 'application/json' }))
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
  <PageView :title="heading.title" :description="heading.description" :busy="busy" :error="error" :reload="refresh">
    <template #actions><Button type="primary" :disabled="!data.releases.length" @click="openExport">Export APIs</Button></template>
    <section class="panel padded">
      <h2>Import a configuration bundle</h2>
      <div class="action-row">
        <label>Bundle file<input type="file" accept=".json,application/json" @change="loadFile(($event.target as HTMLInputElement).files?.[0])" /></label>
        <Button :disabled="!bundleDocument" :loading="working" @click="inspect">Preview import</Button>
      </div>
      <fieldset v-if="sourceUpstreams.length">
        <legend>Target upstreams</legend>
        <label v-for="source in sourceUpstreams" :key="source">
          <code>{{ source }}</code>
          <select v-model="upstreamBindings[source]">
            <option :value="undefined">Match by identifier</option>
            <option v-for="entry in publishedUpstreams" :key="entry.id" :value="entry.identifier">{{ entry.name }} · {{ entry.identifier }}</option>
          </select>
        </label>
      </fieldset>
      <p v-if="actionError && !focused && !exportDialog" class="error-notice" role="alert">{{ actionError }}</p>
    </section>
    <section class="panel padded">
      <h2>Change sets</h2>
      <div v-if="data.changeSets.length" class="table-wrap">
        <table>
          <thead><tr><th>Bundle</th><th>Status</th><th>Target base</th><th>Actions</th></tr></thead>
          <tbody>
            <tr v-for="plan in data.changeSets" :key="plan.id">
              <td><strong>{{ plan.name }}</strong></td><td>{{ plan.status }}</td>
              <td>#{{ plan.base_version_id }}</td>
              <td><Button type="text" @click="openPlan(plan)">Review</Button></td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="muted">No imports to review.</p>
    </section>
    <template #dialogs>
      <Modal v-if="focused" :title="'Review ' + focused.name" :busy="working"
        :error="actionError" :submit="focused.status === 'planned' ? 'Publish changes' : undefined"
        wide @close="focused = undefined" @submit="publish">
        <p>Target base #{{ focused.base_version_id }} · {{ focused.status }}</p>
        <p v-if="focused.published_version_id">Published as release #{{ focused.published_version_id }}.</p>
        <p v-else>Review by {{ timestamp(focused.expires_at) }}.</p>
        <ul class="changes">
          <li v-for="change in focused.changes" :key="change.key">
            <strong>{{ change.key }}</strong> · {{ change.action }} · <code>{{ change.method }} {{ change.path }}</code>
            <p v-if="change.changed_fields?.length">Changed configuration · {{ change.changed_fields.join(', ') }}</p>
            <p v-if="change.exposed_fields?.length">New public fields · {{ change.exposed_fields.join(', ') }}</p>
            <p v-if="change.source_upstream && change.source_upstream !== change.target_upstream">
              Upstream · {{ change.source_upstream }} → {{ change.target_upstream }}
            </p>
            <p v-if="change.affected_developers || change.affected_applications">
              Impact · {{ change.affected_developers ?? 0 }} developers and {{ change.affected_applications ?? 0 }} applications
            </p>
            <p v-if="change.overwritten_draft_fields?.length">Replaces prior published draft fields · {{ change.overwritten_draft_fields.join(', ') }}</p>
            <p v-for="warning in change.warnings" :key="warning">{{ warning }}</p>
          </li>
        </ul>
        <label v-if="focused.status === 'planned'">Release note<textarea v-model="note" rows="2" maxlength="500" /></label>
      </Modal>
      <Modal v-if="exportDialog" title="Export published APIs" submit="Download bundle" :busy="working"
        :error="actionError" wide @close="exportDialog = false" @submit="download">
        <label>Source release
          <select v-model.number="versionID" :disabled="working" @change="loadReleasedAPIs">
            <option v-for="release in data.releases" :key="release.id" :value="release.id">#{{ release.id }}{{ release.active ? ' · Active' : '' }}</option>
          </select>
        </label>
        <label>Bundle name<input v-model="bundleName" required maxlength="80" pattern="[a-z](?:[a-z0-9.]|_|-)*" placeholder="orders-v1" /></label>
        <fieldset>
          <legend>APIs</legend>
          <p v-if="!working && !releasedAPIs.length" class="muted">This release has no APIs.</p>
          <label v-for="entry in releasedAPIs" :key="entry.key" class="choice">
            <input v-model="selectedKeys" :value="entry.key" type="checkbox" />
            {{ entry.name }} · <code>{{ entry.method }} {{ entry.path }}</code>
          </label>
        </fieldset>
      </Modal>
    </template>
  </PageView>
</template>

<style scoped>
.choice { display: flex; align-items: center; gap: .4rem; margin: .4rem 0; }
.changes { padding-left: 1.3rem; }
.changes li { margin-bottom: .65rem; }
.changes p { margin: .2rem 0; }
</style>
