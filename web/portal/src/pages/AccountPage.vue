<script setup lang="ts">
import { ref } from 'vue'
import { Button, InputPassword } from '@arco-design/web-vue'
import Modal from '../../../shared/src/Modal.vue'
import PageView from '../../../shared/src/PageView.vue'
import { request } from '../../../shared/src/api'
import { useAction } from '../../../shared/src/pageData'
import type { PageHeading } from '../../../shared/src/pageData'

defineProps<{ heading: PageHeading; email: string }>()
const current = ref('')
const password = ref('')
const confirmation = ref('')
const signOut = ref(false)
const { busy, error, run } = useAction()

function changePassword() {
  if (!current.value) { error.value = 'Enter your current password.'; return }
  if (password.value !== confirmation.value) {
    error.value = 'New passwords do not match.'
    return
  }
  if ([...password.value].length < 15 || new TextEncoder().encode(password.value).length > 1024) {
    error.value = 'Use at least 15 characters and at most 1024 UTF-8 bytes.'
    return
  }
  return run(async () => {
    await request('/auth/account', 'PATCH', { current_password: current.value, new_password: password.value })
    current.value = ''
    password.value = ''
    confirmation.value = ''
    location.assign('/auth/login')
  })
}

function logoutAll() {
  return run(async () => {
    await request('/auth/logout-all', 'POST')
    location.assign('/auth/login')
  })
}
</script>

<template>
  <PageView :title="heading.title" :description="heading.description">
    <section class="panel padded">
      <h2>Sign-in email</h2>
      <p>{{ email }}</p>
    </section>
    <section class="panel padded">
      <h2>Change password</h2>
      <p>Changing your password signs you out on every device.</p>
      <form class="dialog-form password-form" @submit.prevent="changePassword">
        <label>Current password<InputPassword v-model="current" :input-attrs="{ 'aria-label': 'Current password', autocomplete: 'current-password', required: true }" /></label>
        <label>New password<InputPassword v-model="password" :input-attrs="{ 'aria-label': 'New password', autocomplete: 'new-password', required: true }" /></label>
        <label>Confirm new password<InputPassword v-model="confirmation" :input-attrs="{ 'aria-label': 'Confirm new password', autocomplete: 'new-password', required: true }" /></label>
        <p v-if="error && !signOut" class="error-notice" role="alert">{{ error }}</p>
        <div><Button type="primary" html-type="submit" :disabled="signOut" :loading="busy && !signOut">Change password</Button></div>
      </form>
    </section>
    <section class="panel padded">
      <h2>Portal sessions</h2>
      <div class="action-row logout-action">
        <Button status="danger" :disabled="busy" @click="error = ''; signOut = true">Sign out on all devices</Button>
      </div>
    </section>
    <template #dialogs>
      <Modal v-if="signOut" title="Sign out on all devices" submit="Confirm sign-out" :busy="busy" :error="error" @close="signOut = false; error = ''" @submit="logoutAll">
        <p>End all of your current portal sessions.</p>
      </Modal>
    </template>
  </PageView>
</template>

<style scoped>
.password-form {
  margin-top: 16px;
  max-width: 460px;
}
.logout-action {
  margin-top: 12px;
}
</style>
