<script setup lang="ts">
import { timestamp } from '../../shared/src/api'
import { t, type MessageKey } from '../../shared/src/locale'
import StatusText from '../../shared/src/StatusText.vue'
import type { UpstreamRuntime, RuntimeProbe } from './consoleAPI'

defineProps<{ view: UpstreamRuntime; addresses: string[] }>()
const states = {
  primary: 'runtime.primary',
  standby: 'runtime.standby',
  failover: 'runtime.failover',
  disabled: 'nodes.disabled',
  probe_failure: 'runtime.probe_failure',
  passive_failure: 'runtime.passive_failure',
  circuit_open: 'runtime.circuit_open',
} as const
const messages: Record<string, MessageKey> = {
  ok: 'runtime.passed',
  egress_denied: 'upstreams.destinationDeniedByTheGatewayNetworkPolicy',
  dns_failed: 'upstreams.theGatewayCouldNotResolveTheHostname',
  timeout: 'upstreams.theHealthCheckTimedOut',
  connection_failed: 'upstreams.theGatewayCouldNotConnect',
  tls_failed: 'upstreams.tlsVerificationFailed',
  credential_unavailable: 'upstreams.credentialUnavailable',
  unexpected_status: 'upstreams.theHealthCheckReturnedAnUnexpectedHttpStatus',
}
function probeText(p: RuntimeProbe) {
  return [
    timestamp(p.at),
    t(messages[p.code] ?? 'upstreams.connectionTestFailed'),
    p.status && 'HTTP ' + p.status,
    p.latency_ms + ' ms',
  ]
    .filter(Boolean)
    .join(' · ')
}
</script>

<template>
  <p class="muted">{{ t('runtime.snapshot', { at: timestamp(view.observed_at) }) }}</p>
  <span>{{ t('runtime.draining', { count: view.draining }) }}</span>
  <section
    v-for="(node, i) in view.nodes"
    :key="addresses[i]"
    class="runtime-node"
  >
    <div class="action-row">
      <code>{{ addresses[i] }}</code>
      <span v-if="node.role !== 'disabled'">{{ t(`nodes.${node.role}`) }}</span>
      <StatusText
        :status="
          ['probe_failure', 'passive_failure', 'circuit_open'].includes(node.state)
            ? 'danger'
            : node.state === 'failover'
              ? 'warning'
              : 'normal'
        "
        :text="t(states[node.state])"
      />
      <span>{{ t('runtime.active', { count: node.active }) }}</span>
    </div>
    <template v-if="node.first">
      <span class="muted">{{ t('runtime.first') }} · {{ probeText(node.first) }}</span>
      <span>{{ t('runtime.history') }}</span>
      <div class="probe-history">
        <StatusText
          v-for="probe in [...node.history].reverse()"
          :key="probe.at"
          :status="probe.code === 'ok' ? 'success' : 'danger'"
          :text="probeText(probe)"
        />
      </div>
    </template>
    <span
      v-else-if="node.role !== 'disabled'"
      class="muted"
      >{{ t('runtime.pending') }}</span
    >
  </section>
</template>

<style scoped>
.runtime-node,
.probe-history {
  display: grid;
  gap: 8px;
  overflow-wrap: anywhere;
  font-variant-numeric: tabular-nums;
}
.runtime-node {
  margin-block-start: 16px;
}
.probe-history {
  max-block-size: 8rem;
  overflow: auto;
}
</style>
