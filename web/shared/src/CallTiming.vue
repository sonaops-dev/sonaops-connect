<script setup lang="ts">
import { computed } from 'vue'
import { t } from './locale'
import type { CallDiagnostics } from './api'

const props = defineProps<{ detail: CallDiagnostics }>()
const phases = computed(() => {
  const v = props.detail.timing
  return [
    [t('timing.authentication'), v.authentication_us],
    [t('timing.authorization'), v.authorization_us],
    [t('timing.admission'), v.admission_us],
    [t('timing.requestMapping'), v.request_mapping_us],
    [t('timing.responseMapping'), v.response_mapping_us],
    [t('timing.write'), v.downstream_write_us],
  ] as const
})
function duration(value: number | null) {
  if (value === null) return '-'
  if (value < 1000) return value + ' µs'
  if (value < 1000000) return value / 1000 + ' ms'
  return value / 1000000 + ' s'
}
</script>
<template>
  <section class="timeline">
    <h4>{{ t('timing.title') }}</h4>
    <p>{{ t('timing.note') }}</p>
    <dl>
      <dt>{{ t('timing.version') }}</dt>
      <dd>{{ detail.version_id ?? '-' }}</dd>
      <template
        v-for="[label, value] in phases"
        :key="label"
      >
        <dt>{{ label }}</dt>
        <dd>{{ duration(value) }}</dd>
      </template>
    </dl>
    <div
      v-for="(attempt, index) in detail.timing.attempts"
      :key="index"
      class="attempt"
    >
      <h4>
        {{ t('timing.attempt', { number: index + 1 }) }} ·
        {{ attempt.status === null ? t('timing.failed') : 'HTTP ' + attempt.status }}
      </h4>
      <dl>
        <dt>{{ t('timing.offset') }}</dt>
        <dd>+{{ duration(attempt.offset_us) }}</dd>
        <dt>{{ t('timing.connection') }}</dt>
        <dd>
          {{ attempt.reused === null ? '-' : t(attempt.reused ? 'timing.reused' : 'timing.new') }}
        </dd>
        <dt>{{ t('timing.first') }}</dt>
        <dd>{{ duration(attempt.first_byte_us) }}</dd>
        <dt>{{ t('timing.headers') }}</dt>
        <dd>{{ duration(attempt.headers_us) }}</dd>
        <template v-if="attempt.result === 'transport_error'"
          ><dt>{{ t('timing.untilFailure') }}</dt>
          <dd>{{ duration(attempt.duration_us) }}</dd></template
        >
        <template v-if="attempt.retry_wait_us !== null"
          ><dt>{{ t('timing.retry') }}</dt>
          <dd>{{ duration(attempt.retry_wait_us) }}</dd></template
        >
      </dl>
    </div>
  </section>
</template>
<style scoped>
.timeline,
.attempt {
  border-top: 1px solid var(--line);
  padding-top: 16px;
  overflow-wrap: anywhere;
}
.attempt {
  margin-top: 16px;
}
h4 {
  margin: 0 0 12px;
}
p,
dt {
  color: var(--color-text-2);
}
dl {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 8px 16px;
  margin: 0;
}
dd {
  margin: 0;
  font-variant-numeric: tabular-nums;
}
</style>
