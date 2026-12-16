<script setup lang="ts">
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  Alert,
  Badge,
  Button,
  Doption,
  Dropdown,
  Input,
  Select,
  Table,
  Tag,
} from '@arco-design/web-vue'
import Modal from '../../../shared/src/Modal.vue'
import { IconPlus } from '@arco-design/web-vue/es/icon'
import EmptyState from '../../../shared/src/EmptyState.vue'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute, Projection, RequestSpec, Schema } from '../../../shared/src/api'
import { useAction, usePageData } from '../../../shared/src/pageData'
import type { PageHeading } from '../../../shared/src/pageData'
import { useSearch } from '../../../shared/src/useSearch'
import EnableDialog from '../EnableDialog.vue'
import RouteForm from '../RouteForm.vue'
import TaskTemplate from '../api/TaskTemplate.vue'
import ImportCandidates from '../api/ImportCandidates.vue'
import CandidateReview from '../api/CandidateReview.vue'
import type { ReviewablePlan } from '../../../shared/src/api'
import EffectiveGovernanceView from '../api/EffectiveGovernance.vue'
import type { EffectiveGovernance } from '../../../shared/src/api'
import TestEvidence from '../api/TestEvidence.vue'
import TestWorkbench from '../api/TestWorkbench.vue'
import { admin } from '../consoleAPI'
import type { Group, Upstream, UpstreamChoice } from '../consoleAPI'
import { useEnable } from '../useEnable'

defineProps<{ heading: PageHeading }>()
const access = useConsoleAccess()
const { data, busy, error, refresh } = usePageData(
  async () => {
    const [apis, groups, upstreams] = await Promise.all([
      admin.list<APIRoute>('apis'),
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
    return { apis, groups: knownGroups, upstreams: knownUpstreams }
  },
  { apis: [], groups: [], upstreams: [] },
)

const { busy: saving, error: actionError, run } = useAction()
const route = ref<APIRoute>()
const routeID = ref('')
const importOpen = ref(false)
const taskOpen = ref(false)
const warnings = ref<string[]>([])
const importedResponse = ref<{ schema: Schema; mapping: Projection }>()
const importedRequest = ref<{ request: RequestSpec; bindings: APIRoute['bindings'] }>()
const testing = ref<APIRoute>()
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)
const { search, matches } = useSearch()
const method = ref('')
const group = ref('')
const publication = ref('')
const selected = ref<string[]>([])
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
function taskCreated() {
  taskOpen.value = false
  return refresh()
}
function preview(ids: string[]) {
  return run(async () => {
    reviewRevision.value = undefined
    plan.value = await admin.send('publish/plan', 'POST', { api_ids: ids })
    releaseNote.value = ''
  })
}
function publish() {
  if (!plan.value || plan.value.validation_error || !reviewRevision.value) return
  return run(async () => {
    await admin.send('change-sets/' + plan.value!.id + '/publish', 'POST', {
      revision: reviewRevision.value,
      note: releaseNote.value,
    })
    plan.value = undefined
    selected.value = []
    await refresh()
  })
}
function copy(row: APIRoute) {
  open(row)
  routeID.value = ''
  if (!route.value) return
  delete route.value.key
  delete route.value.revision
  delete route.value.generation
  route.value.name += ' (copy)'
  initialRoute.value = ''
}
const currentPage = ref(1)
const entries = computed(() =>
  data.value.apis.filter(
    (row) =>
      matches([row.name, row.path, row.group, row.method]) &&
      (!method.value || row.method === method.value) &&
      (!group.value || row.group_id === group.value) &&
      (!publication.value || row.publication_status === publication.value),
  ),
)
watch([search, method, group, publication], () => {
  currentPage.value = 1
})
const columns = computed(() => [
  { title: t('apIs.nameRoute'), dataIndex: 'name', slotName: 'route', width: 300, minWidth: 180 },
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
    width: 220,
    fixed: 'right' as const,
  },
])
const initialRoute = ref('')
const activeSection = ref('api-base')
const expandedAdvanced = ref<string[]>([])
let pendingInvalidFocus = false
let reportingValidity = false
function focusInvalid(event: Event) {
  if (reportingValidity) return
  event.preventDefault()
  if (pendingInvalidFocus) return
  const target = event.target
  if (
    !(
      target instanceof HTMLInputElement ||
      target instanceof HTMLTextAreaElement ||
      target instanceof HTMLSelectElement
    )
  )
    return
  pendingInvalidFocus = true
  const section = target.closest('section[id]')
  if (section) activeSection.value = section.id
  if (target.closest('.advanced-settings')) expandedAdvanced.value = ['advanced']
  void nextTick(() => {
    target.focus()
    reportingValidity = true
    target.reportValidity()
    reportingValidity = false
    pendingInvalidFocus = false
  })
}
const dirty = computed(() => !!route.value && JSON.stringify(route.value) !== initialRoute.value)
function canLeave() {
  return !dirty.value || window.confirm(t('apIs.discardUnsavedApiChanges'))
}
defineExpose({ canLeave })
function closeEditor() {
  if (canLeave()) route.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))

function newRoute(): APIRoute {
  return {
    name: '',
    description: '',
    group_id: '',
    upstream_id: '',
    method: 'GET',
    path: '/api/',
    upstream_method: 'GET',
    upstream_path: '/',
    timeout_ms: 0,
    rate_per_minute: 0,
    public_request: { format: 'none' },
    upstream_request: { format: 'none' },
    bindings: [],
    public_response: { mode: 'single', format: 'json', status: 200 },
    outcome: { success_statuses: [200], errors: [] },
  }
}

function open(row?: APIRoute) {
  activeSection.value = 'api-base'
  expandedAdvanced.value = []
  actionError.value = ''
  warnings.value = []
  importedResponse.value = undefined
  importedRequest.value = undefined
  routeID.value = row?.id ?? ''
  if (!row) {
    route.value = newRoute()
    initialRoute.value = JSON.stringify(route.value)
    return
  }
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
  route.value = {
    ...newRoute(),
    ...JSON.parse(JSON.stringify(spec)),
  }
  route.value!.bindings ??= []
  route.value!.outcome.errors ??= []
  initialRoute.value = JSON.stringify(route.value)
}

function review(candidate: APIRoute, notices: string[]) {
  open(candidate)
  routeID.value = ''
  warnings.value = notices
  const imported = route.value
  if (!imported) return
  if (imported.public_request.raw) {
    importedRequest.value = undefined
  } else {
    importedRequest.value = { request: imported.public_request, bindings: imported.bindings }
    imported.public_request = { format: 'none' }
    imported.bindings = []
  }
  const response = imported.public_response
  if (response?.schema && response.mapping) {
    importedResponse.value = { schema: response.schema, mapping: response.mapping }
    imported.public_response = { mode: 'single', format: 'json', status: response.status }
  }
  initialRoute.value = JSON.stringify(route.value)
}

function save(stay = false) {
  if (!route.value) return
  if (!route.value.group_id || !route.value.upstream_id) {
    actionError.value = t('apIs.selectAnApiGroupAndUpstreamBeforeSaving')
    activeSection.value = 'api-base'
    void nextTick(() =>
      document
        .querySelector<HTMLElement>(
          !route.value?.group_id ? '[aria-label="API group"]' : '[aria-label="Upstream"]',
        )
        ?.focus(),
    )
    return
  }
  return run(async () => {
    const id = routeID.value
    const saved = await admin.send<APIRoute>(
      id ? 'apis/' + id : 'apis',
      id ? 'PUT' : 'POST',
      route.value,
    )
    if (stay) {
      open(saved)
      activeSection.value = 'api-test'
    } else route.value = undefined
    await refresh()
  }, t('apIs.apiDraftSaved'))
}
</script>

<template>
  <TaskTemplate
    v-if="taskOpen"
    :groups="data.groups"
    :upstreams="data.upstreams"
    @close="taskOpen = false"
    @created="taskCreated"
  />
  <PageView
    v-if="route"
    :title="routeID ? t('apIs.editApi') : t('apIs.newApi')"
    :description="t('apIs.configureAndSaveADraftApiContract')"
  >
    <template #actions
      ><Button
        :disabled="saving"
        @click="closeEditor"
        >{{ importOpen ? t('apIs.backToCandidates') : t('importCandidates.backToApis') }}</Button
      ></template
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
      class="dialog-form"
      novalidate
      @submit.prevent="save(false)"
      @invalid.capture="focusInvalid"
    >
      <section class="panel padded">
        <label
          >{{ t('apIs.stableApiKey')
          }}<Input
            v-model="route.key"
            :readonly="Boolean(routeID)"
            :max-length="80"
            placeholder="orders.get-detail"
        /></label>
      </section>
      <RouteForm
        v-model:section="activeSection"
        v-model:expanded-advanced="expandedAdvanced"
        :route="route"
        :groups="data.groups"
        :upstreams="data.upstreams"
        :imported-response="importedResponse"
        :imported-request="importedRequest"
      >
        <template #test>
          <TestEvidence
            :evidence="data.apis.find((a) => a.id === routeID)?.test_evidence"
            :revision="dirty ? undefined : route.revision"
            :upstream-revision="route.upstream_revision"
          />
          <p>{{ t('workspace.saveBeforeTest') }}</p>
          <Button
            :loading="saving"
            @click="save(true)"
            >{{ t('workspace.saveAndTest') }}</Button
          >
          <TestWorkbench
            v-if="routeID && !dirty"
            :route="{ ...route, id: routeID }"
            embedded
          />
        </template>
      </RouteForm>
      <div class="editor-actions">
        <p
          v-if="actionError"
          class="error-notice"
          role="alert"
        >
          {{ actionError }}
        </p>
        <Button
          :disabled="saving"
          @click="closeEditor"
          >{{ t('common.cancel') }}</Button
        >
        <Button
          type="primary"
          html-type="submit"
          :loading="saving"
          >{{ t('apIs.saveDraft') }}</Button
        >
      </div>
    </form>
  </PageView>

  <ImportCandidates
    v-show="!route"
    v-if="importOpen"
    :groups="data.groups"
    :upstreams="data.upstreams"
    @review="review"
    @close="importOpen = false"
  />

  <TestWorkbench
    v-else-if="testing"
    :route="testing"
    @close="testing = undefined"
  />

  <PageView
    v-else-if="!route"
    :title="heading.title"
    :description="heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <template #actions>
      <Button
        v-if="access.can('apis:write')"
        @click="taskOpen = true"
        >{{ t('task.template') }}</Button
      >
      <Button
        v-if="selected.length && access.can('releases:publish')"
        @click="preview(selected)"
        >{{ t('workspace.publishSelected') }} ({{ selected.length }})</Button
      >
      <Button
        v-if="access.isAdmin()"
        @click="importOpen = true"
        >{{ t('apIs.importApi') }}</Button
      >
      <Button
        v-if="access.isAdmin()"
        type="primary"
        @click="open()"
        ><template #icon><IconPlus /></template>{{ t('apIs.newApi') }}</Button
      >
    </template>
    <section class="panel">
      <div class="toolbar">
        <Input
          v-model="search"
          allow-clear
          :placeholder="t('common.filterList')"
          :input-attrs="{ 'aria-label': t('common.filterList') }"
          style="max-width: 280px"
        />
        <Select
          v-model="method"
          allow-clear
          :placeholder="t('apIs.allMethods')"
          :aria-label="t('apIs.filterByMethod')"
          :options="['GET', 'POST', 'PUT', 'PATCH', 'DELETE']"
          style="width: 150px"
        />
        <Select
          v-model="group"
          allow-clear
          :placeholder="t('apIs.allGroups')"
          :aria-label="t('apIs.filterByGroup')"
          :options="data.groups.map((row) => ({ label: row.name, value: row.id }))"
          style="width: 170px"
        />
        <Select
          v-model="publication"
          allow-clear
          :placeholder="t('apIs.allReleases')"
          :aria-label="t('apIs.filterByRelease')"
          :options="[
            { label: t('upstreamChanges.published'), value: 'published' },
            { label: t('upstreamRelease.draft'), value: 'draft' },
            { label: t('workspace.unpublished'), value: 'unpublished_changes' },
          ]"
          style="width: 160px"
        />
      </div>
      <div class="table-wrap">
        <Table
          v-if="entries.length"
          v-model:selected-keys="selected"
          :row-selection="{ type: 'checkbox', showCheckedAll: true, onlyCurrent: false }"
          :data="entries"
          :columns="columns"
          row-key="id"
          :bordered="false"
          column-resizable
          :scroll="{ x: 1070 }"
          :pagination="{ current: currentPage, pageSize: 10, showTotal: true }"
          @page-change="currentPage = $event"
        >
          <template #route="{ record: row }">
            <strong>{{ row.name }}</strong>
            <small class="path"
              ><Tag
                :color="
                  row.method === 'GET' ? 'green' : row.method === 'POST' ? 'arcoblue' : 'orange'
                "
                size="small"
                >{{ row.method }}</Tag
              ><code>{{ row.path }}</code></small
            >
          </template>
          <template #group="{ record: row }">{{ row.group || '—' }}</template>
          <template #release="{ record: row }"
            ><Tag :color="row.published ? 'arcoblue' : 'orange'">{{
              row.publication_status === 'unpublished_changes'
                ? t('workspace.unpublished')
                : row.published
                  ? t('upstreamChanges.published')
                  : t('upstreamRelease.draft')
            }}</Tag></template
          >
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
            ><div class="table-actions">
              <Button
                v-if="access.can('apis:write', 'api', row.id)"
                type="text"
                @click="open(row)"
                >{{ t('apIs.edit') }}</Button
              >
              <Button
                v-if="
                  access.can('apis:simulate', 'api', row.id) ||
                  access.can('apis:test', 'api', row.id)
                "
                type="text"
                @click="testing = row"
                >{{ t('apIs.testApi') }}</Button
              >
              <Dropdown
                v-if="access.isAdmin()"
                trigger="click"
                position="br"
              >
                <Button
                  type="text"
                  :aria-label="t('apIs.moreActionsFor', { name: row.name })"
                  >{{ t('apIs.more') }}</Button
                >
                <template #content
                  ><Doption @click="copy(row)">{{ t('workspace.copy') }}</Doption
                  ><Doption @click="preview([row.id])">{{ t('workspace.publish') }}</Doption
                  ><Doption
                    ><Button
                      type="text"
                      @click="toggle(row.id, row.name, !!row.enabled)"
                      >{{
                        row.enabled ? t('enableDialog.disable') : t('enableDialog.enable')
                      }}</Button
                    ></Doption
                  ></template
                >
              </Dropdown>
            </div></template
          >
        </Table>
        <EmptyState
          v-else
          :title="
            search || method || group || publication
              ? t('apIs.noMatchingApis')
              : t('apIs.noApisConfigured')
          "
          :detail="t('apIs.registerAnUpstreamThenCreateAnApiOr')"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="plan"
        :title="t('workspace.publish')"
        :submit="plan.validation_error || !reviewRevision ? undefined : t('workspace.publish')"
        :busy="saving"
        :error="plan.validation_error || actionError"
        @close="plan = undefined"
        @submit="publish"
      >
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
          v-model="reviewRevision"
          :plan="plan"
        />
        <EffectiveGovernanceView
          :policies="plan.effective_governance"
          :names="Object.fromEntries(data.apis.filter((a) => a.id).map((a) => [a.id!, a.name]))"
        />
        <label>{{ t('workspace.releaseNote') }}<Input v-model="releaseNote" /></label>
      </Modal>
      <EnableDialog
        v-if="pendingStatus"
        entity="apis"
        :item="pendingStatus"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>

<style scoped>
.import-warnings {
  margin-bottom: 16px;
}
.import-warnings ul {
  padding-inline-start: 25px;
}
.editor-actions {
  position: sticky;
  bottom: 0;
  z-index: 2;
  display: flex;
  gap: 16px;
  justify-content: flex-end;
  align-items: center;
  padding: 12px 0;
  background: var(--color-fill-2);
}
</style>
