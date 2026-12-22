<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { computed, ref, watch } from 'vue'
import { Button, Checkbox, Input, Select, Textarea, Upload } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute, Projection, Schema } from '../../../shared/src/api'
import { businessPath } from './publicRoutePath'
import { useAction } from '../../../shared/src/pageData'
import type { LoadStatus } from '../../../shared/src/pageData'
import { admin } from '../consoleAPI'
import type { GroupChoice, ServiceChoice } from '../consoleAPI'

import { productLabel, servicesForGroup } from '../products'

const props = defineProps<{
  groups: GroupChoice[]
  services: ServiceChoice[]
  blocked?: boolean
  loadStatus?: LoadStatus
  loadError?: string
  reloadBusy?: boolean
  reload?: () => void
}>()
const emit = defineEmits<{
  close: []
  created: []
  review: [
    route: APIRoute,
    notices: string[],
    saveReview: (route: APIRoute) => void,
    firstReview: boolean,
  ]
}>()

interface Candidate {
  id: string
  source: { method: string; path: string; pointer: string; operation_id?: string }
  status: 'ready' | 'needs_review' | 'unsupported' | 'conflict'
  route?: APIRoute
  diagnostics: { code: string; message: string; pointer: string; suggestion: string }[]
}

interface ImportDraft {
  candidate_id: string
  key: string
  route: Omit<APIRoute, 'key'>
}

interface ImportSelection extends ImportDraft {
  confirm_public_fields: true
}

const draft = ref({ group_id: '', service_id: '', format: 'openapi', document: '' })
const candidates = ref<Candidate[]>()
const reviewed = ref<Record<string, APIRoute>>({})
const selected = ref<string[]>([])
function hasChanges() {
  return Boolean(
    draft.value.document || draft.value.group_id || draft.value.service_id || candidates.value,
  )
}
function dependencies() {
  return { group: draft.value.group_id, service: draft.value.service_id }
}
defineExpose({ hasChanges, dependencies })
const availableServices = computed(() =>
  servicesForGroup(props.groups, draft.value.group_id, props.services).filter(
    (service) => service.enabled && service.published_config?.revision,
  ),
)
const serviceAvailable = computed(() =>
  availableServices.value.find((row) => row.id === draft.value.service_id),
)
watch(
  () => draft.value.group_id,
  () => {
    if (!serviceAvailable.value) draft.value.service_id = ''
  },
)
interface PlanInput {
  source: typeof draft.value
  selections: ImportSelection[]
}
const plan = ref<{
  input: PlanInput
  digest: string
  drafts: ImportDraft[]
}>()
const { busy, error, run } = useAction()
const statusLabel = {
  ready: 'importCandidates.ready',
  needs_review: 'importCandidates.needsReview',
  unsupported: 'importCandidates.unsupported',
  conflict: 'importCandidates.conflict',
} as const
function candidatePath(candidate: Candidate) {
  const path = (reviewed.value[candidate.id] || candidate.route)?.path
  return path && businessPath(path) ? path : ''
}
watch(
  draft,
  () => {
    candidates.value = undefined
    reviewed.value = {}
    selected.value = []
    plan.value = undefined
  },
  { deep: true },
)

async function readDocument(file?: File) {
  if (!file) return
  await run(async () => {
    if (file.size > 512 * 1024) throw new Error(t('importCandidates.useAFileOf512KbOrLess'))
    draft.value.document = await file.text()
  })
}

function analyze() {
  if (props.blocked) return
  if (!draft.value.group_id || !serviceAvailable.value) {
    error.value = t('importCandidates.selectAnApiGroupAndServiceBeforePreviewing')
    return
  }
  return run(async () => {
    candidates.value = (
      await admin.send<{ candidates: Candidate[] }>('import', 'POST', draft.value)
    ).candidates
    reviewed.value = {}
    selected.value = []
    plan.value = undefined
  })
}

function review(candidate: Candidate) {
  if (props.blocked) return
  const route = reviewed.value[candidate.id] || candidate.route
  if (!route) return
  const firstReview = !reviewed.value[candidate.id]
  const path = businessPath(route.path)
  const derivedKey = path
    ? (route.method.toLowerCase() + '-' + path.toLowerCase().replace(/[^a-z0-9]+/g, '-'))
        .replace(/-+/g, '-')
        .slice(0, 65)
        .replace(/-$/, '')
    : ''
  emit(
    'review',
    { ...route, key: route.key || derivedKey },
    candidate.diagnostics.map((entry) => entry.message),
    (edited) => {
      reviewed.value[candidate.id] = edited
      selected.value = selected.value.filter((id) => id !== candidate.id)
      plan.value = undefined
    },
    firstReview,
  )
}

function previewBatch() {
  if (props.blocked) return
  if (!serviceAvailable.value || !selected.value.length) return
  return run(async () => {
    const selections = selected.value.map((id): ImportSelection => {
      const draft = reviewed.value[id]
      if (!draft?.key) throw new Error(t('importCandidates.keyRequired'))
      const { key, product: _product, product_id: _productID, ...route } = draft
      return { candidate_id: id, key, route, confirm_public_fields: true }
    })
    const input: PlanInput = { source: { ...draft.value }, selections }
    const preview = await admin.send<Omit<NonNullable<typeof plan.value>, 'input'>>(
      'import/plan',
      'POST',
      input,
    )
    plan.value = { ...preview, input }
  })
}

function selectCandidate(id: string, checked: boolean) {
  selected.value = checked
    ? [...selected.value, id]
    : selected.value.filter((candidate) => candidate !== id)
}

function createDrafts() {
  if (props.blocked) return
  const preview = plan.value
  if (!preview) return
  return run(async () => {
    await admin.send('import/apply', 'POST', { plan: preview.input, digest: preview.digest })
    emit('created')
  })
}

function publicFields(schema?: Schema, projection?: Projection, path = '$'): string[] {
  if (!schema) return []
  const fields = Object.entries(schema.properties ?? {})
  if (fields.length) {
    return fields.flatMap(([name, field]) =>
      publicFields(field, projection?.properties?.[name], path + '.' + name),
    )
  }
  if (schema.items) return publicFields(schema.items, projection?.items, path + '[]')
  const source = projection?.expression ? 'CEL' : projection?.from
  return [source ? path + ' ← ' + source : path]
}

function responseFields(route: APIRoute) {
  const result = route.public_response
  return [
    ...publicFields(result.schema, result.mapping),
    ...Object.entries(result.events ?? {}).flatMap(([name, event]) =>
      publicFields(event.schema, event.mapping, name),
    ),
    ...(result.raw?.media_types ?? []),
  ]
}

function requestFields(route: APIRoute) {
  return [
    ...(['path', 'query', 'headers'] as const).flatMap((location) =>
      Object.keys(route.public_request[location] ?? {}).map((name) => location + '.' + name),
    ),
    ...publicFields(route.public_request.body, undefined, 'body'),
    ...(route.public_request.raw?.media_types ?? []),
  ]
}
</script>

<template>
  <PageView
    :parent="{ title: 'API', href: '#apis', back: () => !busy && emit('close') }"
    :title="t('importCandidates.importAnApiContract')"
    :load-status="loadStatus"
    :load-error="loadError"
    :reload-busy="reloadBusy"
    :reload="reload"
  >
    <p
      v-if="blocked"
      role="status"
    >
      {{ t('pageView.writeUnavailable') }}
    </p>

    <section class="panel padded">
      <form
        class="dialog-form"
        @submit.prevent="analyze"
      >
        <fieldset
          :disabled="busy || !!plan"
          class="form-grid source-fields"
        >
          <div class="source-field">
            <span>{{ t('importCandidates.format') }}</span>
            <Select
              v-model="draft.format"
              :disabled="busy || !!plan"
              :aria-label="t('importCandidates.format')"
              :options="[
                { label: t('importCandidates.openapiYamlOrJson'), value: 'openapi' },
                { label: t('importCandidates.jsonRequestResponseExample'), value: 'json' },
              ]"
            />
          </div>
          <div class="source-field">
            <span>{{ t('routeForm.apiGroup') }}</span>
            <Select
              v-model="draft.group_id"
              :disabled="busy || !!plan"
              :aria-label="t('routeForm.apiGroup')"
              :placeholder="t('routeForm.selectGroup')"
              :options="groups.map((group) => ({ label: productLabel(group), value: group.id }))"
            />
          </div>
          <div class="source-field">
            <span>{{ t('routeForm.service') }}</span>
            <Select
              v-model="draft.service_id"
              :disabled="busy || !!plan"
              :aria-label="t('routeForm.service')"
              :placeholder="t('routeForm.selectService')"
              :options="availableServices.map((row) => ({ label: row.name, value: row.id }))"
            />
          </div>
          <Upload
            :file-list="[]"
            :auto-upload="false"
            :show-file-list="false"
            :limit="1"
            :disabled="busy || blocked"
            accept=".yaml,.yml,.json"
            @change="(_, item) => readDocument(item.file)"
          >
            <template #upload-button>
              <Button :disabled="busy || blocked">{{ t('importCandidates.chooseFile') }}</Button>
            </template>
          </Upload>
        </fieldset>
        <label>
          {{ t('importCandidates.sourceDocument') }}
          <Textarea
            v-model="draft.document"
            :disabled="busy || !!plan"
            :placeholder="t('importCandidates.pasteAnOpenapiDocumentOrJsonExample')"
            :textarea-attrs="{
              rows: 10,
              required: true,
              spellcheck: false,
              'aria-label': t('importCandidates.sourceDocument'),
            }"
          />
          <small v-if="draft.format === 'json'">{{
            t('importCandidates.useRequestOrResponseObjectsAndProvideA')
          }}</small>
        </label>
        <div>
          <Button
            type="primary"
            html-type="submit"
            :loading="busy"
            :disabled="blocked || !!plan"
            >{{ t('importCandidates.previewImport') }}</Button
          >
        </div>
      </form>
    </section>
    <p
      v-if="error"
      class="error-notice"
      role="alert"
    >
      {{ error }}
    </p>
    <section
      v-if="candidates && !plan"
      class="panel padded"
    >
      <h2>{{ t('importCandidates.importCandidates') }}</h2>
      <p v-if="!candidates.length">
        {{ t('importCandidates.theDocumentDidNotHaveSupportedOperations') }}
      </p>
      <div
        v-for="candidate in candidates"
        :key="candidate.id"
        class="candidate"
      >
        <div class="action-row">
          <span v-if="candidate.route">{{ candidate.route.name }}</span>
          <code>{{ candidate.source.method }} {{ candidate.source.path }}</code>
          <StatusText
            :status="
              candidate.status === 'ready'
                ? 'success'
                : candidate.status === 'needs_review'
                  ? 'warning'
                  : 'danger'
            "
            :text="t(statusLabel[candidate.status])"
          />
          <Button
            v-if="
              candidate.route &&
              candidate.status !== 'unsupported' &&
              candidate.status !== 'conflict'
            "
            type="text"
            :disabled="busy || blocked"
            @click="review(candidate)"
            >{{ t('importCandidates.reviewDraft') }}</Button
          >
        </div>
        <p v-if="candidatePath(candidate)">
          {{ t('routeForm.publicPathPreview') }}
          <code>{{ candidatePath(candidate) }}</code>
        </p>
        <p class="muted">
          <code>{{ candidate.source.pointer }}</code
          >{{ candidate.source.operation_id ? ' · ' + candidate.source.operation_id : '' }}
        </p>
        <ul v-if="candidate.diagnostics.length">
          <li
            v-for="entry in candidate.diagnostics"
            :key="entry.code + entry.pointer + entry.message"
          >
            <code>{{ entry.code }} {{ entry.pointer }}</code> {{ entry.message }}
            <p v-if="entry.suggestion">{{ entry.suggestion }}</p>
          </li>
        </ul>
        <Checkbox
          v-if="reviewed[candidate.id]"
          :model-value="selected.includes(candidate.id)"
          :disabled="busy"
          @change="(checked) => selectCandidate(candidate.id, checked === true)"
          >{{
            t('importCandidates.confirmSelection', {
              operation: candidate.source.method + ' ' + candidate.source.path,
            })
          }}</Checkbox
        >
      </div>
      <Button
        type="primary"
        :disabled="blocked || !selected.length"
        :loading="busy"
        @click="previewBatch"
      >
        {{ t('importCandidates.previewBatch') }}
      </Button>
    </section>
    <section
      v-if="plan"
      class="panel padded"
    >
      <h2>{{ t('importCandidates.previewBatch') }}</h2>
      <p>
        {{ t('importCandidates.digest') }} <code>{{ plan.digest }}</code>
      </p>
      <details
        v-for="row in plan.drafts"
        :key="row.candidate_id"
        class="candidate"
        open
      >
        <summary>
          <span>{{ row.route.name }}</span> ·
          <code>{{ row.route.method }} {{ row.route.path }}</code>
        </summary>
        <p>
          {{ t('apIs.stableApiKey') }} <code>{{ row.key }}</code>
        </p>
        <p>{{ t('routeForm.publicRequest') }}</p>
        <ul>
          <li
            v-for="field in requestFields(row.route)"
            :key="field"
          >
            <code>{{ field }}</code>
          </li>
        </ul>
        <ul>
          <li
            v-for="binding in row.route.bindings"
            :key="binding.target"
          >
            <code>{{ binding.target }} ← {{ binding.source.ref || binding.source.kind }}</code>
          </li>
        </ul>
        <p>{{ t('routeForm.publicResponse') }}</p>
        <ul>
          <li
            v-for="field in responseFields(row.route)"
            :key="field"
          >
            <code>{{ field }}</code>
          </li>
        </ul>
        <p v-if="row.route.public_response.raw">{{ t('raw.responseBoundary') }}</p>
      </details>
      <div class="action-row">
        <Button
          :disabled="busy"
          @click="plan = undefined"
          >{{ t('apIs.backToCandidates') }}</Button
        >
        <Button
          type="primary"
          :loading="busy"
          :disabled="blocked"
          @click="createDrafts"
          >{{ t('importCandidates.createBatch') }}</Button
        >
      </div>
    </section>
  </PageView>
</template>

<style scoped>
.source-fields {
  border: 0;
  min-width: 0;
  margin: 0;
  padding: 0;
}
.source-field {
  display: grid;
  gap: 6px;
  font-size: 13px;
}
.candidate {
  padding-block: 10px;
  border-bottom: 1px solid var(--line);
}
.candidate ul {
  padding-inline-start: 25px;
}
</style>
