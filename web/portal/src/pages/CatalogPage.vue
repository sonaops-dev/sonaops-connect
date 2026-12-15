<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import PermissionDialog from '../PermissionDialog.vue'
import type { APIRoute } from '../../../shared/src/api'
import { portal } from '../portalAPI'

const emit = defineEmits<{ debug: [id: string] }>()
const { data: apis, busy, error, refresh } = usePageData(() => portal.list<APIRoute>('catalog'), [])
const search = ref('')
const selectedApi = ref<APIRoute>()
const requestAPI = ref<APIRoute>()
function permissionSaved() {
  requestAPI.value = undefined
  void refresh()
}
const matching = computed(() =>
  apis.value.filter((api) => {
    const query = search.value.trim().toLocaleLowerCase()
    return [api.name, api.path, api.group].some((value) => value?.toLocaleLowerCase().includes(query))
  }),
)
function openPermission(api: APIRoute) {
  selectedApi.value = undefined
  requestAPI.value = api
}
function debug(api: APIRoute) {
  emit('debug', api.id ?? '')
}
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <template #actions>
      <a v-if="apis.length" class="primary-link" href="/manage/portal/openapi.json" download="openapi.json"
        >Download all documentation</a
      >
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" aria-label="Search APIs" placeholder="Search by name, path, or group" />
      </div>
      <EmptyState
        v-if="!matching.length"
        :title="search ? 'No matching APIs' : 'No published APIs'"
        detail="Published APIs appear here with documentation, access requests, and debugging tools."
      />
      <div v-else class="table-wrap">
        <DataTable :rows="matching" :columns="['API / Route', 'Group', 'Actions']">
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><strong>{{ row.name }}</strong
              ><small class="path"
                ><span class="pill">{{ row.method }}</span
                ><code>{{ row.path }}</code></small
              ></template
            >
            <template v-if="column === 1">{{ row.group || '—' }}</template>
            <template v-if="column === 2"
              ><div class="table-actions">
                <Button type="text" @click="selectedApi = row">View documentation</Button
                ><Button type="text" @click="openPermission(row)">Request access</Button
                ><Button type="text" @click="debug(row)">Debug</Button>
              </div></template
            >
          </template>
        </DataTable>
      </div>
    </section>
    <Modal v-if="selectedApi" :title="selectedApi.name" :busy="false" wide @close="selectedApi = undefined">
      <p class="path">
        <span class="pill good">{{ selectedApi.method }}</span><code>{{ selectedApi.path }}</code>
      </p>
      <p v-if="selectedApi.description">{{ selectedApi.description }}</p>
      <fieldset>
        <legend>Request parameters</legend>
        <div v-if="selectedApi.request?.length" class="table-wrap">
          <DataTable :rows="selectedApi.request" :columns="['Field', 'Type', 'Required']">
            <template #default="{ row: field, column }">
              <template v-if="column === 0"
                ><code>{{ field.from }}</code></template
              >
              <template v-if="column === 1">{{ field.type || 'Default' }}</template>
              <template v-if="column === 2">{{ field.required ? 'Required' : 'Optional' }}</template>
            </template>
          </DataTable>
        </div>
        <p v-else>No request parameters defined.</p>
      </fieldset>
      <fieldset>
        <legend>Public response fields</legend>
        <ul v-if="selectedApi.response?.length">
          <li v-for="field in selectedApi.response" :key="field.to">
            <code>data.{{ field.to }}</code>
          </li>
        </ul>
        <p v-else>No public response fields defined.</p>
      </fieldset>
      <fieldset v-if="selectedApi.errors?.length">
        <legend>Error codes</legend>
        <ul>
          <li v-for="rule in selectedApi.errors" :key="rule.code">
            <code>{{ rule.status }} {{ rule.code }}</code> · {{ rule.message }}
          </li>
        </ul>
      </fieldset>
      <div class="action-row">
        <a
          class="primary-link"
          :href="'/manage/portal/catalog/' + selectedApi.id + '/openapi.json'"
          download="openapi.json"
          >Download OpenAPI</a
        >
        <Button @click="openPermission(selectedApi)">Request access</Button>
        <Button @click="debug(selectedApi)">Open debugger</Button>
      </div>
    </Modal>

    <template #dialogs>
      <PermissionDialog
        v-if="requestAPI"
        :api="requestAPI"
        :apis="apis"
        @close="requestAPI = undefined"
        @saved="permissionSaved"
      />
    </template>
  </PageView>
</template>
