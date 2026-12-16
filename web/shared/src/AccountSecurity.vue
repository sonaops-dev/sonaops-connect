<script setup lang="ts">
import { t } from './locale'
import { ref } from 'vue'
import { Button, Input } from '@arco-design/web-vue'
import SecretInput from './SecretInput.vue'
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
      error.value = t('accountSecurity.passwordMinimum', { minimum })
      return
    }
    if (new TextEncoder().encode(newPassword.value).length > 1024) {
      error.value = t('accountSecurity.thisPasswordIsTooLongTryAShorter')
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
      <div>
        <h3>{{ t('common.signInEmail') }}</h3>
        <p>{{ props.email }}</p>
      </div>
      <Button
        v-if="canEditEmail"
        @click="open('email')"
        >{{ t('developerDetails.changeEmail') }}</Button
      >
    </section>
    <section class="security-row">
      <div>
        <h3>{{ t('accountSecurity.password') }}</h3>
        <p>{{ t('accountSecurity.changingYourPasswordSignsYouOutOnEvery') }}</p>
      </div>
      <Button @click="open('password')">{{ t('accountSecurity.changePassword') }}</Button>
    </section>
    <section class="security-row">
      <div>
        <h3>{{ t('accountSecurity.sessions') }}</h3>
        <p>{{ t('accountSecurity.endAllActiveSessionsForThisAccount') }}</p>
      </div>
      <Button @click="open('sessions')">{{ t('accountSecurity.signOutOnAllDevices') }}</Button>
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
      action === 'email' ? t('developerDetails.saveEmail') : t('accountSecurity.savePassword')
    "
    :busy="busy"
    :error="error"
    @close="action = undefined"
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
  </Modal>
  <Modal
    v-else-if="action === 'sessions'"
    :title="t('accountSecurity.signOutOnAllDevices')"
    :submit="t('accountSecurity.confirmSignOut')"
    :busy="busy"
    :error="error"
    @close="action = undefined"
    @submit="save"
  >
    <p>{{ t('accountSecurity.thisEndsYourSessionsOnAllDevicesIncluding') }}</p>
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
