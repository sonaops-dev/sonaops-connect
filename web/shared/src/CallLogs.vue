<script setup lang="ts">
import { Alert, Button, Input, Spin, Tag } from '@arco-design/web-vue'
import { onMounted, ref } from 'vue'
import DataTable from './DataTable.vue'
import EmptyState from './EmptyState.vue'
import { message, request, timestamp } from './api'
import type { CallLog } from './api'

const props = defineProps<{ endpoint: string }>()
const filter = ref({ application_id: '', api_id: '', status: '' })
const loading = ref(false)
const error = ref('')
const rows = ref<CallLog[]>([])
async function reload() {
  loading.value = true
  error.value = ''
  const params = new URLSearchParams({ limit: '100' })
  for (const [key, value] of Object.entries(filter.value)) if (value.trim()) params.set(key, value.trim())
  try {
    rows.value = (await request<CallLog[]>(props.endpoint + '?' + params)) ?? []
  } catch (err) {
    rows.value = []
    error.value = message(err)
  } finally {
    loading.value = false
  }
}
onMounted(reload)
</script>

<template>
  <section class="panel">
    <form class="toolbar" @submit.prevent="reload">
      <Input v-model="filter.application_id" :input-attrs="{ 'aria-label': 'Application ID' }" placeholder="Application ID" allow-clear />
      <Input v-model="filter.api_id" :input-attrs="{ 'aria-label': 'API ID' }" placeholder="API ID" allow-clear />
      <Input
        v-model="filter.status"
        :input-attrs="{ inputmode: 'numeric', 'aria-label': 'HTTP status' }"
        placeholder="HTTP status"
      />
      <Button html-type="submit" :loading="loading">Search</Button>
    </form>
    <Alert v-if="error" type="error" role="alert">{{ error }}</Alert>
    <div v-else-if="loading" class="loading" role="status"><Spin /> Loading logs…</div>
    <EmptyState
      v-else-if="!rows.length"
      title="No matching request logs"
      detail="Try different application, API, or HTTP status filters."
    />
    <div v-else class="table-wrap">
      <DataTable :rows="rows" :columns="['Time', 'Request ID', 'Application / API', 'Request', 'Result', 'Duration']">
        <template #default="{ row, column }">
          <template v-if="column === 0">{{ timestamp(row.occurred_at) }}</template>
          <template v-if="column === 1"
            ><code>{{ row.request_id }}</code></template
          >
          <template v-if="column === 2"
            ><code>{{ row.app_id || '—' }}</code
            ><small>{{ row.api_id || '—' }}</small></template
          >
          <template v-if="column === 3">{{ row.method }}</template>
          <template v-if="column === 4"
            ><Tag :color="row.status < 400 ? 'green' : 'red'">{{ row.status }}</Tag
            ><small>{{ row.code }}</small></template
          >
          <template v-if="column === 5">{{ row.latency_ms }} ms</template>
        </template>
      </DataTable>
    </div>
  </section>
</template>
