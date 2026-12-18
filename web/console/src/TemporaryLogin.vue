<script setup lang="ts">
import { confirmDiscard } from '../../shared/src/decision'
import { t } from '../../shared/src/locale'
import { timestamp } from '../../shared/src/api'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import Modal from '../../shared/src/Modal.vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import type { TemporaryLogin } from './consoleAPI'

defineProps<{ login: TemporaryLogin; title?: string }>()
const emit = defineEmits<{ close: [] }>()
const confirmClose = ref(false)
async function canLeave() {
  return await confirmDiscard(t('temporarySafety.leaveWarning'), true)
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
    allow-when-restricted
    :title="title || t('temporaryLogin.temporaryDeveloperCredentials')"
    :busy="false"
    @close="confirmClose = true"
  >
    <div class="secret-values">
      <p>{{ t('temporaryLogin.shareTheseSignInDetailsSecurelyTheTemporary') }}</p>
      <div>
        <span>{{ t('common.signInEmail') }}</span>
        <code class="code-block">{{ login.email }}</code>
        <CopyButton
          :value="login.email"
          :name="t('common.signInEmail')"
        />
      </div>
      <div>
        <span>{{ t('developerDetails.temporaryPassword') }}</span>
        <code class="code-block">{{ login.initial_password }}</code>
        <CopyButton
          :value="login.initial_password"
          :name="t('developerDetails.temporaryPassword')"
        />
      </div>
      <p>{{ t('temporaryLogin.expires') }} {{ timestamp(login.expires_at) }}</p>
    </div>
  </Modal>
  <Modal
    v-if="confirmClose"
    allow-when-restricted
    :title="t('temporarySafety.title')"
    :submit="t('temporarySafety.confirm')"
    :busy="false"
    @close="confirmClose = false"
    @submit="emit('close')"
  >
    <p>{{ t('temporarySafety.leaveWarning') }}</p>
  </Modal>
</template>
