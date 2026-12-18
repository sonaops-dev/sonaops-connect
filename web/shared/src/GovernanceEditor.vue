<script setup lang="ts">
import { computed } from 'vue'
import { Collapse, CollapseItem, InputNumber } from '@arco-design/web-vue'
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
      { key: 'rate_per_minute', label: t('apIs.rateLimit'), max: 100000 },
      { key: 'timeout_ms', label: t('routeForm.requestTimeoutMs'), max: 10000 },
      { key: 'max_streams_per_application', label: t('settings.applicationStreams'), max: 100000 },
      { key: 'max_streams_per_api', label: t('settings.apiStreams'), max: 100000 },
      { key: 'max_streams_per_upstream', label: t('settings.upstreamStreams'), max: 100000 },
      { key: 'max_streams_per_instance', label: t('settings.instanceStreams'), max: 100000 },
      { key: 'max_stream_bytes', label: t('governance.bytes'), max: 1073741824 },
      { key: 'max_stream_duration_ms', label: t('governance.duration'), max: 3600000 },
    ] as const,
)
</script>
<template>
  <Collapse class="governance-editor">
    <CollapseItem
      key="limits"
      :header="t('governance.title')"
    >
      <p class="muted">{{ t('governance.help') }}</p>
      <div class="form-grid">
        <label
          v-for="field in fields"
          :key="field.key"
        >
          <span>{{ field.label }}</span>
          <InputNumber
            :placeholder="t('forms.enterNumber')"
            :model-value="policy?.[field.key] ?? 0"
            :input-attrs="{ 'aria-label': t('governance.title') + ' · ' + field.label }"
            :min="0"
            :max="field.max"
            model-event="input"
            hide-button
            @update:model-value="policy = { ...policy, [field.key]: $event ?? 0 }"
          />
        </label>
      </div>
    </CollapseItem>
  </Collapse>
</template>

<style scoped>
.governance-editor {
  margin-block: 16px;
}
.governance-editor p {
  margin-bottom: 16px;
}
@media (max-width: 540px) {
  .governance-editor .form-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
