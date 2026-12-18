<script setup lang="ts">
import type { TestEvidence } from '../../../shared/src/api'
import CopyButton from '../../../shared/src/CopyButton.vue'
import { timestamp } from '../../../shared/src/api'
import { locale, t } from '../../../shared/src/locale'
import { Badge } from '@arco-design/web-vue'
import { computed } from 'vue'
const props = defineProps<{
  evidence?: TestEvidence | null
  revision?: string
  upstreamConfigId?: string
}>()
const text = (zh: string, en: string) => (locale.value === 'zh-CN' ? zh : en)
const mode = computed(() =>
  props.evidence?.mode === 'simulate'
    ? t('testWorkbench.simulation')
    : props.evidence?.mode === 'live'
      ? t('testWorkbench.liveTest')
      : props.evidence?.mode,
)
const changed = computed(
  () =>
    props.evidence?.upstream_target === 'pending' ||
    (props.revision &&
      props.evidence?.api_digest &&
      props.evidence.api_digest !== props.revision) ||
    (props.upstreamConfigId &&
      props.evidence?.upstream_revision_id &&
      props.evidence.upstream_revision_id !== props.upstreamConfigId),
)
const matches = computed(
  () =>
    Boolean(props.upstreamConfigId) &&
    props.evidence?.api_digest !== undefined &&
    props.evidence.upstream_target === 'applied' &&
    props.evidence.api_digest === props.revision &&
    props.evidence.upstream_revision_id === props.upstreamConfigId,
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
      <span>{{ mode }} · {{ timestamp(evidence.created_at) }}</span>
      <Badge
        :status="matches ? 'success' : 'warning'"
        :text="
          matches
            ? t('evidence.matches')
            : changed
              ? text(
                  '测试目标不同，请重新测试当前配置',
                  'Different target. Retest the current configuration.',
                )
              : text(
                  '尚未确认测试记录是否对应当前配置',
                  'Test target has not been verified against the current configuration.',
                )
        "
      />
    </div>
    <details>
      <summary>{{ t('evidence.target') }}</summary>
      <dl>
        <dt>{{ t('evidence.apiRevision') }}</dt>
        <dd>
          <code>{{
            evidence.api_revision_id || text('未记录修订 ID', 'No recorded revision ID')
          }}</code
          ><CopyButton
            v-if="evidence.api_revision_id"
            :name="t('evidence.apiRevision')"
            :value="evidence.api_revision_id"
          />
        </dd>
        <dt>{{ t('workspace.upstreamConfigRecord') }}</dt>
        <dd>
          <code>{{
            evidence.upstream_revision_id || text('未记录修订 ID', 'No recorded revision ID')
          }}</code
          ><CopyButton
            v-if="evidence.upstream_revision_id"
            :name="t('workspace.upstreamConfigRecord')"
            :value="evidence.upstream_revision_id"
          />
        </dd>
        <dt>{{ t('evidence.compiler') }}</dt>
        <dd>
          <code>{{ evidence.compiler_digest }}</code
          ><CopyButton
            v-if="evidence.compiler_digest"
            :name="t('evidence.compiler')"
            :value="evidence.compiler_digest"
          />
        </dd>
        <dt>{{ t('evidence.policy') }}</dt>
        <dd>
          <code>{{ evidence.policy_digest }}</code
          ><CopyButton
            v-if="evidence.policy_digest"
            :name="t('evidence.policy')"
            :value="evidence.policy_digest"
          />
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
  padding: 12px;
  background: var(--color-fill-1);
  border-radius: 6px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.test-evidence summary {
  cursor: pointer;
  color: var(--color-text-2);
}
.test-evidence dl {
  display: grid;
  gap: 8px;
  grid-template-columns: minmax(100px, 24%) minmax(0, 1fr);
}
.test-evidence dd {
  margin: 0;
  user-select: all;
  overflow-wrap: anywhere;
}
</style>
