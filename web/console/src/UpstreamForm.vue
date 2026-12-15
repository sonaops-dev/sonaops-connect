<script setup lang="ts">
import OptionalNumber from '../../shared/src/OptionalNumber.vue'
import type { UpstreamInput } from './consoleAPI'

defineProps<{ draft: UpstreamInput }>()
const networks = defineModel<string>('networks', { required: true })
</script>

<template>
  <div class="form-grid">
    <label class="full">Upstream name<input v-model.trim="draft.name" required maxlength="120" /></label>
    <div class="full">
      <label>
        Service address
        <input v-model.trim="draft.address" type="url" required maxlength="2048" placeholder="https://service.example.com" aria-describedby="upstream-address-help" />
      </label>
      <small id="upstream-address-help" class="muted">Use HTTP or HTTPS with an optional port. Set API paths when defining routes.</small>
    </div>
    <label class="full">Description <span class="muted">(optional)</span><textarea v-model.trim="draft.description" maxlength="4000" rows="2" /></label>
  </div>
  <details class="advanced-settings">
    <summary>Advanced settings</summary>
    <div class="form-grid">
      <label class="full">
        Allowed CIDRs
        <textarea v-model="networks" rows="2" placeholder="10.40.20.0/24" />
        <small>Leave blank to allow any eligible network. To narrow access, enter up to 32 CIDRs.</small>
      </label>
      <label>Request timeout (ms)<OptionalNumber v-model="draft.timeout_ms" :min="100" :max="10000" /></label>
      <label>
        Health check path
        <input v-model.trim="draft.health_path" placeholder="/" />
        <small>Leave blank to test the service address.</small>
      </label>
      <label>Circuit breaker failures<OptionalNumber v-model="draft.breaker_failures" :min="1" :max="100" /></label>
      <label>Circuit breaker cooldown (ms)<OptionalNumber v-model="draft.breaker_cooldown_ms" :min="1000" :max="300000" /></label>
    </div>
  </details>
</template>
