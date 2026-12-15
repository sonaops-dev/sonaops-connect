<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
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
      <input v-model="filter.application_id" aria-label="Application ID" placeholder="Application ID" />
      <input v-model="filter.api_id" aria-label="API ID" placeholder="API ID" />
      <input
        v-model="filter.status"
        type="number"
        min="100"
        max="599"
        aria-label="HTTP status"
        placeholder="HTTP status"
      />
      <Button html-type="submit" :loading="loading">Search</Button>
    </form>
    <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
    <div v-else-if="loading" class="loading" role="status">Loading logs…</div>
    <EmptyState
      v-else-if="!rows.length"
      title="No matching request logs"
      detail="Search by request ID to find a completed request."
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
            ><span class="pill" :class="row.status < 400 ? 'good' : 'danger'">{{ row.status }}</span
            ><small>{{ row.code }}</small></template
          >
          <template v-if="column === 5">{{ row.latency_ms }} ms</template>
        </template>
      </DataTable>
    </div>
  </section>
</template>
