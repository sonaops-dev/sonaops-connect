<script setup lang="ts">
import { Select } from '@arco-design/web-vue'
import { ref, watch } from 'vue'
import type { APIRoute } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { admin, type InboundWebhookProfile } from '../consoleAPI'

const props = defineProps<{ route: APIRoute }>()
const profiles = ref<InboundWebhookProfile[]>([])
const error = ref('')

watch(
  () => [props.route.upstream_id, !!props.route.inbound_webhook] as const,
  async ([id, enabled], _, onCleanup) => {
    let cancelled = false
    onCleanup(() => (cancelled = true))
    error.value = ''
    profiles.value = []
    if (!id || !enabled) return
    try {
      const list = await admin.list<InboundWebhookProfile>(`upstreams/${id}/webhook-profiles`)
      if (!cancelled) profiles.value = list.filter((profile) => profile.enabled)
    } catch (e) {
      if (!cancelled) error.value = String(e)
    }
  },
  { immediate: true },
)

function toggle(event: Event) {
  const route = props.route
  if (!(event.target as HTMLInputElement).checked) {
    delete route.inbound_webhook
    return
  }
  route.inbound_webhook = {
    protocol: 'standard_webhooks',
    profile_key: '',
    tolerance_seconds: 300,
    retention_seconds: 86400,
    max_body_bytes: 262144,
  }
  route.method = 'POST'
  route.upstream_method = 'POST'
  if (!route.path.startsWith('/api/webhooks/')) route.path = '/api/webhooks/'
  const previous = route.public_request.body ?? { type: 'object', properties: {} }
  route.public_request = { format: 'json', body_required: true, body: previous }
  const upstream = route.upstream_request.body ?? { type: 'object', properties: {} }
  route.upstream_request = { format: 'json', body_required: true, body: upstream }
  route.bindings = route.bindings.filter((binding) => binding.target.startsWith('body.'))
  route.public_response = { mode: 'single', format: 'json', status: 204 }
  route.outcome = { success_statuses: [204], errors: [] }
  delete route.stream_policy
  delete route.transfer_policy
  delete route.call_policy
  delete route.task
}
</script>

<template>
  <div class="form-grid">
    <label class="api-checkbox">
      <input
        :checked="!!route.inbound_webhook"
        type="checkbox"
        @change="toggle"
      />
      {{ t('workspace.webhook.inbound') }}
    </label>
    <template v-if="route.inbound_webhook">
      <p class="full">{{ t('workspace.webhook.profileHelp') }}</p>
      <label>
        {{ t('workspace.webhook.profile') }}
        <Select
          v-model="route.inbound_webhook.profile_key"
          :aria-label="t('workspace.webhook.profile')"
          :options="profiles.map((profile) => ({ value: profile.key, label: profile.name }))"
        />
      </label>
      <p
        v-if="error"
        role="alert"
      >
        {{ error }}
      </p>
      <label>
        {{ t('workspace.webhook.tolerance') }}
        <input
          v-model.number="route.inbound_webhook.tolerance_seconds"
          type="number"
          min="30"
          max="300"
          required
        />
      </label>
      <label>
        {{ t('workspace.webhook.retention') }}
        <input
          v-model.number="route.inbound_webhook.retention_seconds"
          type="number"
          min="3600"
          max="2592000"
          required
        />
      </label>
      <label>
        {{ t('workspace.websocket.messageBytes') }}
        <input
          v-model.number="route.inbound_webhook.max_body_bytes"
          type="number"
          min="1"
          max="1048576"
          required
        />
      </label>
    </template>
  </div>
</template>
