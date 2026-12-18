<script setup lang="ts">
import { displayLimit } from './limitPresentation'
import LimitField from './LimitField.vue'
import { computed } from 'vue'
import type { EffectiveGovernance, GovernanceLimits } from './api'
import { locale, t } from './locale'
const props = defineProps<{
  upstream?: boolean
  effective?: EffectiveGovernance
  previewing?: boolean
}>()
const policy = defineModel<GovernanceLimits>()
const zh = computed(() => locale.value === 'zh-CN')
const scopes = computed(
  () =>
    [
      {
        title: zh.value ? '单个应用' : 'Application',
        rate: 'application_rate_per_minute',
        streams: 'max_streams_per_application',
      },
      { title: 'API', rate: 'api_rate_per_minute', streams: 'max_streams_per_api' },
      {
        title: t('routeForm.upstream'),
        rate: 'upstream_rate_per_minute',
        streams: 'max_streams_per_upstream',
      },
      {
        title: zh.value ? '网关实例' : 'Gateway instance',
        rate: 'instance_rate_per_minute',
        streams: 'max_streams_per_instance',
      },
    ] as const,
)
const metrics = computed(
  () =>
    [
      { key: 'rate', title: zh.value ? '每分钟请求总量' : 'Total requests / min' },
      { key: 'streams', title: zh.value ? '最大并发流数' : 'Concurrent streams' },
    ] as const,
)
const caps = computed(
  () =>
    [
      {
        key: 'timeout_ms',
        kind: 'time',
        label: props.upstream
          ? t('governance.upstreamTimeoutCap')
          : zh.value
            ? '请求超时上限'
            : 'Request timeout cap',
        min: 100,
        max: 10000,
      },
      {
        key: 'rate_per_minute',
        kind: 'rate',
        label: zh.value
          ? '单个应用调用单个 API 的上限（次/分钟）'
          : 'Requests per app per API / min',
        min: 1,
        max: 100000,
      },
      {
        key: 'max_stream_bytes',
        kind: 'bytes',
        label: t('workspace.streamSize'),
        min: 1,
        max: 1073741824,
      },
      {
        key: 'max_stream_duration_ms',
        kind: 'time',
        label: t('workspace.streamDuration'),
        min: 1,
        max: 3600000,
      },
    ] as const,
)
function setLimit(key: keyof GovernanceLimits, value: number) {
  const next = { ...policy.value }
  if (value) next[key] = value
  else delete next[key]
  policy.value = Object.keys(next).length ? next : undefined
}
function hint(key: keyof GovernanceLimits) {
  const value = props.effective?.limits[key]
  if (value == null || !props.effective) return props.previewing ? '' : undefined
  const source = props.effective.sources[key]
  const name =
    source === 'platform'
      ? t('governance.platform')
      : source === 'upstream'
        ? t('routeForm.upstream')
        : 'API'
  return displayLimit(key, value) + ' · ' + name
}
</script>
<template>
  <div class="limit-fields">
    <p class="muted">{{ upstream ? t('governance.upstreamHelp') : t('governance.help') }}</p>
    <div class="matrix">
      <div class="matrix-row columns">
        <span>{{ zh ? '统计范围' : 'Scope' }}</span>
        <span
          v-for="metric in metrics"
          :key="metric.key"
          >{{ metric.title }}</span
        >
      </div>
      <div
        v-for="scope in scopes"
        :key="scope.rate"
        class="matrix-row"
      >
        <span class="scope">{{ scope.title }}</span>
        <div
          v-for="metric in metrics"
          :key="metric.key"
          class="cell"
        >
          <span class="mobile-label">{{ metric.title }}</span>
          <LimitField
            hide-label
            :kind="metric.key"
            :label="scope.title + ' · ' + metric.title"
            :min="1"
            :max="100000"
            :placeholder="t('governance.optional')"
            :model-value="policy?.[scope[metric.key]] ?? 0"
            :hint="hint(scope[metric.key])"
            @update:model-value="setLimit(scope[metric.key], $event)"
          />
        </div>
      </div>
    </div>
    <div class="caps">
      <LimitField
        v-for="cap in caps"
        :key="cap.key"
        :kind="cap.kind"
        :min="cap.min"
        :max="cap.max"
        :placeholder="t('governance.optional')"
        :label="cap.label"
        :model-value="policy?.[cap.key] ?? 0"
        :hint="hint(cap.key)"
        @update:model-value="setLimit(cap.key, $event)"
      />
    </div>
  </div>
</template>
<style scoped>
.limit-fields {
  container: limits / inline-size;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  min-width: 0;
}
.limit-fields p {
  margin: 0;
}
.matrix-row {
  display: grid;
  grid-template-columns: minmax(108px, 0.55fr) repeat(2, minmax(0, 1fr));
  gap: 16px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--color-border-2);
}
.columns {
  background: var(--color-fill-1);
  color: var(--color-text-2);
}
.scope {
  line-height: 32px;
}
.mobile-label {
  display: none;
}
.caps {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 270px), 1fr));
  gap: 16px;
}
@container limits (min-width: 556px) {
  .caps {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@container limits (max-width: 539px) {
  .matrix-row {
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 165px), 1fr));
    gap: 8px 12px;
    padding-inline: 0;
  }
  .columns {
    display: none;
  }
  .scope {
    grid-column: 1/-1;
    font-weight: 500;
  }
  .mobile-label {
    display: block;
    margin-bottom: 6px;
    color: var(--color-text-2);
  }
}
</style>
