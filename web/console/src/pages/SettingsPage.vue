<script setup lang="ts">
import { ref, watch } from 'vue'
import { Button } from '@arco-design/web-vue'
import { message, request } from '../../../shared/src/api'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; accountEmail: string; refreshPlatform: () => Promise<void> }>()
import { admin } from '../consoleAPI'
import type { GatewayStatus, SettingsData } from '../consoleAPI'

const { data, busy, error, refresh } = usePageData(() => admin.get<SettingsData>('settings'), null)
const gateway = usePageData(() => admin.get<GatewayStatus>('gateway-status'), null)
const setting = ref<SettingsData | null>(null)
watch(data, (value) => { setting.value = value ? { ...value } : null }, { immediate: true })
const { busy: saving, error: actionError, run } = useAction()

type SettingField = {
  key: Exclude<keyof SettingsData, 'title' | 'support_email'>
  label: string
  min: number
  max: number
}
const sections: { title: string; detail: string; fields: SettingField[] }[] = [
  {
    title: 'Credential lifetimes',
    detail: 'Changes apply to newly issued browser sessions and application access tokens.',
    fields: [
      { key: 'session_minutes', label: 'Browser session lifetime (minutes)', min: 15, max: 1440 },
      { key: 'token_seconds', label: 'Application token lifetime (seconds)', min: 60, max: 900 },
    ],
  },
  {
    title: 'API and upstream defaults',
    detail: 'These values apply to published APIs and upstreams whose corresponding overrides are blank.',
    fields: [
      { key: 'default_timeout_ms', label: 'Default request timeout (ms)', min: 100, max: 10000 },
      { key: 'default_rate_per_minute', label: 'Default rate limit per application (requests/min)', min: 1, max: 60000 },
      { key: 'default_breaker_failures', label: 'Default circuit breaker failures', min: 1, max: 100 },
      { key: 'default_breaker_cooldown_ms', label: 'Default circuit breaker cooldown (ms)', min: 1000, max: 300000 },
    ],
  },
  {
    title: 'Log retention',
    detail: 'Scheduled cleanup removes records older than these limits.',
    fields: [
      { key: 'call_retention_days', label: 'Request log retention (days)', min: 1, max: 365 },
      { key: 'audit_retention_days', label: 'Audit log retention (days)', min: 1, max: 365 },
    ],
  },
]

function saveSettings() {
  if (!setting.value) return
  const changes = { ...setting.value }
  return run(async () => {
    data.value = await admin.send<SettingsData>('settings', 'PATCH', changes)
    await Promise.all([props.refreshPlatform(), gateway.refresh()])
  }, 'Settings saved')
}

function reload() {
  return Promise.all([refresh(), gateway.refresh()])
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
    :reload="reload"
  >
    <section class="panel padded">
      <form v-if="setting" class="dialog-form" @submit.prevent="saveSettings">
        <fieldset class="form-grid">
          <legend>Platform details</legend>
          <label>Platform name<input v-model.trim="setting.title" required maxlength="120" /></label>
          <label>Support email<input v-model.trim="setting.support_email" type="email" maxlength="254" /></label>
        </fieldset>
        <fieldset v-for="section in sections" :key="section.title" class="form-grid">
          <legend>{{ section.title }}</legend>
          <p class="muted full">{{ section.detail }}</p>
          <label v-for="field in section.fields" :key="field.key">
            {{ field.label }}
            <input v-model.number="setting[field.key]" type="number" :min="field.min" :max="field.max" required />
          </label>
        </fieldset>
        <div><Button type="primary" html-type="submit" :loading="saving">Save settings</Button></div>
      </form>
    </section>
    <section class="panel padded account-panel" aria-labelledby="gateway-heading">
      <h2 id="gateway-heading">Gateway status</h2>
      <p v-if="gateway.error.value" role="status">{{ gateway.error.value }}</p>
      <p v-else-if="gateway.busy.value && !gateway.data.value" role="status">Checking gateway…</p>
      <template v-else-if="gateway.data.value">
        <p>Gateway instance <code>{{ gateway.data.value.instance_id }}</code></p>
        <p v-if="gateway.data.value.release_id">
          Loaded release #{{ gateway.data.value.release_id }} · Generation {{ gateway.data.value.generation }}
        </p>
        <p v-else>No published release loaded.</p>
        <p v-if="gateway.data.value.error" role="alert">{{ gateway.data.value.error }}</p>
      </template>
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
