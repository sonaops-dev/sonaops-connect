<script setup lang="ts">
import { t } from '../../shared/src/locale'
import { timestamp } from '../../shared/src/api'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import Modal from '../../shared/src/Modal.vue'
import type { TemporaryLogin } from './consoleAPI'

defineProps<{ login: TemporaryLogin; title?: string }>()
const emit = defineEmits<{ close: [] }>()
const confirmClose = ref(false)
function canLeave() {
  return window.confirm(t('temporarySafety.leaveWarning'))
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  event.preventDefault()
  event.returnValue = ''
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
</script>

<template>
  <Modal
    :title="title || t('temporaryLogin.temporaryDeveloperCredentials')"
    :busy="false"
    @close="confirmClose = true"
  >
    <div class="secret-values">
      <p>{{ t('temporaryLogin.shareTheseSignInDetailsSecurelyTheTemporary') }}</p>
      <label
        >{{ t('common.signInEmail') }}<code class="code-block">{{ login.email }}</code></label
      >
      <label
        >{{ t('developerDetails.temporaryPassword')
        }}<code class="code-block">{{ login.initial_password }}</code></label
      >
      <p>{{ t('temporaryLogin.expires') }} {{ timestamp(login.expires_at) }}</p>
    </div>
  </Modal>
  <Modal
    v-if="confirmClose"
    :title="t('temporarySafety.title')"
    :submit="t('temporarySafety.confirm')"
    :busy="false"
    @close="confirmClose = false"
    @submit="emit('close')"
  >
    <p>{{ t('temporarySafety.leaveWarning') }}</p>
  </Modal>
</template>
