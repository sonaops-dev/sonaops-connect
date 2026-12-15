<script setup lang="ts">
import { ref, watch } from 'vue'
import { Button } from '@arco-design/web-vue'
import { message, request } from '../../../shared/src/api'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; accountEmail: string }>()
import { admin } from '../consoleAPI'
import type { SettingsData } from '../consoleAPI'
const { data, busy, error, refresh } = usePageData(() => admin.get<SettingsData>('settings'), {
  title: '',
  support_email: '',
  retention_days: 30,
})
const setting = ref({ ...data.value })
watch(data, (value) => {
  setting.value = { ...value }
})
const { busy: saving, error: actionError, run } = useAction()
function saveSettings() {
  return run(async () => {
    await admin.send('settings', 'PATCH', setting.value)
  }, 'Settings saved')
}

const email = ref(props.accountEmail)
const currentPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const savingAccount = ref(false)
const accountError = ref('')

async function saveAccount() {
  accountError.value = ''
  if (newPassword.value !== confirmPassword.value) {
    accountError.value = 'New passwords do not match'
    return
  }
  if (newPassword.value && ([...newPassword.value].length < 15 || new TextEncoder().encode(newPassword.value).length > 1024)) {
    accountError.value = 'Use at least 15 characters and at most 1024 UTF-8 bytes.'
    return
  }
  savingAccount.value = true
  try {
    await request('/auth/account', 'PATCH', {
      email: email.value,
      current_password: currentPassword.value,
      new_password: newPassword.value,
    })
    location.assign('/auth/login')
  } catch (error) {
    accountError.value = message(error)
    savingAccount.value = false
  }
}
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="actionError || error"
    :reload="refresh"
  >
    <section class="panel padded">
      <form class="dialog-form settings-form" @submit.prevent="saveSettings">
        <label>Platform name<input v-model="setting.title" required maxlength="120" /></label>
        <label>Support email<input v-model="setting.support_email" type="email" /></label>
        <label
          >Log retention (days)<input
            v-model.number="setting.retention_days"
            type="number"
            min="1"
            max="365"
            required
        /></label>
        <div><Button type="primary" html-type="submit" :loading="saving">Save settings</Button></div>
      </form>
    </section>
    <section class="panel padded account-panel" aria-labelledby="admin-account-heading">
      <h2 id="admin-account-heading">Administrator account</h2>
      <p>Sign in again after changing your email or password.</p>
      <form class="dialog-form settings-form" @submit.prevent="saveAccount">
        <label>Sign-in email<input v-model="email" type="email" autocomplete="username" maxlength="254" required /></label>
        <label>Current password<input v-model="currentPassword" type="password" autocomplete="current-password" required /></label>
        <label>New password (optional)<input v-model="newPassword" type="password" autocomplete="new-password" /></label>
        <label v-if="newPassword">Confirm new password<input v-model="confirmPassword" type="password" autocomplete="new-password" required /></label>
        <p v-if="accountError" class="error-notice" role="alert">{{ accountError }}</p>
        <div><Button type="primary" html-type="submit" :loading="savingAccount">Save account</Button></div>
      </form>
    </section>
  </PageView>
</template>
<style scoped>
.settings-form {
  max-width: 480px;
}
.account-panel {
  margin-top: 16px;
}
</style>
