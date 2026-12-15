<script setup lang="ts">
import { Alert, Button, Descriptions, DescriptionsItem, Drawer, Input, Spin, Tag } from '@arco-design/web-vue'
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
const selected = ref<CallLog>()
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
        :input-attrs="{ type: 'number', inputmode: 'numeric', min: 100, max: 599, step: 1, 'aria-label': 'HTTP status' }"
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
      <DataTable :rows="rows" :columns="['Time', 'Request ID', 'Application / API', 'Request', 'Result', 'Duration', 'Actions']">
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
          <Button v-if="column === 6" type="text" @click="selected = row">View details</Button>
        </template>
      </DataTable>
    </div>
    <Drawer :visible="!!selected" title="Request details" :width="'min(560px, 100vw)'" :footer="false" unmount-on-close @cancel="selected = undefined">
      <Descriptions v-if="selected" :column="1" bordered>
        <DescriptionsItem label="Time">{{ timestamp(selected.occurred_at) }}</DescriptionsItem>
        <DescriptionsItem label="Request ID"><code>{{ selected.request_id }}</code></DescriptionsItem>
        <DescriptionsItem label="Application ID"><code>{{ selected.app_id || '—' }}</code></DescriptionsItem>
        <DescriptionsItem label="API ID"><code>{{ selected.api_id || '—' }}</code></DescriptionsItem>
        <DescriptionsItem label="Method">{{ selected.method || '—' }}</DescriptionsItem>
        <DescriptionsItem label="HTTP status"><Tag :color="selected.status < 400 ? 'green' : 'red'">{{ selected.status }}</Tag></DescriptionsItem>
        <DescriptionsItem label="Result code">{{ selected.code || '—' }}</DescriptionsItem>
        <DescriptionsItem label="Duration">{{ selected.latency_ms }} ms</DescriptionsItem>
      </Descriptions>
    </Drawer>
  </section>
</template>
<style scoped>
code { overflow-wrap: anywhere; }
</style>
