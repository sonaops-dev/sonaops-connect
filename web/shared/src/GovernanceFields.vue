<script setup lang="ts">
import LimitField from './LimitField.vue'
import { computed } from 'vue'
import type { GovernanceLimits } from './api'
import { t } from './locale'
const props = defineProps<{ upstream?: boolean }>()
const policy = defineModel<GovernanceLimits>()
const fields = computed(
  () =>
    [
      { key: 'application_rate_per_minute', label: t('governance.applicationRate'), max: 100000 },
      { key: 'api_rate_per_minute', label: t('governance.apiRate'), max: 100000 },
      { key: 'upstream_rate_per_minute', label: t('governance.upstreamRate'), max: 100000 },
      { key: 'instance_rate_per_minute', label: t('governance.instanceRate'), max: 100000 },
      { key: 'max_streams_per_application', label: t('settings.applicationStreams'), max: 100000 },
      { key: 'max_streams_per_api', label: t('settings.apiStreams'), max: 100000 },
      { key: 'max_streams_per_upstream', label: t('settings.upstreamStreams'), max: 100000 },
      { key: 'max_streams_per_instance', label: t('settings.instanceStreams'), max: 100000 },
      { key: 'rate_per_minute', label: t('apIs.rateLimit'), max: 100000 },
      {
        key: 'timeout_ms',
        label: t(props.upstream ? 'governance.upstreamTimeoutCap' : 'workspace.requestTimeout'),
        max: 10000,
      },
      { key: 'max_stream_bytes', label: t('workspace.streamSize'), max: 1073741824 },
      { key: 'max_stream_duration_ms', label: t('workspace.streamDuration'), max: 3600000 },
    ] as const,
)
</script>
<template>
  <div class="limit-fields">
    <p class="muted">{{ t(upstream ? 'governance.upstreamHelp' : 'governance.help') }}</p>
    <div class="form-grid">
      <LimitField
        v-for="field in fields"
        :key="field.key"
        :kind="
          field.key === 'max_stream_bytes'
            ? 'bytes'
            : field.key.endsWith('_ms')
              ? 'time'
              : field.key.startsWith('max_streams_')
                ? 'streams'
                : 'rate'
        "
        :label="field.label"
        :min="field.key === 'timeout_ms' ? 100 : 1"
        :max="field.max"
        :placeholder="t('governance.optional')"
        :model-value="policy?.[field.key] ?? 0"
        @update:model-value="policy = { ...policy, [field.key]: $event }"
      />
    </div>
  </div>
</template>
<style scoped>
.limit-fields {
  display: grid;
  gap: 16px;
  min-width: 0;
}
.limit-fields p {
  margin: 0;
}
.limit-fields .form-grid {
  grid-template-columns: repeat(auto-fit, minmax(min(240px, 100%), 1fr));
}
@supports (grid-template-rows: subgrid) {
  .limit-fields .form-grid > .limit {
    grid-row: span 2;
    grid-template-rows: subgrid;
    align-self: stretch;
  }
}
</style>
