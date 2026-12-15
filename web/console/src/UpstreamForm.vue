<script setup lang="ts">
import { Input, Textarea, Collapse, CollapseItem } from '@arco-design/web-vue'
import OptionalNumber from '../../shared/src/OptionalNumber.vue'
import type { UpstreamInput } from './consoleAPI'

defineProps<{ draft: UpstreamInput; editing?: boolean }>()
const networks = defineModel<string>('networks', { required: true })
</script>

<template>
  <div class="form-grid">
    <label class="full">Upstream name<Input v-model.trim="draft.name" :input-attrs="{ required: true }" :max-length="120" /></label>
    <label class="full">Upstream identifier
      <Input v-model.trim="draft.identifier" :readonly="editing" :max-length="63" :input-attrs="{ pattern: '[a-z](?:[a-z0-9]|-)*' }" placeholder="orders-service" />
      <small>Use the same identifier in each deployment to transfer API bundles. It also identifies the JWT audience.</small>
    </label>
    <div class="full">
      <label>
        Service address
        <Input v-model.trim="draft.address" :input-attrs="{ type: 'url', required: true, maxlength: 2048, 'aria-label': 'Service address', 'aria-describedby': 'upstream-address-help' }" placeholder="https://service.example.com" />
      </label>
      <small id="upstream-address-help" class="muted">Use HTTP or HTTPS with an optional port. Set API paths when defining routes.</small>
    </div>
    <label class="full">Description <span class="muted">(optional)</span><Textarea v-model.trim="draft.description" :max-length="4000" :textarea-attrs="{ 'aria-label': 'Description' }" :auto-size="{ minRows: 2 }" /></label>
  </div>
  <Collapse class="advanced-settings"><CollapseItem header="Advanced settings" key="advanced">
    <div class="form-grid">
      <label class="full">
        Allowed CIDRs
        <Textarea v-model="networks" :textarea-attrs="{ 'aria-label': 'Allowed CIDRs' }" :auto-size="{ minRows: 2 }" placeholder="10.40.20.0/24" />
        <small>Leave blank to allow any eligible network. To narrow access, enter up to 32 CIDRs.</small>
      </label>
      <label>Request timeout (ms)<OptionalNumber v-model="draft.timeout_ms" :min="100" :max="10000" /></label>
      <label>
        Health check path
        <Input v-model.trim="draft.health_path" :input-attrs="{ 'aria-label': 'Health check path' }" placeholder="/" />
        <small>Leave blank to test the service address.</small>
      </label>
      <label>Circuit breaker failures<OptionalNumber v-model="draft.breaker_failures" :min="1" :max="100" /></label>
      <label>Circuit breaker cooldown (ms)<OptionalNumber v-model="draft.breaker_cooldown_ms" :min="1000" :max="300000" /></label>
    </div>
  </CollapseItem></Collapse>
</template>
