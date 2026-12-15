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
import type { PublicAPI } from '../../../shared/src/api'
import { portal } from '../portalAPI'

const emit = defineEmits<{ debug: [id: string] }>()
const { data: apis, busy, error, refresh } = usePageData(() => portal.list<PublicAPI>('catalog'), [])
const search = ref('')
const selectedApi = ref<PublicAPI>()
const matching = computed(() =>
  apis.value.filter((api) => {
    const query = search.value.trim().toLocaleLowerCase()
    return [api.name, api.path, api.group].some((value) => value?.toLocaleLowerCase().includes(query))
  }),
)
function debug(api: PublicAPI) {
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
        :title="search ? 'No matching APIs' : 'No available APIs'"
        :detail="search ? 'Try a different name, path, or group.' : 'Contact your platform administrator to grant access to APIs.'"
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
        <legend>Public request</legend>
        <pre class="code-block">{{ JSON.stringify(selectedApi.public_request, null, 2) }}</pre>
      </fieldset>
      <fieldset>
        <legend>Public response · HTTP {{ selectedApi.public_response.status }}</legend>
        <p v-if="!selectedApi.public_response.schema">The success envelope has a null data value.</p>
        <pre v-else class="code-block">{{ JSON.stringify(selectedApi.public_response.schema, null, 2) }}</pre>
      </fieldset>
      <fieldset v-if="selectedApi.error_responses?.length">
        <legend>Error codes</legend>
        <ul>
          <li v-for="rule in selectedApi.error_responses" :key="rule.status + rule.code">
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
        <Button @click="debug(selectedApi)">Open debugger</Button>
      </div>
    </Modal>

  </PageView>
</template>
