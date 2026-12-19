<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { computed } from 'vue'
import { timestamp, type TestEvidence } from '../../../shared/src/api'
import CopyButton from '../../../shared/src/CopyButton.vue'
import { t } from '../../../shared/src/locale'

const props = defineProps<{
  evidence?: TestEvidence | null
  revision?: string
  upstreamConfigId?: string
  technical?: boolean
  notice?: string
  releaseHint?: string
}>()
const details = computed(() => {
  const record = props.evidence
  if (!record) return []
  return [
    [t('evidence.apiRevision'), record.api_revision_id],
    [t('workspace.upstreamConfigRecord'), record.upstream_revision_id],
    [t('evidence.compiler'), record.compiler_digest],
    [t('evidence.policy'), record.policy_digest],
  ].filter(([, value]) => value)
})
const summary = computed(() => {
  if (props.notice) return { status: 'warning', label: props.notice } as const
  const record = props.evidence
  if (!record) return { status: 'normal', label: t('apiTesting.noRecord') } as const
  if (record.upstream_target === 'pending')
    return { status: 'warning', label: t('apiTesting.pendingRecord') } as const
  if (
    (record.api_digest && record.api_digest !== props.revision) ||
    (props.upstreamConfigId && record.upstream_revision_id !== props.upstreamConfigId)
  )
    return { status: 'warning', label: t('apiTesting.outdated') } as const
  if (!props.upstreamConfigId || !record.api_digest || !props.revision)
    return { status: 'normal', label: t('apiTesting.unverified') } as const
  if (record.asserted)
    return {
      status: record.passed ? 'success' : 'warning',
      label: t(record.passed ? 'apiTesting.casePassed' : 'apiTesting.caseFailed'),
    } as const
  const mode = t(record.mode === 'live' ? 'testWorkbench.liveTest' : 'testWorkbench.simulation')
  return {
    status: record.passed ? 'success' : 'warning',
    label: t(record.passed ? 'apiTesting.passed' : 'apiTesting.failed', { mode }),
  } as const
})
</script>
<template>
  <dl
    v-if="technical && evidence"
    class="technical"
  >
    <div
      v-for="[label, value] in details"
      :key="label"
    >
      <dt>{{ label }}</dt>
      <dd>
        <code>{{ value }}</code
        ><CopyButton
          :name="label"
          :value="value"
        />
      </dd>
    </div>
  </dl>
  <div
    v-else
    class="summary"
    role="status"
  >
    <div>
      <StatusText
        :status="summary.status"
        :text="summary.label"
      />
      <span v-if="releaseHint">{{ releaseHint }}</span>
    </div>
    <time
      v-if="evidence && !notice"
      class="muted"
      :datetime="evidence.created_at"
      >{{ timestamp(evidence.created_at) }}</time
    >
  </div>
</template>
<style scoped>
.summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px 16px;
  flex-wrap: wrap;
  padding: 12px 16px;
  background: var(--color-bg-2);
  font-size: 14px;
  line-height: 22px;
  overflow-wrap: anywhere;
}
.summary time {
  font-size: 12px;
}
.technical {
  display: grid;
  gap: 12px;
  margin: 12px 0;
}
.technical dt {
  color: var(--color-text-2);
  font-size: 12px;
}
.technical dd {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  overflow-wrap: anywhere;
}
.technical code {
  user-select: all;
  font-size: 13px;
}
</style>
