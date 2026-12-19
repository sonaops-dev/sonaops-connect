<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { computed } from 'vue'
import { t } from '../../shared/src/locale'
import type { MessageKey } from '../../shared/src/locale'
import type { UpstreamProbe } from './consoleAPI'

const props = defineProps<{ result: UpstreamProbe }>()
const messages: Record<string, MessageKey> = {
  egress_denied: 'upstreams.destinationDeniedByTheGatewayNetworkPolicy',
  dns_failed: 'upstreams.theGatewayCouldNotResolveTheHostname',
  timeout: 'upstreams.theHealthCheckTimedOut',
  connection_failed: 'upstreams.theGatewayCouldNotConnect',
  tls_failed: 'upstreams.tlsVerificationFailed',
  credential_unavailable: 'upstreams.credentialUnavailable',
  unexpected_status: 'upstreams.theHealthCheckReturnedAnUnexpectedHttpStatus',
}
const summary = computed(() => {
  if (props.result.code === 'timeout' && props.result.kind === 'reachability')
    return t('upstreams.reachabilityTimedOut')
  if (props.result.code !== 'ok')
    return t(messages[props.result.code] ?? 'upstreams.connectionTestFailed')
  return t(
    props.result.kind === 'health' ? 'upstreams.healthPassed' : 'upstreams.reachabilityPassed',
  )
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
</template>
