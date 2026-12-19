<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { ref, onMounted, onUnmounted } from 'vue'
import { Alert, Button } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import { usePageData } from '../../shared/src/pageData'
import { admin } from './consoleAPI'
import type { UpstreamDeployment } from './consoleAPI'
import UpstreamRuntime from './UpstreamRuntime.vue'
import { deploymentLabels } from './deploymentPresentation'

const props = defineProps<{ upstreamId: string; targetAddress: string }>()
const deployment = usePageData(
  () => admin.get<UpstreamDeployment>('upstreams/' + props.upstreamId + '/deployment'),
  null,
)
const view = deployment.data
const now = ref(Date.now())
const stateLabels = {
  effective: 'deployment.effective',
  deploying: 'upstreams.instanceAwaitingTarget',
  failed: 'upstreams.instanceLoadFailed',
  unavailable: 'deployment.unavailable',
} as const
let expiry: ReturnType<typeof setInterval>
let timer: ReturnType<typeof setInterval>
onMounted(() => {
  expiry = setInterval(() => {
    now.value = Date.now()
  }, 1000)
  timer = setInterval(() => {
    if (document.visibilityState === 'visible') void deployment.refreshInBackground()
  }, 5000)
})
onUnmounted(() => {
  clearInterval(timer)
  clearInterval(expiry)
})
</script>

<template>
  <div class="gateway-summary">
    <h2>{{ t('settings.gatewayStatus') }}</h2>
    <Alert
      v-if="deployment.error.value"
      type="error"
    >
      <span>{{ t('upstreams.gatewayStatusLoadFailed') }}</span>
      <Button
        size="mini"
        class="gateway-retry"
        :loading="deployment.busy.value"
        @click="deployment.refresh"
      >
        {{ t('upstreams.retryGatewayStatus') }}
      </Button>
    </Alert>
    <template v-else-if="view">
      <div
        class="gateway-state"
        role="status"
      >
        <StatusText
          :status="deploymentLabels[view.status].status"
          :text="t(deploymentLabels[view.status].text)"
        />
        <span
          v-if="view.total"
          class="muted"
        >
          {{ t('upstreams.gatewaysReady', { ready: view.ready, total: view.total }) }}
        </span>
        <span
          v-if="view.offline"
          class="muted"
        >
          {{ t('upstreams.gatewaysOffline', { count: view.offline }) }}
        </span>
      </div>
      <details
        v-if="view.instances.length"
        class="gateway-details"
      >
        <summary>{{ t('deployment.viewInstances') }}</summary>
        <ul>
          <li
            v-for="(instance, index) in view.instances"
            :key="instance.id"
          >
            <div class="gateway-instance-state">
              <span class="muted">
                {{ t('upstreams.instance') }} {{ index + 1 }} · <code>{{ instance.id }}</code>
              </span>
              <span>{{ t(stateLabels[instance.state]) }}</span>
            </div>
            <UpstreamRuntime
              v-if="instance.runtime && Date.parse(instance.runtime.expires_at) > now"
              :view="instance.runtime"
              :addresses="instance.loaded_addresses"
            />
            <span
              v-else
              class="muted"
              >{{ t('runtime.unavailable') }}</span
            >
            <code
              v-if="
                (!instance.runtime || Date.parse(instance.runtime.expires_at) <= now) &&
                instance.loaded_addresses.length &&
                instance.loaded_addresses.join(', ') !== targetAddress
              "
            >
              {{ instance.loaded_addresses.join(', ') }}
            </code>
            <span
              v-if="!instance.loaded_addresses.length"
              class="muted"
            >
              {{ t('upstreams.noLoadedAddress') }}
            </span>
            <span
              v-if="!instance.serving && instance.state !== 'unavailable'"
              class="muted"
            >
              {{ t('upstreams.instanceNotServing') }}
            </span>
          </li>
        </ul>
      </details>
    </template>
    <span
      v-else
      class="muted"
      role="status"
      >{{ t('settings.checkingGateway') }}</span
    >
  </div>
</template>

<style scoped>
.gateway-summary h2 {
  display: flex;
  gap: 8px;
  align-items: center;
  margin: 0 0 12px;
}
.gateway-state {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 16px;
  line-height: 22px;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.gateway-retry {
  margin-block-start: 6px;
}
.gateway-details {
  margin-block-start: 12px;
}
.gateway-details summary {
  cursor: pointer;
}
.gateway-details ul {
  list-style: none;
  padding: 0;
  margin: 4px 0 0;
}
.gateway-instance-state {
  display: flex;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 2px 8px;
}
.gateway-details li {
  display: grid;
  gap: 2px;
  padding: 8px 0;
  border-bottom: 1px solid var(--line);
  overflow-wrap: anywhere;
}
</style>
