<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { computed, ref, watch } from 'vue'
import { Alert, Textarea } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import PageSkeleton from '../../shared/src/PageSkeleton.vue'
import { uiMessage } from '../../shared/src/api'
import { useAction, usePageData } from '../../shared/src/pageData'
import EffectiveGovernance from './api/EffectiveGovernance.vue'
import { admin } from './consoleAPI'
import type { AuthProfile, Upstream, UpstreamApplyPreview } from './consoleAPI'
import UpstreamRegression from './UpstreamRegression.vue'
import UpstreamChanges from './UpstreamChanges.vue'
import UpstreamProbeResult from './UpstreamProbeResult.vue'

const props = defineProps<{
  upstream: Upstream
  profiles: AuthProfile[]
  blocked: boolean
}>()
const emit = defineEmits<{ applied: [] }>()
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
const regressionReady = ref(false)
const expired = ref(false)
watch(plan, (entry, _previous, cleanup) => {
  regressionReady.value = false
  expired.value = false
  if (!entry?.id) return
  const timer = setTimeout(
    () => {
      expired.value = true
    },
    Math.max(0, Date.parse(entry.expires_at) - Date.now()),
  )
  cleanup(() => clearTimeout(timer))
})
const tooLong = computed(() => new TextEncoder().encode(note.value).length > 500)
const retryVisible = computed(
  () =>
    preview.status.value === 'refreshing' ||
    !!preview.error.value ||
    !!error.value ||
    !!plan.value?.validation_error ||
    expired.value,
)
const canSubmit = computed(
  () =>
    !!plan.value?.id &&
    (!plan.value.upstream.affected_apis.length || regressionReady.value) &&
    !retryVisible.value &&
    !tooLong.value &&
    !props.blocked &&
    !preview.busy.value &&
    (!plan.value.upstream.probe || plan.value.upstream.probe.code === 'ok'),
)

function isBusy() {
  return busy.value
}
function hasWork() {
  return !!note.value
}
defineExpose({
  isBusy,
  hasWork,
  apply,
  canSubmit,
  retryVisible,
  refreshPreview,
  refreshing: preview.busy,
})

async function refreshPreview() {
  if (props.blocked || isBusy() || preview.busy.value) return
  await preview.refresh()
  error.value = ''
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
  <section class="application-review">
    <PageSkeleton
      v-if="preview.status.value === 'initial-loading'"
      layout="editor"
    />
    <Alert
      v-if="error || preview.error.value"
      type="error"
      >{{ uiMessage(error || preview.error.value) }}</Alert
    >
    <Alert
      v-if="expired"
      type="warning"
      >{{ t('upstreams.previewExpired') }}</Alert
    >
    <template v-if="plan && !['forbidden', 'unauthenticated'].includes(preview.status.value)">
      <UpstreamChanges
        :current="plan.upstream.current"
        :next="plan.upstream.proposed"
        :next-label="t('upstreams.proposedConfig')"
        :current-label="t('upstreams.targetConfiguration')"
        :profiles="profiles"
      />
      <section class="apply-checks">
        <h3>{{ t('upstreams.validation') }}</h3>
        <StatusText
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
            <span>{{ api.name }}</span>
            <code>{{ api.method }} {{ api.path }}</code>
          </li>
        </ul>
      </section>
      <section
        v-if="!plan.validation_error && plan.upstream.affected_inbound?.length"
        class="apply-impact"
      >
        <h3>{{ t('wh.affected') }}</h3>
        <ul :aria-label="t('wh.affected')">
          <li
            v-for="entry in plan.upstream.affected_inbound"
            :key="entry.id"
          >
            <span>{{ entry.name }}</span
            ><code>{{ entry.method }} {{ entry.path }}</code>
          </li>
        </ul>
      </section>
      <UpstreamRegression
        v-if="plan.id && plan.upstream.regression"
        :key="plan.id"
        v-model="regressionReady"
        :plan="plan"
        :names="names"
        :blocked="blocked || expired || busy || preview.busy.value"
      />
      <section v-if="!plan.validation_error && Object.keys(plan.effective_governance).length">
        <EffectiveGovernance
          :policies="plan.effective_governance"
          :names="names"
        />
      </section>
      <label v-if="plan.id">
        {{ t('common.notes') }}
        <Textarea
          v-model.trim="note"
          :max-length="500"
          :error="tooLong"
          :disabled="busy"
          :textarea-attrs="{ 'aria-label': t('common.notes'), rows: 2 }"
        />
        <small
          v-if="tooLong"
          class="error-notice"
          >{{ t('versions.noteLimit') }}</small
        >
      </label>
    </template>
  </section>
</template>
<style scoped>
.application-review {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 24px;
  background: var(--color-bg-2);
  padding: 24px;
}
.application-review label {
  display: grid;
  gap: 8px;
}
@container workspace (max-width:560px) {
  .application-review {
    padding: 16px;
  }
}
.apply-checks,
.apply-impact {
  display: grid;
  gap: 8px;
}
.apply-impact ul {
  list-style: none;
  margin: 0;
  padding: 0;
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
