<script setup lang="ts">
import { enableWebhook } from './formats'
import LimitField from '../../../shared/src/LimitField.vue'
import { Switch, Select, Button, Spin } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import { message, uiMessage, type APIRoute } from '../../../shared/src/api'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { admin, type InboundWebhookProfile } from '../consoleAPI'
import Modal from '../../../shared/src/Modal.vue'

const props = defineProps<{ route: APIRoute; profileVersion?: number; blocked?: boolean }>()
const emit = defineEmits<{ manage: []; selectUpstream: [] }>()
const access = useConsoleAccess()
const mayRead = computed(() => access.can('upstreams:read', 'upstream', props.route.upstream_id))
const mayWrite = computed(() => access.can('upstreams:write', 'upstream', props.route.upstream_id))
const mayRotate = computed(() =>
  access.can('credentials:rotate', 'upstream', props.route.upstream_id),
)
const refresh = ref(0)
const loading = ref(false)
const showLoading = ref(false)
const profiles = ref<InboundWebhookProfile[]>([])
const error = ref('')
const pendingToggle = ref<boolean>()

const available = computed(() => profiles.value.filter((profile) => profile.enabled))
const selected = computed(() =>
  available.value.find((profile) => profile.key === props.route.inbound_webhook?.profile_key),
)
const activeCredential = computed(() =>
  selected.value?.versions.some((version) => version.state === 'active'),
)
watch(
  () => props.route.upstream_id,
  (next, previous) => {
    if (previous && next !== previous && props.route.inbound_webhook)
      props.route.inbound_webhook.profile_key = ''
  },
)
watch(
  () =>
    [
      props.route.upstream_id,
      !!props.route.inbound_webhook,
      mayRead.value,
      props.profileVersion,
      refresh.value,
    ] as const,
  async ([id, enabled, read], _, onCleanup) => {
    error.value = ''
    profiles.value = []
    loading.value = false
    showLoading.value = false
    if (!id || !enabled || !read) return
    let cancelled = false
    loading.value = true
    const timer = window.setTimeout(() => (showLoading.value = true), 180)
    onCleanup(() => {
      cancelled = true
      window.clearTimeout(timer)
    })
    try {
      const list = await admin.list<InboundWebhookProfile>(`upstreams/${id}/webhook-profiles`)
      if (!cancelled) profiles.value = list
    } catch (e) {
      if (!cancelled) error.value = uiMessage(message(e))
    } finally {
      window.clearTimeout(timer)
      if (!cancelled) loading.value = false
    }
  },
  { immediate: true },
)

function toggle(enabled: boolean) {
  pendingToggle.value = enabled
  const route = props.route
  const unchangedDefaults = !!route.inbound_webhook
    ? JSON.stringify(route.inbound_webhook) ===
      JSON.stringify({
        protocol: 'standard_webhooks',
        profile_key: '',
        tolerance_seconds: 300,
        retention_seconds: 86400,
        max_body_bytes: 262144,
      })
    : route.method === 'GET' &&
      route.path === '/api/' &&
      route.upstream_method === 'GET' &&
      JSON.stringify(route.public_request) === JSON.stringify({ format: 'none' }) &&
      JSON.stringify(route.upstream_request) === JSON.stringify({ format: 'none' }) &&
      route.bindings.length === 0 &&
      JSON.stringify(route.public_response) ===
        JSON.stringify({ mode: 'single', format: 'json', status: 200 }) &&
      JSON.stringify(route.outcome) === JSON.stringify({ success_statuses: [200], errors: [] }) &&
      !route.stream_policy &&
      !route.transfer_policy &&
      !route.call_policy &&
      !route.task
  if (unchangedDefaults) confirmToggle()
}

function confirmToggle() {
  const enabled = pendingToggle.value
  pendingToggle.value = undefined
  const route = props.route
  if (!enabled) {
    delete route.inbound_webhook
    if (route.path.startsWith('/api/webhooks/'))
      route.path = '/api/' + route.path.slice('/api/webhooks/'.length)
    return
  }
  enableWebhook(route)
}
</script>

<template>
  <section class="webhook option-fields">
    <div class="action-row">
      <span>{{ t('workspace.webhook.inbound') }}</span>
      <Switch
        :aria-label="t('workspace.webhook.inbound')"
        :model-value="!!route.inbound_webhook"
        @change="toggle($event === true)"
      />
    </div>
    <template v-if="route.inbound_webhook">
      <div class="profile">
        <div class="action-row">
          <h4>{{ t('ingress.verify') }}</h4>
          <span class="muted">Standard Webhooks</span>
        </div>
        <div
          class="action-row"
          v-if="!route.upstream_id"
        >
          {{ t('ingress.chooseTarget') }}
          <Button
            type="text"
            @click="emit('selectUpstream')"
            >{{ t('routeForm.selectUpstream') }}</Button
          >
        </div>
        <p v-else-if="!mayRead">{{ t('ingress.restricted') }}</p>
        <div
          v-else-if="loading"
          class="action-row"
          role="status"
        >
          <template v-if="showLoading"><Spin :size="14" />{{ t('common.loading') }}</template>
        </div>
        <div
          v-else-if="error"
          class="action-row"
          role="alert"
        >
          <span>{{ error }}</span>
          <Button @click="refresh++">{{ t('oneTimeRecovery.retryRefresh') }}</Button>
        </div>
        <template v-else>
          <div
            class="selector"
            v-if="available.length"
          >
            <Select
              :model-value="selected?.key"
              :placeholder="t('ingress.chooseProfile')"
              :aria-label="t('workspace.webhook.profile')"
              :options="available.map((profile) => ({ value: profile.key, label: profile.name }))"
              @change="route.inbound_webhook.profile_key = String($event)"
            />
            <Button
              v-if="mayWrite || mayRotate"
              :disabled="blocked"
              @click="emit('manage')"
              >{{ t('ingress.manage') }}</Button
            >
          </div>
          <div
            v-else
            class="action-row"
          >
            <span>{{ t(profiles.length ? 'ingress.allDisabled' : 'ingress.noProfile') }}</span>
            <Button
              v-if="mayWrite || (profiles.length && mayRotate)"
              :disabled="blocked"
              @click="emit('manage')"
              >{{ t(profiles.length ? 'ingress.manage' : 'workspace.webhook.addProfile') }}</Button
            >
            <span v-else>{{ t('ingress.requestSetup') }}</span>
          </div>
          <p
            v-if="route.inbound_webhook.profile_key && !selected"
            role="status"
          >
            {{ t('ingress.unavailable') }}
          </p>
          <p
            v-else-if="selected && !activeCredential"
            role="status"
          >
            {{ t('ingress.inactive') }}
          </p>
          <p
            v-else-if="!selected && available.length"
            class="muted"
          >
            {{ t('ingress.required') }}
          </p>
        </template>
      </div>
      <section class="limits">
        <h4>{{ t('ingress.limits') }}</h4>
        <div class="limit-fields">
          <LimitField
            v-model="route.inbound_webhook.tolerance_seconds"
            kind="seconds"
            :label="t('workspace.webhook.tolerance')"
            :min="30"
            :max="300"
          />
          <LimitField
            v-model="route.inbound_webhook.retention_seconds"
            kind="seconds"
            :label="t('workspace.webhook.retention')"
            :min="3600"
            :max="2592000"
          />
          <LimitField
            v-model="route.inbound_webhook.max_body_bytes"
            kind="bytes"
            :label="t('workspace.webhook.payloadSize')"
            :min="1"
            :max="1048576"
          />
        </div>
      </section>
    </template>
  </section>
  <Modal
    v-if="pendingToggle !== undefined"
    :title="t(pendingToggle ? 'webhookToggle.enableTitle' : 'webhookToggle.disableTitle')"
    :submit="t(pendingToggle ? 'webhookToggle.enable' : 'webhookToggle.disable')"
    :busy="false"
    @close="pendingToggle = undefined"
    @submit="confirmToggle"
  >
    <p>{{ t(pendingToggle ? 'webhookToggle.enableWarning' : 'webhookToggle.disableWarning') }}</p>
  </Modal>
</template>
<style scoped>
.webhook,
.profile,
.limits {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
  min-width: 0;
}
.webhook {
  gap: 20px;
  container-type: inline-size;
}
h4,
p {
  margin: 0;
}
h4 {
  font-size: 14px;
  line-height: 22px;
  font-weight: 500;
}
.selector {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 8px;
}
.limit-fields {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
}
@container (max-width:719px) {
  .limit-fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@container (max-width:479px) {
  .limit-fields,
  .selector {
    grid-template-columns: minmax(0, 1fr);
  }
  .selector > .arco-btn {
    justify-self: start;
  }
}
</style>
