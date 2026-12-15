<script setup lang="ts">
import { computed } from 'vue'
import type { UpstreamConfig } from './consoleAPI'

const props = defineProps<{ draft: UpstreamConfig; editing: boolean }>()
const networks = defineModel<string>('networks', { required: true })
const tlsLabel = computed(() =>
  props.draft.scheme === 'https' ? 'Required. The gateway verifies the hostname and certificate chain.' : 'HTTP uses no TLS. Availability depends on the deployment policy.',
)
</script>

<template>
  <div class="form-grid">
    <label>Upstream name<input v-model.trim="draft.name" required maxlength="120" /></label>
    <label>
      JWT audience
      <input v-model.trim="draft.identifier" :readonly="editing" required maxlength="63" pattern="[a-z][a-z0-9\-]{0,62}" placeholder="service-name" />
      <small>The upstream uses this permanent identifier to verify the token audience.</small>
    </label>
    <label class="full">Description<textarea v-model.trim="draft.description" maxlength="4000" rows="2" /></label>
  </div>
  <fieldset class="form-grid">
    <legend>Connection</legend>
    <label>
      Protocol
      <select v-model="draft.scheme" aria-label="Protocol">
        <option value="https">HTTPS</option>
        <option value="http">HTTP</option>
      </select>
    </label>
    <label>Port<input v-model.number="draft.port" type="number" min="1" max="65535" required /></label>
    <label class="full">
      Host
      <input v-model.trim="draft.host" placeholder="service.internal" required maxlength="253" />
    </label>
    <label class="full">
      Allowed CIDRs
      <textarea v-model="networks" rows="2" placeholder="10.40.20.0/24" required />
      <small>Enter up to 32 networks within the deployment policy, separated by commas or line breaks.</small>
    </label>
    <label>
      Timeout (ms)
      <input v-model.number="draft.timeout_ms" type="number" min="100" max="10000" required />
    </label>
    <label>Health check path<input v-model.trim="draft.health_path" placeholder="/healthz" required /></label>
    <p class="muted full"><strong>TLS verification</strong> {{ tlsLabel }}</p>
  </fieldset>
  <fieldset class="form-grid">
    <legend>Circuit breaker</legend>
    <label>
      Consecutive failures
      <input v-model.number="draft.breaker_failures" type="number" min="1" max="100" required />
    </label>
    <label>
      Cooldown (ms)
      <input v-model.number="draft.breaker_cooldown_ms" type="number" min="1000" max="300000" required />
    </label>
  </fieldset>
</template>
