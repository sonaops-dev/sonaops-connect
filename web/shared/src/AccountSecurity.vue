<script setup lang="ts">
import { t } from './locale'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Alert, Button, Input } from '@arco-design/web-vue'
import SecretInput from './SecretInput.vue'
import Modal from './Modal.vue'
import { APIError, request } from './api'
import { useAction } from './pageData'

const props = defineProps<{
  email: string
  canEditEmail?: boolean
  disabled?: boolean
  beforeSubmit?: () => Promise<boolean>
}>()
const action = ref<'email' | 'password' | 'sessions'>()
const email = ref('')
const currentPassword = ref('')
const newPassword = ref('')
const minimum = 8
const { busy, error, run } = useAction()
const unknownOutcome = ref(false)
let redirecting = false
function canLeave() {
  return !busy.value
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (busy.value && !redirecting) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))

function open(next: NonNullable<typeof action.value>) {
  email.value = props.email
  currentPassword.value = ''
  newPassword.value = ''
  error.value = ''
  unknownOutcome.value = false
  action.value = next
}

function close() {
  if (busy.value) return
  action.value = undefined
  currentPassword.value = ''
  newPassword.value = ''
  error.value = ''
  unknownOutcome.value = false
}

async function save() {
  if (busy.value || unknownOutcome.value) return
  if (action.value === 'password') {
    if ([...newPassword.value].length < minimum) {
      error.value = t('accountSecurity.passwordMinimum', { minimum })
      return
    }
    if (new TextEncoder().encode(newPassword.value).length > 1024) {
      error.value = t('accountSecurity.thisPasswordIsTooLongTryAShorter')
      return
    }
  }
  if (props.beforeSubmit && !(await props.beforeSubmit())) return
  return run(async () => {
    try {
      if (action.value === 'sessions') await request('/auth/logout-all', 'POST')
      else
        await request('/auth/account', 'PATCH', {
          current_password: currentPassword.value,
          ...(action.value === 'email'
            ? { email: email.value }
            : { new_password: newPassword.value }),
        })
    } catch (err) {
      if (!(err instanceof APIError) || err.status >= 500) unknownOutcome.value = true
      throw err
    }
    currentPassword.value = ''
    newPassword.value = ''
    redirecting = true
    try {
      location.replace(action.value === 'sessions' ? '/auth/login' : '/auth/login?updated=1')
    } catch (err) {
      redirecting = false
      throw err
    }
  })
}
</script>

<template>
  <div class="security-rows">
    <section class="security-row">
      <div>
        <h3>{{ t('common.signInEmail') }}</h3>
        <p>{{ props.email }}</p>
      </div>
      <Button
        v-if="canEditEmail"
        :disabled="disabled"
        @click="open('email')"
        >{{ t('developerDetails.changeEmail') }}</Button
      >
    </section>
    <section class="security-row">
      <div>
        <h3>{{ t('accountSecurity.password') }}</h3>
        <p>{{ t('accountSecurity.changingYourPasswordSignsYouOutOnEvery') }}</p>
      </div>
      <Button
        :disabled="disabled"
        @click="open('password')"
        >{{ t('accountSecurity.changePassword') }}</Button
      >
    </section>
    <section class="security-row">
      <div>
        <h3>{{ t('accountSecurity.sessions') }}</h3>
        <p>{{ t('accountSecurity.endAllActiveSessionsForThisAccount') }}</p>
      </div>
      <Button
        :disabled="disabled"
        @click="open('sessions')"
        >{{ t('accountSecurity.signOutOnAllDevices') }}</Button
      >
    </section>
  </div>
  <Modal
    v-if="action === 'email' || action === 'password'"
    :title="
      action === 'email'
        ? t('developerDetails.changeSignInEmail')
        : t('accountSecurity.changePassword')
    "
    :submit="
      unknownOutcome
        ? undefined
        : action === 'email'
          ? t('developerDetails.saveEmail')
          : t('accountSecurity.savePassword')
    "
    :busy="busy"
    :error="error"
    @close="close"
    @submit="save"
  >
    <p>{{ t('accountSecurity.youLlBeSignedOutOnAllDevices') }}</p>
    <input
      type="hidden"
      autocomplete="username"
      :value="props.email"
    />
    <label v-if="action === 'email'"
      >{{ t('accountSecurity.newSignInEmail') }}
      <Input
        v-model.trim="email"
        :disabled="busy || unknownOutcome"
        placeholder="developer@example.com"
        :input-attrs="{
          type: 'email',
          'aria-label': t('accountSecurity.newSignInEmail'),
          autocomplete: 'email',
          required: true,
        }"
        :max-length="254"
      />
    </label>
    <div>
      <span>{{ t('accountSecurity.currentPassword') }}</span>
      <SecretInput
        v-model="currentPassword"
        :disabled="busy || unknownOutcome"
        :name="t('accountSecurity.currentPassword')"
        :input-attrs="{
          'aria-label': t('accountSecurity.currentPassword'),
          autocomplete: 'current-password',
          required: true,
        }"
      />
    </div>
    <div v-if="action === 'password'">
      <span>{{ t('accountSecurity.newPassword') }}</span>
      <SecretInput
        v-model="newPassword"
        :disabled="busy || unknownOutcome"
        :name="t('accountSecurity.newPassword')"
        :input-attrs="{
          'aria-label': t('accountSecurity.newPassword'),
          autocomplete: 'new-password',
          'aria-describedby': 'account-password-hint',
          required: true,
        }"
      />
      <span
        id="account-password-hint"
        class="security-hint"
        >{{ t('accountSecurity.passwordHint', { minimum }) }}</span
      >
    </div>
    <Alert
      v-if="unknownOutcome"
      type="warning"
      role="alert"
    >
      {{ t(action === 'email' ? 'accountRecovery.email' : 'accountRecovery.password') }}
      <a href="/auth/login">{{ t('accountRecovery.login') }}</a>
    </Alert>
  </Modal>
  <Modal
    v-else-if="action === 'sessions'"
    :title="t('accountSecurity.signOutOnAllDevices')"
    :submit="unknownOutcome ? undefined : t('accountSecurity.confirmSignOut')"
    :busy="busy"
    :error="error"
    @close="close"
    @submit="save"
  >
    <p>{{ t('accountSecurity.thisEndsYourSessionsOnAllDevicesIncluding') }}</p>
    <Alert
      v-if="unknownOutcome"
      type="warning"
      role="alert"
    >
      {{ t('accountRecovery.sessions') }}
      <a href="/auth/login">{{ t('accountRecovery.login') }}</a>
    </Alert>
  </Modal>
</template>

<style scoped>
.security-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px 24px;
  padding: 16px 0;
}
.security-row + .security-row {
  border-top: 1px solid var(--line);
}
.security-row:first-child {
  padding-top: 0;
}
.security-row:last-child {
  padding-bottom: 0;
}
.security-row h3 {
  margin: 0 0 4px;
  font-size: 14px;
}
.security-row p {
  margin: 0;
  color: var(--color-text-2);
  overflow-wrap: anywhere;
}
.security-row > div {
  min-width: 0;
}
.security-hint {
  display: block;
  color: var(--color-text-2);
  font-size: 12px;
}
</style>
