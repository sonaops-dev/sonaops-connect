<script setup lang="ts">
import { t } from '../../shared/src/locale'
import { computed } from 'vue'
import DataTable from '../../shared/src/DataTable.vue'
import type { UpstreamConfig } from './consoleAPI'

const props = defineProps<{
  current: UpstreamConfig | null
  next: UpstreamConfig
  nextLabel: string
}>()
const fields = computed<{ key: keyof UpstreamConfig; label: string }[]>(() => [
  { key: 'authentication', label: t('backendAuth.title') },
  { key: 'caller_identity', label: t('backendAuth.identity') },
  { key: 'client_tls', label: t('backendAuth.tls') },
  { key: 'name', label: t('common.name') },
  { key: 'identifier', label: t('upstreamChanges.jwtAudience') },
  { key: 'description', label: t('common.description') },
  { key: 'scheme', label: t('upstreamChanges.protocol') },
  { key: 'host', label: t('upstreamChanges.host') },
  { key: 'port', label: t('upstreamChanges.port') },
  { key: 'allow_cidrs', label: t('upstreamChanges.allowedCidrs') },
  { key: 'timeout_ms', label: t('upstreamChanges.timeoutMs') },
  { key: 'health_path', label: t('upstreamChanges.healthCheckPath') },
  { key: 'breaker_failures', label: t('upstreamChanges.consecutiveFailures') },
  { key: 'breaker_cooldown_ms', label: t('upstreamChanges.cooldownMs') },
])

function display(config: UpstreamConfig | null, key: keyof UpstreamConfig) {
  const value = config?.[key]
  if (!config) return '-'
  if (key === 'allow_cidrs')
    return config.allow_cidrs?.length
      ? [...config.allow_cidrs].sort().join(', ')
      : t('common.unrestricted')
  if (value && typeof value === 'object') return JSON.stringify(value)
  if (value === 0) return t('upstreamChanges.platformDefault')
  return String(value ?? '-') || '-'
}

const changes = computed(() =>
  fields.value
    .map(({ key, label }) => ({
      label,
      current: display(props.current, key),
      next: display(props.next, key),
    }))
    .filter((field) => field.current !== field.next),
)
</script>

<template>
  <div
    v-if="changes.length"
    class="table-wrap"
  >
    <DataTable
      :rows="changes"
      :columns="[t('upstreamChanges.setting'), t('upstreamChanges.published'), nextLabel]"
    >
      <template #default="{ row, column }">
        <strong v-if="column === 0">{{ row.label }}</strong>
        <span
          v-else
          class="setting-value"
          >{{ column === 1 ? row.current : row.next }}</span
        >
      </template>
    </DataTable>
  </div>
  <p
    v-else
    class="muted"
  >
    {{ t('upstreamChanges.noConfigurationDifferences') }}
  </p>
</template>

<style scoped>
.setting-value {
  overflow-wrap: anywhere;
}
</style>
