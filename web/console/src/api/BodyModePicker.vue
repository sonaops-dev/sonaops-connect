<script setup lang="ts">
import { computed, ref } from 'vue'
import { Alert, Select } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import type { APIRoute, BodyMode } from '../../../shared/src/api'
import Modal from '../../../shared/src/Modal.vue'
import { setRequestMode, setResponseMode } from './bodyModes'
const props = defineProps<{ route: APIRoute; direction: 'request' | 'response' }>()
const request = computed(() => props.direction === 'request')
const mode = computed(() => (request.value ? props.route.request_mode : props.route.response_mode))
const label = computed(() => t(request.value ? 'bodyMode.request' : 'bodyMode.response'))
const pending = ref<BodyMode>()
const modes = ['passthrough', 'validate', 'transform'] as const
function select(next: BodyMode) {
  if (next === mode.value) return
  const r = props.route
  const lossy = request.value
    ? (next !== 'transform' && r.call_policy?.idempotency) ||
      (next === 'passthrough' && r.public_request.body) ||
      (mode.value === 'transform' &&
        (r.bindings.length ||
          Object.keys(r.service_request).some((key) => key !== 'format') ||
          r.service_request.format !== r.public_request.format))
    : (next === 'passthrough' && r.public_response.schema) ||
      r.public_response.mapping ||
      r.outcome.success ||
      r.outcome.errors.length ||
      (next === 'transform' && r.outcome.error_statuses?.length)
  pending.value = next
  if (!lossy) confirm()
}
function confirm() {
  if (!pending.value) return
  if (request.value) setRequestMode(props.route, pending.value)
  else setResponseMode(props.route, pending.value)
  pending.value = undefined
}
</script>
<template>
  <div class="mode-picker full">
    <div class="mode-field">
      <span>{{ label }}</span>
      <Select
        :aria-label="label"
        :model-value="mode"
        :options="
          modes.map((value) => ({
            value,
            label: t(`bodyMode.${value}`),
            disabled:
              request &&
              ((value !== 'transform' && route.public_response.format !== 'json') ||
                (value === 'validate' &&
                  (route.method === 'GET' || route.service_method === 'GET'))),
          }))
        "
        @change="(value) => select(value as BodyMode)"
      />
    </div>
    <Alert
      v-if="!request && mode !== 'transform'"
      type="warning"
      >{{ t('bodyMode.public') }}</Alert
    >
    <small v-else>{{
      t(
        request
          ? mode === 'transform'
            ? 'bodyMode.mapRequest'
            : 'bodyMode.forward'
          : 'bodyMode.mapResponse',
      )
    }}</small>
    <Modal
      v-if="pending"
      :title="t('formatChange.title')"
      :busy="false"
      :submit="t('formatChange.confirm')"
      @close="pending = undefined"
      @submit="confirm"
    >
      <p>{{ t(request ? 'bodyMode.clearRequest' : 'bodyMode.clearResponse') }}</p>
    </Modal>
  </div>
</template>
<style scoped>
.mode-picker,
.mode-field {
  display: grid;
  gap: 8px;
  min-width: 0;
}
small {
  color: var(--color-text-2);
  line-height: 20px;
}
</style>
