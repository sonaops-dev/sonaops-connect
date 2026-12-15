<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Badge, Button, Doption, Dropdown, Input, Select, Table, Tag } from '@arco-design/web-vue'
import { IconPlus } from '@arco-design/web-vue/es/icon'
import EmptyState from '../../../shared/src/EmptyState.vue'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute, Projection, RequestSpec, Schema } from '../../../shared/src/api'
import { useAction, usePageData } from '../../../shared/src/pageData'
import type { PageHeading } from '../../../shared/src/pageData'
import { useSearch } from '../../../shared/src/useSearch'
import EnableDialog from '../EnableDialog.vue'
import RouteForm from '../RouteForm.vue'
import ImportCandidates from '../api/ImportCandidates.vue'
import TestWorkbench from '../api/TestWorkbench.vue'
import { admin } from '../consoleAPI'
import type { Group, Upstream } from '../consoleAPI'
import { useEnable } from '../useEnable'

defineProps<{ heading: PageHeading }>()
const { data, busy, error, refresh } = usePageData(async () => {
  const [apis, groups, upstreams] = await Promise.all([
    admin.list<APIRoute>('apis'), admin.list<Group>('groups'), admin.list<Upstream>('upstreams'),
  ])
  return { apis, groups, upstreams }
}, { apis: [], groups: [], upstreams: [] })

const { busy: saving, error: actionError, run } = useAction()
const route = ref<APIRoute>()
const routeID = ref('')
const importOpen = ref(false)
const warnings = ref<string[]>([])
const importedResponse = ref<{ schema: Schema; mapping: Projection }>()
const importedRequest = ref<{ request: RequestSpec; bindings: APIRoute['bindings'] }>()
const testing = ref<APIRoute>()
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)
const { search, matches } = useSearch()
const method = ref('')
const group = ref('')
const publication = ref('')
const currentPage = ref(1)
const entries = computed(() => data.value.apis.filter((row) =>
  matches([row.name, row.path, row.group, row.method]) &&
  (!method.value || row.method === method.value) &&
  (!group.value || row.group_id === group.value) &&
  (!publication.value || (publication.value === 'published') === !!row.published),
))
watch([search, method, group, publication], () => { currentPage.value = 1 })
const columns = [
  { title: 'Name / Route', dataIndex: 'name', slotName: 'route', width: 300, minWidth: 180 },
  { title: 'Group', dataIndex: 'group', slotName: 'group', width: 150, minWidth: 100 },
  { title: 'Release', dataIndex: 'published', slotName: 'release', width: 120, minWidth: 100 },
  { title: 'Availability', dataIndex: 'enabled', slotName: 'availability', width: 130, minWidth: 110 },
  { title: 'Rate limit', dataIndex: 'rate_per_minute', slotName: 'rate', width: 150, minWidth: 120 },
  { title: 'Actions', dataIndex: 'actions', slotName: 'actions', width: 220, fixed: 'right' as const },
]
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
  if (!(target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement || target instanceof HTMLSelectElement)) return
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
  return !dirty.value || window.confirm('Discard unsaved API changes?')
}
defineExpose({ canLeave })
function closeEditor() {
  if (canLeave()) route.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value) { event.preventDefault(); event.returnValue = '' }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))

function newRoute(): APIRoute {
  return {
    name: '', description: '', group_id: '', upstream_id: '',
    method: 'GET', path: '/api/', upstream_method: 'GET', upstream_path: '/',
    timeout_ms: 0, rate_per_minute: 0,
    public_request: {}, upstream_request: {}, bindings: [],
    public_response: { status: 200 }, outcome: { success_statuses: [200], errors: [] },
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
  const { id: _id, enabled: _enabled, published: _published, group: _group, group_key: _groupKey, ...spec } = row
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
  importedRequest.value = { request: imported.public_request, bindings: imported.bindings }
  imported.public_request = {}
  imported.bindings = []
  const response = imported.public_response
  if (response?.schema && response.mapping) {
    importedResponse.value = { schema: response.schema, mapping: response.mapping }
    imported.public_response = { status: response.status }
  }
  initialRoute.value = JSON.stringify(route.value)
}

function save() {
  if (!route.value) return
  if (!route.value.group_id || !route.value.upstream_id) {
    actionError.value = 'Select an API group and upstream before saving.'
    activeSection.value = 'api-base'
    void nextTick(() => document.querySelector<HTMLElement>(!route.value?.group_id ? '[aria-label="API group"]' : '[aria-label="Upstream"]')?.focus())
    return
  }
  return run(async () => {
    const id = routeID.value
    await admin.send(id ? 'apis/' + id : 'apis', id ? 'PUT' : 'POST', route.value)
    route.value = undefined
    await refresh()
  }, 'API draft saved')
}
</script>

<template>
  <PageView v-if="route" :title="routeID ? 'Edit API' : 'New API'" description="Configure and save a draft API contract.">
    <template #actions><Button :disabled="saving" @click="closeEditor">{{ importOpen ? 'Back to candidates' : 'Back to APIs' }}</Button></template>
    <section v-if="warnings.length" class="panel padded import-warnings">
      <h2>Review imported fields</h2>
      <ul><li v-for="warning in warnings" :key="warning">{{ warning }}</li></ul>
    </section>
    <form class="dialog-form" @submit.prevent="save" @invalid.capture="focusInvalid">
      <section class="panel padded">
        <label>Stable API key<Input v-model="route.key" :readonly="Boolean(routeID)" :max-length="80" placeholder="orders.get-detail" /></label>
      </section>
      <RouteForm
        v-model:section="activeSection"
        v-model:expanded-advanced="expandedAdvanced"
        :route="route"
        :groups="data.groups"
        :upstreams="data.upstreams"
        :imported-response="importedResponse"
        :imported-request="importedRequest"
      />
      <div class="editor-actions">
        <p v-if="actionError" class="error-notice" role="alert">{{ actionError }}</p>
        <Button :disabled="saving" @click="closeEditor">Cancel</Button>
        <Button type="primary" html-type="submit" :loading="saving">Save draft</Button>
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

  <TestWorkbench v-else-if="testing" :route="testing" @close="testing = undefined" />

  <PageView v-else-if="!route" :title="heading.title" :description="heading.description" :busy="busy" :error="error" :reload="refresh">
    <template #actions>
      <Button @click="importOpen = true">Import API</Button>
      <Button type="primary" @click="open()"><template #icon><IconPlus /></template>New API</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <Input v-model="search" allow-clear placeholder="Filter this list" :input-attrs="{ 'aria-label': 'Filter this list' }" style="max-width: 280px" />
        <Select v-model="method" allow-clear placeholder="All methods" aria-label="Filter by method" :options="['GET', 'POST', 'PUT', 'PATCH', 'DELETE']" style="width: 150px" />
        <Select v-model="group" allow-clear placeholder="All groups" aria-label="Filter by group" :options="data.groups.map(row => ({ label: row.name, value: row.id }))" style="width: 170px" />
        <Select v-model="publication" allow-clear placeholder="All releases" aria-label="Filter by release" :options="[{label: 'Published', value: 'published'}, {label: 'Draft', value: 'draft'}]" style="width: 160px" />
      </div>
      <div class="table-wrap">
        <Table v-if="entries.length" :data="entries" :columns="columns" row-key="id" :bordered="false" column-resizable :scroll="{ x: 1070 }" :pagination="{ current: currentPage, pageSize: 10, showTotal: true }" @page-change="currentPage = $event">
          <template #route="{ record: row }">
              <strong>{{ row.name }}</strong>
              <small class="path"><Tag :color="row.method === 'GET' ? 'green' : row.method === 'POST' ? 'arcoblue' : 'orange'" size="small">{{ row.method }}</Tag><code>{{ row.path }}</code></small>
          </template>
          <template #group="{ record: row }">{{ row.group || '—' }}</template>
          <template #release="{ record: row }"><Tag :color="row.published ? 'arcoblue' : 'orange'">{{ row.published ? 'Published' : 'Draft' }}</Tag></template>
          <template #availability="{ record: row }"><Badge :status="row.enabled ? 'success' : 'normal'" :text="row.enabled ? 'Enabled' : 'Disabled'" /></template>
          <template #rate="{ record: row }">{{ row.rate_per_minute ? row.rate_per_minute + ' / min' : 'Platform default' }}</template>
          <template #actions="{ record: row }"><div class="table-actions">
              <Button type="text" @click="open(row)">Edit</Button>
              <Button type="text" @click="testing = row">Test API</Button>
              <Dropdown trigger="click" position="br">
                <Button type="text" :aria-label="'More actions for ' + row.name">More</Button>
                <template #content><Doption><Button type="text" @click="toggle(row.id, row.name, !!row.enabled)">{{ row.enabled ? 'Disable' : 'Enable' }}</Button></Doption></template>
              </Dropdown>
            </div></template>
        </Table>
        <EmptyState
          v-else
          :title="search || method || group || publication ? 'No matching APIs' : 'No APIs configured'"
          detail="Register an upstream, then create an API or review a contract import."
        />
      </div>
    </section>
    <template #dialogs>
      <EnableDialog v-if="pendingStatus" entity="apis" :item="pendingStatus" @close="pendingStatus = undefined" @saved="statusSaved" />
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
