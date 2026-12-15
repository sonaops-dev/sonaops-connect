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
      <input v-model="filter.application_id" aria-label="应用 ID" placeholder="应用 ID" />
      <input v-model="filter.api_id" aria-label="API ID" placeholder="API ID" />
      <input
        v-model="filter.status"
        type="number"
        min="100"
        max="599"
        aria-label="HTTP 状态码"
        placeholder="HTTP 状态码"
      />
      <Button html-type="submit" :loading="loading">查询</Button>
    </form>
    <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
    <div v-else-if="loading" class="loading" role="status">正在查询日志…</div>
    <EmptyState
      v-else-if="!rows.length"
      title="没有匹配的调用记录"
      detail="请求完成后可在这里用 request_id 追踪结果。"
    />
    <div v-else class="table-wrap">
      <DataTable :rows="rows" :columns="['时间', 'Request ID', '应用 / API', '请求', '处理结果', '耗时']">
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
