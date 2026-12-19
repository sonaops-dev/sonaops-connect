<script setup lang="ts">
import { businessColumns } from '../../../shared/src/typography'
import { computed } from 'vue'
import { Table } from '@arco-design/web-vue'
import { displayLimit } from '../../../shared/src/limitPresentation'
import { t } from '../../../shared/src/locale'
import type { EffectiveGovernance } from '../../../shared/src/api'
const props = defineProps<{
  policies: Record<string, EffectiveGovernance>
  names?: Record<string, string>
  compact?: boolean
}>()
const labels = computed(() => ({
  application_rate_per_minute: t('governance.applicationRate'),
  api_rate_per_minute: t('governance.apiRate'),
  upstream_rate_per_minute: t('governance.upstreamRate'),
  instance_rate_per_minute: t('governance.instanceRate'),
  rate_per_minute: t('apIs.rateLimit'),
  timeout_ms: t('workspace.requestTimeout'),
  max_streams_per_application: t('settings.applicationStreams'),
  max_streams_per_api: t('settings.apiStreams'),
  max_streams_per_upstream: t('settings.upstreamStreams'),
  max_streams_per_instance: t('settings.instanceStreams'),
  max_stream_bytes: t('workspace.streamSize'),
  max_stream_duration_ms: t('workspace.streamDuration'),
}))
function sourceName(source?: string) {
  if (source === 'platform') return t('governance.platform')
  if (source === 'upstream') return t('routeForm.upstream')
  if (source === 'api') return 'API'
  if (source === 'application') return t('applications.applicationName')
  return t('governance.unknownSource')
}
const rows = computed(() =>
  Object.entries(props.policies).map(([id, policy]) => ({
    id,
    name: props.names?.[id] || t('apiSelection.unavailableApi'),
    fields: Object.entries(policy.limits).map(([key, value]) => ({
      key,
      label: labels.value[key as keyof typeof labels.value] ?? key,
      value: displayLimit(key, value),
      source: sourceName(policy.sources[key]),
    })),
  })),
)
</script>
<template>
  <section
    v-if="rows.length"
    class="effective-governance"
  >
    <h3 v-if="!compact">{{ t('governance.effective') }}</h3>
    <p>{{ t('governance.applicationRestricts') }}</p>
    <details
      v-for="api in rows"
      :key="api.id"
    >
      <summary>{{ api.name }}</summary>
      <Table
        :data="api.fields"
        :columns="
          businessColumns([
            { title: t('governance.limit'), dataIndex: 'label' },
            { title: t('governance.effectiveValue'), dataIndex: 'value' },
            { title: t('governance.source'), dataIndex: 'source' },
          ])
        "
        row-key="key"
        :pagination="false"
        :bordered="false"
        size="small"
      />
    </details>
  </section>
</template>
<style scoped>
.effective-governance {
  display: grid;
  gap: 10px;
}
</style>
