<script setup lang="ts">
import { computed } from 'vue'
import DataTable from '../../shared/src/DataTable.vue'
import type { UpstreamConfig } from './consoleAPI'

const props = defineProps<{
  current: UpstreamConfig | null
  next: UpstreamConfig
  nextLabel: string
}>()
const fields: { key: keyof UpstreamConfig; label: string }[] = [
  { key: 'name', label: 'Name' },
  { key: 'identifier', label: 'JWT audience' },
  { key: 'description', label: 'Description' },
  { key: 'scheme', label: 'Protocol' },
  { key: 'host', label: 'Host' },
  { key: 'port', label: 'Port' },
  { key: 'allow_cidrs', label: 'Allowed CIDRs' },
  { key: 'timeout_ms', label: 'Timeout (ms)' },
  { key: 'health_path', label: 'Health check path' },
  { key: 'breaker_failures', label: 'Consecutive failures' },
  { key: 'breaker_cooldown_ms', label: 'Cooldown (ms)' },
]

function display(config: UpstreamConfig | null, key: keyof UpstreamConfig) {
  const value = config?.[key]
  if (!config) return '—'
  if (key === 'allow_cidrs') return config.allow_cidrs?.length ? [...config.allow_cidrs].sort().join(', ') : 'Unrestricted'
  if (value === 0) return 'Platform default'
  return String(value ?? '—') || '—'
}

const changes = computed(() =>
  fields
    .map(({ key, label }) => ({ label, current: display(props.current, key), next: display(props.next, key) }))
    .filter((field) => field.current !== field.next),
)
</script>

<template>
  <div v-if="changes.length" class="table-wrap">
    <DataTable :rows="changes" :columns="['Setting', 'Published', nextLabel]">
      <template #default="{ row, column }">
        <strong v-if="column === 0">{{ row.label }}</strong>
        <span v-else class="setting-value">{{ column === 1 ? row.current : row.next }}</span>
      </template>
    </DataTable>
  </div>
  <p v-else class="muted">No configuration differences.</p>
</template>

<style scoped>
.setting-value {
  overflow-wrap: anywhere;
}
</style>
