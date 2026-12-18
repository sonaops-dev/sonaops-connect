<script setup lang="ts">
import { computed, ref } from 'vue'
import { Badge, Button, Textarea } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import Modal from '../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import EffectiveGovernance from './api/EffectiveGovernance.vue'
import { admin } from './consoleAPI'
import type { AuthProfile, Upstream, UpstreamApplyPreview } from './consoleAPI'
import UpstreamChanges from './UpstreamChanges.vue'
import UpstreamProbeResult from './UpstreamProbeResult.vue'

const props = defineProps<{
  upstream: Upstream
  profiles: AuthProfile[]
  blocked: boolean
  restricted: boolean
}>()
const emit = defineEmits<{ close: []; applied: [] }>()
const note = ref('')
const { busy, error, run } = useAction()
const path = computed(() => 'upstreams/' + props.upstream.id)
const preview = usePageData(
  () =>
    admin.send<UpstreamApplyPreview>(path.value + '/preview', 'POST', {
      generation: props.upstream.draft_generation,
    }),
  null,
)
const plan = computed(() => preview.data.value)
const names = computed(() =>
  Object.fromEntries((plan.value?.upstream.affected_apis ?? []).map((api) => [api.id, api.name])),
)
const canSubmit = computed(
  () =>
    !!plan.value?.id &&
    !plan.value.validation_error &&
    !props.blocked &&
    !preview.busy.value &&
    !preview.error.value &&
    (!plan.value.upstream.probe || plan.value.upstream.probe.code === 'ok'),
)

function isBusy() {
  return busy.value || preview.busy.value
}
function hasWork() {
  return !!note.value
}
defineExpose({ isBusy, hasWork })

function refreshPreview() {
  error.value = ''
  return preview.refresh()
}

function apply() {
  if (!canSubmit.value || isBusy() || !plan.value) return
  const previewID = plan.value.id
  return run(async () => {
    await admin.send(path.value + '/apply', 'POST', {
      preview_id: previewID,
      note: note.value,
    })
    emit('applied')
  }, t('deployment.submitted'))
}
</script>

<template>
  <Modal
    :visible="!restricted"
    :title="t('upstreams.previewApply')"
    :submit="plan?.id ? t('upstreams.confirmApply') : undefined"
    :busy="isBusy()"
    :submit-disabled="!canSubmit"
    :error="error || preview.error.value"
    wide
    @close="emit('close')"
    @submit="apply"
  >
    <p
      v-if="preview.busy.value"
      role="status"
    >
      {{ t('upstreams.checkingImpact') }}
    </p>
    <template v-else-if="plan && !preview.error.value">
      <h3>{{ upstream.name }}</h3>
      <UpstreamChanges
        :current="plan.upstream.current"
        :next="plan.upstream.proposed"
        :next-label="t('upstreams.proposedConfig')"
        :current-label="t('upstreams.targetConfiguration')"
        :profiles="profiles"
      />
      <section class="apply-checks">
        <h3>{{ t('upstreams.validation') }}</h3>
        <Badge
          v-if="!plan.validation_error"
          status="success"
          :text="t('upstreams.policyChecksPassed')"
        />
        <UpstreamProbeResult
          v-if="plan.upstream.probe"
          :result="plan.upstream.probe"
        />
        <p
          v-else
          class="muted"
        >
          {{ t('upstreams.connectionUnchanged') }}
        </p>
      </section>
      <section
        v-if="!plan.validation_error"
        class="apply-impact"
      >
        <h3>{{ t('upstreams.affectedApis') }}</h3>
        <p v-if="plan.upstream.affected_apis.length">
          {{ t('upstreams.applyImpact', { count: plan.upstream.affected_apis.length }) }}
        </p>
        <p v-else>{{ t('upstreams.noPublishedReferences') }}</p>
        <ul
          v-if="plan.upstream.affected_apis.length"
          :aria-label="t('upstreams.affectedApis')"
        >
          <li
            v-for="api in plan.upstream.affected_apis"
            :key="api.id"
          >
            <strong>{{ api.name }}</strong>
            <code>{{ api.method }} {{ api.path }}</code>
          </li>
        </ul>
      </section>
      <details v-if="!plan.validation_error && Object.keys(plan.effective_governance).length">
        <summary>{{ t('governance.effective') }}</summary>
        <EffectiveGovernance
          :policies="plan.effective_governance"
          :names="names"
          compact
        />
      </details>
      <label v-if="plan.id">
        {{ t('common.notes') }}
        <Textarea
          v-model.trim="note"
          :max-length="500"
          :textarea-attrs="{ 'aria-label': t('common.notes'), rows: 2 }"
        />
      </label>
    </template>
    <template #actions>
      <Button
        v-if="preview.error.value || error || plan?.validation_error"
        :disabled="blocked || isBusy()"
        @click="refreshPreview"
      >
        {{ t('oneTimeRecovery.retryRefresh') }}
      </Button>
    </template>
  </Modal>
</template>

<style scoped>
.apply-checks,
.apply-impact {
  display: grid;
  gap: 8px;
}
.apply-checks h3,
.apply-impact h3,
.apply-checks p,
.apply-impact p {
  margin: 0;
}
.apply-impact ul {
  list-style: none;
  margin: 0;
  padding: 0;
  max-block-size: 14rem;
  overflow: auto;
}
.apply-impact li {
  display: flex;
  flex-wrap: wrap;
  column-gap: 12px;
  padding: 8px 0;
  border-top: 1px solid var(--line);
  overflow-wrap: anywhere;
}
</style>
