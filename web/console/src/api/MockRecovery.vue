<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { timestamp } from '../../../shared/src/api'
import Modal from '../../../shared/src/Modal.vue'
import SecretInput from '../../../shared/src/SecretInput.vue'

defineProps<{ mock: { url: string; token: string; method: string; expires_at: string } }>()
const emit = defineEmits<{ close: [] }>()
function close() {
  if (window.confirm(t('review.mockLeave'))) emit('close')
}
</script>

<template>
  <Modal
    :title="t('review.mockCredential')"
    :busy="false"
    allow-when-restricted
    @close="close"
  >
    <p>{{ t('review.mockUse', { expires: timestamp(mock.expires_at) }) }}</p>
    <code>{{ mock.method }} {{ mock.url }}</code>
    <SecretInput
      :model-value="mock.token"
      :name="t('review.mockCredential')"
      readonly
      :input-attrs="{ 'aria-label': t('review.mockCredential'), autocomplete: 'off' }"
    />
  </Modal>
</template>
