<script setup lang="ts">
import { ref } from 'vue'
import { Button, Input, InputPassword } from '@arco-design/web-vue'
import Modal from './Modal.vue'
import { request } from './api'
import { useAction } from './pageData'

const props = defineProps<{ email: string; canEditEmail?: boolean }>()
const action = ref<'email' | 'password' | 'sessions'>()
const email = ref('')
const currentPassword = ref('')
const newPassword = ref('')
const minimum = 8
const { busy, error, run } = useAction()

function open(next: NonNullable<typeof action.value>) {
  email.value = props.email
  currentPassword.value = ''
  newPassword.value = ''
  error.value = ''
  action.value = next
}

function save() {
  if (busy.value) return
  if (action.value === 'password') {
    if ([...newPassword.value].length < minimum) {
      error.value = `Use at least ${minimum} characters.`
      return
    }
    if (new TextEncoder().encode(newPassword.value).length > 1024) {
      error.value = 'This password is too long. Try a shorter one.'
      return
    }
  }
  return run(async () => {
    if (action.value === 'sessions') {
      await request('/auth/logout-all', 'POST')
      location.replace('/auth/login')
      return
    }
    await request('/auth/account', 'PATCH', {
      current_password: currentPassword.value,
      ...(action.value === 'email' ? { email: email.value } : { new_password: newPassword.value }),
    })
    currentPassword.value = ''
    newPassword.value = ''
    location.replace('/auth/login?updated=1')
  })
}
</script>

<template>
  <div class="security-rows">
    <section class="security-row">
      <div><h3>Sign-in email</h3><p>{{ props.email }}</p></div>
      <Button v-if="canEditEmail" @click="open('email')">Change email</Button>
    </section>
    <section class="security-row">
      <div><h3>Password</h3><p>Changing your password signs you out on every device.</p></div>
      <Button @click="open('password')">Change password</Button>
    </section>
    <section class="security-row">
      <div><h3>Sessions</h3><p>End all active sessions for this account.</p></div>
      <Button @click="open('sessions')">Sign out on all devices</Button>
    </section>
  </div>
  <Modal v-if="action === 'email' || action === 'password'"
    :title="action === 'email' ? 'Change sign-in email' : 'Change password'"
    :submit="action === 'email' ? 'Save email' : 'Save password'"
    :busy="busy" :error="error" @close="action = undefined" @submit="save">
    <p>You’ll be signed out on all devices after saving.</p>
    <input type="hidden" autocomplete="username" :value="props.email">
    <label v-if="action === 'email'">New sign-in email
      <Input v-model.trim="email" :input-attrs="{ type: 'email', 'aria-label': 'New sign-in email', autocomplete: 'email', required: true }" :max-length="254" />
    </label>
    <label>Current password
      <InputPassword v-model="currentPassword" :input-attrs="{ 'aria-label': 'Current password', autocomplete: 'current-password', required: true }" />
    </label>
    <label v-if="action === 'password'">New password
      <InputPassword v-model="newPassword" :input-attrs="{ 'aria-label': 'New password', autocomplete: 'new-password', 'aria-describedby': 'account-password-hint', required: true }" />
      <span id="account-password-hint" class="security-hint">Use at least {{ minimum }} characters. Spaces are welcome.</span>
    </label>
  </Modal>
  <Modal v-else-if="action === 'sessions'" title="Sign out on all devices" submit="Confirm sign-out"
    :busy="busy" :error="error" @close="action = undefined" @submit="save">
    <p>This ends your sessions on all devices, including this one.</p>
  </Modal>
</template>

<style scoped>
.security-row { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px 24px; padding: 16px 0; }
.security-row + .security-row { border-top: 1px solid var(--line); }
.security-row:first-child { padding-top: 0; }
.security-row:last-child { padding-bottom: 0; }
.security-row h3 { margin: 0 0 4px; font-size: 14px; }
.security-row p { margin: 0; color: var(--color-text-2); overflow-wrap: anywhere; }
.security-row > div { min-width: 0; }
.security-hint { display: block; color: var(--color-text-2); font-size: 12px; }
</style>
