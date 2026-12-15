<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import { Plus } from '@lucide/vue'
import DataTable from '../../../shared/src/DataTable.vue'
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
const entries = computed(() => data.value.apis.filter((row) => matches([row.name, row.path, row.group])))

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
  actionError.value = ''
  warnings.value = []
  importedResponse.value = undefined
  importedRequest.value = undefined
  routeID.value = row?.id ?? ''
  if (!row) {
    route.value = newRoute()
    return
  }
  const { id: _id, enabled: _enabled, published: _published, group: _group, group_key: _groupKey, ...spec } = row
  route.value = {
    ...newRoute(),
    ...JSON.parse(JSON.stringify(spec)),
  }
  route.value!.bindings ??= []
  route.value!.outcome.errors ??= []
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
}

function save() {
  if (!route.value) return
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
    <template #actions><Button :disabled="saving" @click="route = undefined">{{ importOpen ? 'Back to candidates' : 'Back to APIs' }}</Button></template>
    <section v-if="warnings.length" class="panel padded import-warnings">
      <h2>Review imported fields</h2>
      <ul><li v-for="warning in warnings" :key="warning">{{ warning }}</li></ul>
    </section>
    <form class="dialog-form" @submit.prevent="save">
      <section class="panel padded">
        <label>Stable API key<input v-model="route.key" :readonly="Boolean(routeID)" maxlength="80" placeholder="orders.get-detail" /></label>
      </section>
      <RouteForm
        :route="route"
        :groups="data.groups"
        :upstreams="data.upstreams"
        :imported-response="importedResponse"
        :imported-request="importedRequest"
      />
      <div class="editor-actions">
        <p v-if="actionError" class="error-notice" role="alert">{{ actionError }}</p>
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
      <Button type="primary" @click="open()"><Plus :size="15" /> New API</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="Filter this list" aria-label="Filter this list" />
      </div>
      <div class="table-wrap">
        <DataTable v-if="entries.length" :rows="entries" :columns="['Name / Route', 'Group', 'Release and availability', 'Rate limit', 'Actions']">
          <template #default="{ row, column }">
            <template v-if="column === 0">
              <strong>{{ row.name }}</strong>
              <small class="path"><span class="pill">{{ row.method }}</span><code>{{ row.path }}</code></small>
            </template>
            <template v-if="column === 1">{{ row.group || '—' }}</template>
            <template v-if="column === 2">
              <span class="pill" :class="row.published ? 'good' : 'warn'">{{ row.published ? 'Published' : 'Draft' }}</span>
              <span class="pill" :class="row.enabled ? 'good' : ''">{{ row.enabled ? 'Enabled' : 'Disabled' }}</span>
            </template>
            <template v-if="column === 3">{{ row.rate_per_minute ? row.rate_per_minute + ' / min' : 'Platform default' }}</template>
            <div v-if="column === 4" class="table-actions">
              <Button type="text" @click="open(row)">Edit</Button>
              <Button type="text" @click="testing = row">Test API</Button>
              <Button type="text" @click="toggle(row.id, row.name, !!row.enabled)">{{ row.enabled ? 'Disable' : 'Enable' }}</Button>
            </div>
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? 'No matching APIs' : 'No APIs configured'"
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
  background: #f5f7f6;
}
</style>
