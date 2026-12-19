<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button } from '@arco-design/web-vue'
import { locale, t } from '../../../shared/src/locale'
import { provideLimitValidation } from '../../../shared/src/limitValidation'
import { displayLimit } from '../../../shared/src/limitPresentation'
import GovernanceFields from '../../../shared/src/GovernanceFields.vue'
import LimitField from '../../../shared/src/LimitField.vue'
import type { APIRoute, EffectiveGovernance } from '../../../shared/src/api'
import { admin } from '../consoleAPI'
import { useConsoleAccess } from '../access'

const props = defineProps<{ route: APIRoute; visible: boolean }>()
const zh = computed(() => locale.value === 'zh-CN')
const access = useConsoleAccess()
interface Preview {
  default_timeout_ms: number
  default_rate_per_minute: number
  effective: EffectiveGovernance
}
const preview = ref<Preview>()
const failed = ref(false)
const retry = ref(0)
const invalid = provideLimitValidation()
const source = computed(() => {
  const r = props.route
  if (!props.visible || !r.upstream_id || !access.can('apis:write', 'upstream', r.upstream_id))
    return
  const stream = r.stream_policy ?? r.websocket_policy
  return {
    upstream_id: r.upstream_id,
    timeout_ms: r.timeout_ms,
    rate_per_minute: r.rate_per_minute,
    governance: r.governance,
    stream: stream
      ? { max_duration_ms: stream.max_duration_ms, max_bytes: stream.max_bytes }
      : undefined,
  }
})
watch(
  [source, retry, invalid],
  ([value], _, cleanup) => {
    failed.value = false
    preview.value = undefined
    if (!value || invalid.value) return
    let current = true
    const timer = window.setTimeout(async () => {
      try {
        const data = await admin.send<Preview>('apis/limits', 'POST', value)
        if (current) preview.value = data
      } catch {
        if (current) failed.value = true
      }
    }, 300)
    cleanup(() => {
      current = false
      window.clearTimeout(timer)
    })
  },
  { deep: true, immediate: true },
)
const summary = computed(() => {
  if (!preview.value) return ''
  const { limits } = preview.value.effective
  return zh.value
    ? '预计每个应用调用此 API 最多 ' +
        displayLimit('rate_per_minute', limits.rate_per_minute) +
        '，超时 ' +
        displayLimit('timeout_ms', limits.timeout_ms) +
        '。应用自身的限制还可能进一步收紧。'
    : 'Preview per app for this API — ' +
        displayLimit('rate_per_minute', limits.rate_per_minute) +
        ', ' +
        displayLimit('timeout_ms', limits.timeout_ms) +
        ' timeout. Application limits may reduce these values.'
})
</script>
<template>
  <section>
    <h3>{{ t('workspace.baselineLimits') }}</h3>
    <div class="form-grid">
      <LimitField
        kind="time"
        :label="t('workspace.requestTimeout')"
        :placeholder="t('upstreamChanges.platformDefault')"
        v-model="route.timeout_ms"
        :min="100"
        :max="10000"
        :hint="
          preview
            ? (zh ? '平台默认 ' : 'Platform default ') +
              displayLimit('timeout_ms', preview.default_timeout_ms)
            : source
              ? ''
              : undefined
        "
      />
      <LimitField
        kind="rate"
        :label="t('routeForm.rateLimitPerApplicationRequestsMin')"
        :placeholder="t('upstreamChanges.platformDefault')"
        v-model="route.rate_per_minute"
        :min="1"
        :max="60000"
        :hint="
          preview
            ? (zh ? '平台默认 ' : 'Platform default ') +
              displayLimit('rate_per_minute', preview.default_rate_per_minute)
            : source
              ? ''
              : undefined
        "
      />
    </div>
    <p
      role="status"
      class="summary"
    >
      <template v-if="invalid">{{
        zh ? '请修正数值后再查看预计限制。' : 'Correct the values to preview limits.'
      }}</template>
      <template v-else-if="preview">{{ summary }}</template>
      <template v-else-if="failed"
        >{{
          zh
            ? '暂时无法计算。请检查填写的限制和上游发布状态。'
            : 'Check the entered limits and the published upstream.'
        }}
        <Button
          size="small"
          type="text"
          @click="retry++"
          >{{ t('developerDetails.retry') }}</Button
        >
      </template>
      <template v-else-if="!source">{{
        zh
          ? '选择有配置权限的已发布上游后，可预览限制。'
          : 'Select a published upstream with API write access to preview limits.'
      }}</template>
      <template v-else>{{ zh ? '正在计算草稿限制…' : 'Calculating draft limits…' }}</template>
    </p>
  </section>
  <section>
    <details :open="!!route.governance || invalid">
      <summary>{{ t('governance.title') }}</summary>
      <GovernanceFields
        v-model="route.governance"
        :effective="preview?.effective"
        :previewing="!!source"
      />
    </details>
  </section>
</template>
<style scoped>
summary {
  cursor: pointer;
  font-weight: 500;
  line-height: 24px;
}
details[open] summary {
  margin-bottom: 16px;
}
.summary {
  line-height: 22px;
  color: var(--color-text-2);
  margin: 0;
}
</style>
