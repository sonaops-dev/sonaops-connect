<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import { Alert, Badge, Button } from '@arco-design/web-vue'
import { IconCloud } from '@arco-design/web-vue/es/icon'
import { t } from '../../shared/src/locale'
import { usePageData } from '../../shared/src/pageData'
import { admin } from './consoleAPI'
import type { UpstreamDeployment } from './consoleAPI'
import { deploymentLabels } from './deploymentPresentation'

const props = defineProps<{ upstreamId: string; targetAddress: string }>()
const deployment = usePageData(
  () => admin.get<UpstreamDeployment>('upstreams/' + props.upstreamId + '/deployment'),
  null,
)
const view = deployment.data
const showInstances = computed(() => {
  const instances = view.value?.instances ?? []
  return (
    instances.length > 1 ||
    instances.some(
      (instance) =>
        instance.state !== 'effective' ||
        !instance.serving ||
        instance.loaded_address !== props.targetAddress,
    )
  )
})
const stateLabels = {
  effective: 'deployment.effective',
  deploying: 'upstreams.instanceAwaitingTarget',
  failed: 'upstreams.instanceLoadFailed',
  unavailable: 'deployment.unavailable',
} as const
let timer: ReturnType<typeof setInterval>
onMounted(() => {
  timer = setInterval(() => {
    if (document.visibilityState === 'visible') void deployment.refreshInBackground()
  }, 5000)
})
onUnmounted(() => clearInterval(timer))
</script>

<template>
  <div class="gateway-summary">
    <h2><IconCloud aria-hidden="true" />{{ t('settings.gatewayStatus') }}</h2>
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
        <Badge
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
        v-if="showInstances"
        class="gateway-details"
      >
        <summary>{{ t('deployment.viewInstances') }}</summary>
        <ul>
          <li
            v-for="(instance, index) in view.instances"
            :key="instance.id"
          >
            <div class="gateway-instance-state">
              <span
                v-if="view.instances.length > 1"
                class="muted"
              >
                {{ t('upstreams.instance') }} {{ index + 1 }}
              </span>
              <span>{{ t(stateLabels[instance.state]) }}</span>
            </div>
            <code v-if="instance.loaded_address && instance.loaded_address !== targetAddress">
              {{ instance.loaded_address }}
            </code>
            <span
              v-else-if="!instance.loaded_address"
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
  font-size: 16px;
  line-height: 24px;
  font-weight: 500;
}
.gateway-summary h2 svg {
  color: rgb(var(--primary-6));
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
