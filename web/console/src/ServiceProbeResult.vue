<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { computed } from 'vue'
import { t } from '../../shared/src/locale'
import type { MessageKey } from '../../shared/src/locale'
import type { ServiceProbe } from './consoleAPI'

const props = defineProps<{ result: ServiceProbe }>()
const messages: Record<string, MessageKey> = {
  egress_denied: 'services.destinationDeniedByTheGatewayNetworkPolicy',
  dns_failed: 'services.theGatewayCouldNotResolveTheHostname',
  timeout: 'services.theHealthCheckTimedOut',
  connection_failed: 'services.theGatewayCouldNotConnect',
  tls_failed: 'services.tlsVerificationFailed',
  credential_unavailable: 'services.credentialUnavailable',
  unexpected_status: 'services.theHealthCheckReturnedAnUnexpectedHttpStatus',
}
const summary = computed(() => {
  if (props.result.code === 'timeout' && props.result.kind === 'reachability')
    return t('services.reachabilityTimedOut')
  if (props.result.code !== 'ok')
    return t(messages[props.result.code] ?? 'services.connectionTestFailed')
  return t(props.result.kind === 'health' ? 'services.healthPassed' : 'services.reachabilityPassed')
})
</script>

<template>
  <div
    class="action-row"
    role="status"
  >
    <StatusText
      :status="result.code === 'ok' ? 'success' : 'danger'"
      :text="summary"
    />
    <span class="muted">
      <template v-if="result.status">HTTP {{ result.status }} · </template
      >{{ result.latency_ms }} ms
    </span>
  </div>
  <div
    v-for="node in result.results"
    :key="node.host + ':' + node.port"
    class="action-row"
  >
    <code>{{ node.host }} · {{ node.port }}</code>
    <StatusText
      :status="node.code === 'ok' ? 'success' : 'danger'"
      :text="
        node.code === 'ok'
          ? t(result.kind === 'health' ? 'services.healthPassed' : 'services.reachabilityPassed')
          : t(messages[node.code] ?? 'services.connectionTestFailed')
      "
    />
    <span v-if="node.status">HTTP {{ node.status }}</span> <span>{{ node.latency_ms }} ms</span>
  </div>
</template>
