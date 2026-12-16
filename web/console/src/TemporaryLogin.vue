<script setup lang="ts">
import { t } from '../../shared/src/locale'
import { timestamp } from '../../shared/src/api'
import Modal from '../../shared/src/Modal.vue'
import type { TemporaryLogin } from './consoleAPI'

defineProps<{ login: TemporaryLogin }>()
const emit = defineEmits<{ close: [] }>()
</script>

<template>
  <Modal :title="t('temporaryLogin.temporaryDeveloperCredentials')" :busy="false" @close="emit('close')">
    <div class="secret-values">
      <p>{{ t('temporaryLogin.shareTheseSignInDetailsSecurelyTheTemporary') }}</p>
      <label>{{ t('common.signInEmail') }}<code class="code-block">{{ login.email }}</code></label>
      <label>{{ t('developerDetails.temporaryPassword') }}<code class="code-block">{{ login.initial_password }}</code></label>
      <p>{{ t('temporaryLogin.expires') }} {{ timestamp(login.expires_at) }}</p>
    </div>
  </Modal>
</template>
