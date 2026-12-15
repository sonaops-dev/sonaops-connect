<script setup lang="ts">
import { timestamp } from '../../shared/src/api'
import Modal from '../../shared/src/Modal.vue'
import type { TemporaryLogin } from './consoleAPI'

defineProps<{ login: TemporaryLogin }>()
const emit = defineEmits<{ close: [] }>()
</script>

<template>
  <Modal title="Temporary developer credentials" :busy="false" @close="emit('close')">
    <div class="secret-values">
      <p>Share these sign-in details securely. The temporary password is shown once and must be changed at first login.</p>
      <label>Sign-in email<code class="code-block">{{ login.email }}</code></label>
      <label>Temporary password<code class="code-block">{{ login.initial_password }}</code></label>
      <p>Expires {{ timestamp(login.expires_at) }}</p>
    </div>
  </Modal>
</template>
