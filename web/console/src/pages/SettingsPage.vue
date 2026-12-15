<script setup lang="ts">
import { ref, watch } from 'vue'
import { Alert, Button, Card, Form, FormItem, Input, InputPassword, Menu, MenuItem, Tag } from '@arco-design/web-vue'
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

const selectedSection = ref('platform')
function goToSection(id: string) {
  selectedSection.value = id
  document.getElementById('settings-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

type SettingField = {
  key: Exclude<keyof SettingsData, 'title' | 'support_email'>
  label: string
  min: number
  max: number
}
const sections: { id: string; title: string; detail: string; fields: SettingField[] }[] = [
  {
    id: 'credentials',
    title: 'Credential lifetimes',
    detail: 'Changes apply to newly issued browser sessions and application access tokens.',
    fields: [
      { key: 'session_minutes', label: 'Browser session lifetime (minutes)', min: 15, max: 1440 },
      { key: 'token_seconds', label: 'Application token lifetime (seconds)', min: 60, max: 900 },
    ],
  },
  {
    id: 'defaults',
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
    id: 'retention',
    title: 'Log retention',
    detail: 'Scheduled cleanup removes records older than these limits.',
    fields: [
      { key: 'call_retention_days', label: 'Request log retention (days)', min: 1, max: 365 },
      { key: 'audit_retention_days', label: 'Audit log retention (days)', min: 1, max: 365 },
    ],
  },
]

function setNumericSetting(key: SettingField['key'], value: string) {
  if (setting.value) setting.value[key] = value === '' ? Number.NaN : Number(value)
}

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
    <div class="settings-shell">
      <aside class="settings-navigation" aria-label="Settings sections">
        <Menu :selected-keys="[selectedSection]" @menu-item-click="(key: string) => goToSection(key)">
          <MenuItem key="platform"><a href="#settings-platform" @click.prevent.stop="goToSection('platform')">Platform details</a></MenuItem>
          <MenuItem v-for="section in sections" :key="section.id"><a :href="'#settings-' + section.id" @click.prevent.stop="goToSection(section.id)">{{ section.title }}</a></MenuItem>
          <MenuItem key="gateway"><a href="#settings-gateway" @click.prevent.stop="goToSection('gateway')">Gateway status</a></MenuItem>
          <MenuItem key="account"><a href="#settings-account" @click.prevent.stop="goToSection('account')">Administrator account</a></MenuItem>
        </Menu>
      </aside>
      <div class="settings-content">
    <template v-if="setting">
      <Form :model="setting" layout="vertical" class="settings-layout" @submit="({ errors }) => { if (!errors) saveSettings() }">
        <Card id="settings-platform" title="Platform details">
          <div class="form-grid">
            <FormItem field="title" label="Platform name" required :rules="[{ required: true, message: 'Platform name is required' }]">
              <Input v-model.trim="setting.title" :input-attrs="{ 'aria-label': 'Platform name' }" :max-length="120" required />
            </FormItem>
            <FormItem field="support_email" label="Support email" :rules="[{ type: 'email', message: 'Enter a valid email address' }]">
              <Input v-model.trim="setting.support_email" :input-attrs="{ type: 'email', 'aria-label': 'Support email' }" :max-length="254" />
            </FormItem>
          </div>
        </Card>
        <Card v-for="section in sections" :id="'settings-' + section.id" :key="section.id" :title="section.title">
          <p class="section-description">{{ section.detail }}</p>
          <div class="form-grid">
            <FormItem v-for="field in section.fields" :key="field.key" :field="field.key" :label="field.label" required
              :rules="[{ required: true, type: 'number', min: field.min, max: field.max, message: `Enter a value from ${field.min} to ${field.max}` }]">
              <Input :model-value="Number.isNaN(setting[field.key]) ? '' : String(setting[field.key])" :input-attrs="{ type: 'number', 'aria-label': field.label, min: field.min, max: field.max, step: 1, required: true }" @update:model-value="value => setNumericSetting(field.key, value)" />
            </FormItem>
          </div>
        </Card>
        <div><Button type="primary" html-type="submit" :loading="saving">Save settings</Button></div>
      </Form>
    </template>
    <Card id="settings-gateway" title="Gateway status" class="account-panel">
      <Alert v-if="gateway.error.value" type="error">{{ gateway.error.value }}</Alert>
      <p v-else-if="gateway.busy.value && !gateway.data.value" role="status">Checking gateway…</p>
      <template v-else-if="gateway.data.value">
        <p>Gateway instance <code>{{ gateway.data.value.instance_id }}</code></p>
        <p v-if="gateway.data.value.release_id">
          <Tag color="green">Loaded</Tag> Release #{{ gateway.data.value.release_id }} · Generation {{ gateway.data.value.generation }}
        </p>
        <p v-else><Tag>No published release loaded</Tag></p>
        <Alert v-if="gateway.data.value.error" type="error" role="alert">{{ gateway.data.value.error }}</Alert>
      </template>
    </Card>
    <Card id="settings-account" title="Administrator account" class="account-panel">
      <p class="section-description">Sign in again after changing your email or password.</p>
      <Form :model="{ email, currentPassword, newPassword, confirmPassword }" layout="vertical" class="settings-form"
        @submit="({ errors }) => { if (!errors) saveAccount() }">
        <FormItem field="email" label="Sign-in email" required :rules="[{ required: true, type: 'email', message: 'Enter a valid email address' }]">
          <Input v-model="email" :input-attrs="{ type: 'email', 'aria-label': 'Sign-in email', autocomplete: 'username' }" :max-length="254" required />
        </FormItem>
        <FormItem field="currentPassword" label="Current password" required :rules="[{ required: true, message: 'Enter your current password' }]">
          <InputPassword v-model="currentPassword" :input-attrs="{ 'aria-label': 'Current password', autocomplete: 'current-password' }" required />
        </FormItem>
        <FormItem field="newPassword" label="New password (optional)">
          <InputPassword v-model="newPassword" :input-attrs="{ 'aria-label': 'New password (optional)', autocomplete: 'new-password' }" />
        </FormItem>
        <FormItem v-if="newPassword" field="confirmPassword" label="Confirm new password" required :rules="[{ required: true, message: 'Confirm your new password' }]">
          <InputPassword v-model="confirmPassword" :input-attrs="{ 'aria-label': 'Confirm new password', autocomplete: 'new-password' }" required />
        </FormItem>
        <Alert v-if="accountError" type="error" role="alert" class="account-error">{{ accountError }}</Alert>
        <Button type="primary" html-type="submit" :loading="savingAccount">Save account</Button>
      </Form>
    </Card>
      </div>
    </div>
  </PageView>
</template>
<style scoped>
.settings-shell { display: grid; grid-template-columns: 210px minmax(0, 1fr); gap: 16px; align-items: start; }
.settings-navigation { position: sticky; top: 16px; background: var(--color-bg-2); border: 1px solid var(--color-border-2); }
.settings-navigation .arco-menu { width: 100%; }
.settings-navigation a { color: inherit; }
.settings-content { min-width: 0; }
@media (max-width: 700px) {
  .settings-shell { grid-template-columns: minmax(0, 1fr); }
  .settings-navigation { position: static; }
}
.settings-layout { display: grid; gap: 16px; }
.section-description { color: var(--color-text-3); margin: 0 0 16px; }
.account-error { margin-bottom: 16px; }
.settings-form {
  max-width: 480px;
}
.account-panel {
  margin-top: 16px;
}
</style>
