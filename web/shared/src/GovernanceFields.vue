<script setup lang="ts">
import LimitField from './LimitField.vue'
import { computed } from 'vue'
import { InputNumber } from '@arco-design/web-vue'
import type { GovernanceLimits } from './api'
import { t } from './locale'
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
      { key: 'timeout_ms', label: t('workspace.requestTimeout'), max: 10000 },
      { key: 'max_stream_bytes', label: t('workspace.streamSize'), max: 1073741824 },
      { key: 'max_stream_duration_ms', label: t('workspace.streamDuration'), max: 3600000 },
    ] as const,
)
</script>
<template>
  <div class="limit-fields">
    <p class="muted">{{ t('governance.help') }}</p>
    <div class="form-grid">
      <template
        v-for="field in fields"
        :key="field.key"
      >
        <LimitField
          v-if="
            field.key === 'max_stream_bytes' ||
            field.key === 'timeout_ms' ||
            field.key === 'max_stream_duration_ms'
          "
          :kind="field.key === 'max_stream_bytes' ? 'bytes' : 'time'"
          :label="field.label"
          :min="field.key === 'timeout_ms' ? 100 : 1"
          :max="field.max"
          :placeholder="t('governance.inheritLimit')"
          :model-value="policy?.[field.key] ?? 0"
          @update:model-value="policy = { ...policy, [field.key]: $event }" />
        <label v-else
          ><span>{{ field.label }}</span>
          <InputNumber
            :placeholder="t('governance.inheritLimit')"
            :model-value="policy?.[field.key] || undefined"
            :input-attrs="{ 'aria-label': t('governance.title') + ' · ' + field.label }"
            :min="0"
            :max="field.max"
            model-event="input"
            hide-button
            @update:model-value="policy = { ...policy, [field.key]: $event ?? 0 }"
          /> </label
      ></template>
    </div>
  </div>
</template>
<style scoped>
.limit-fields {
  display: grid;
  gap: 12px;
  min-width: 0;
}
.limit-fields p {
  margin: 0;
}
.limit-fields .form-grid {
  grid-template-columns: repeat(auto-fit, minmax(min(240px, 100%), 1fr));
}
</style>
