<script setup lang="ts">
import type { TestEvidence } from '../../../shared/src/api'
import { timestamp } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { Badge } from '@arco-design/web-vue'
import { computed } from 'vue'
const props = defineProps<{
  evidence?: TestEvidence | null
  revision?: string
  upstreamRevision?: string
}>()
const matches = computed(
  () =>
    props.evidence?.api_digest !== undefined &&
    props.evidence.upstream_target !== 'draft' &&
    props.evidence.api_digest === props.revision &&
    props.evidence.upstream_revision === props.upstreamRevision,
)
</script>
<template>
  <div
    v-if="evidence"
    class="test-evidence"
  >
    <div class="action-row">
      <Badge
        :status="evidence.passed ? (matches ? 'success' : 'normal') : 'danger'"
        :text="evidence.passed ? t('evidence.passed') : t('evidence.failed')"
      />
      <span>{{ evidence.mode }} · {{ timestamp(evidence.created_at) }}</span>
      <Badge
        :status="matches ? 'success' : 'warning'"
        :text="matches ? t('evidence.matches') : t('evidence.verifyTarget')"
      />
    </div>
    <details>
      <summary>{{ t('evidence.target') }}</summary>
      <dl>
        <dt>{{ t('evidence.apiRevision') }}</dt>
        <dd>
          <code>{{ evidence.api_revision_id || '—' }}</code>
        </dd>
        <dt>{{ t('workspace.upstreamRevision') }}</dt>
        <dd>
          <code>{{ evidence.upstream_revision_id }}</code>
        </dd>
        <dt>{{ t('evidence.compiler') }}</dt>
        <dd>
          <code>{{ evidence.compiler_digest }}</code>
        </dd>
        <dt>{{ t('evidence.policy') }}</dt>
        <dd>
          <code>{{ evidence.policy_digest }}</code>
        </dd>
      </dl>
    </details>
  </div>
  <p
    v-else
    class="muted"
  >
    {{ t('evidence.none') }}
  </p>
</template>
<style scoped>
.test-evidence {
  display: grid;
  gap: 8px;
}
.test-evidence dd {
  margin: 4px 0 10px;
  overflow-wrap: anywhere;
}
</style>
