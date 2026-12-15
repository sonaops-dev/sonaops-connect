<script setup lang="ts">
import { ArrowDown, ArrowRight, Blocks, Braces, Cable, KeyRound, ShieldCheck } from '@lucide/vue'
import { Button } from '@arco-design/web-vue'
import { computed, ref } from 'vue'
import { message, request } from './api'

const props = defineProps<{ mode: 'console' | 'portal'; error: string }>()
const inPortal = computed(() => props.mode === 'portal')
const inviteParams = new URLSearchParams(location.hash.slice(1))
const showInvite = ref(inPortal.value && inviteParams.has('invite'))
const token = ref(showInvite.value ? inviteParams.get('invite') || '' : '')
if (token.value) history.replaceState(null, '', location.pathname)
const password = ref('')
const busy = ref(false)
const error = ref('')
function closeForm() {
  showInvite.value = false
  token.value = ''
  password.value = ''
  error.value = ''
}
async function register() {
  busy.value = true
  error.value = ''
  try {
    await request('/auth/invite', 'POST', { token: token.value, password: password.value })
    token.value = ''
    password.value = ''
    location.assign('/auth/login')
  } catch (err) {
    error.value = message(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="landing">
    <header class="landing-nav">
      <div class="landing-brand">
        <span class="logomark"><Blocks :size="20" /></span
        ><span><strong>Sonaops</strong><small>OPEN API</small></span
        ><span class="role-label">{{ inPortal ? 'Developer Portal' : 'Admin Console' }}</span>
      </div>
      <a class="login-link" href="/auth/login">Sign in <ArrowRight :size="16" /></a>
    </header>
    <main class="landing-main">
      <div class="landing-copy">
        <p class="landing-label"><span></span>{{ inPortal ? 'Developer workspace' : 'Platform operations' }}</p>
        <h1>{{ inPortal ? 'Make your first API request' : 'Manage your API platform' }}</h1>
        <p class="landing-description">
          {{
            inPortal
              ? 'Browse API documentation, create an application, and request access to test your first call.'
              : 'Manage APIs, upstreams, and application permissions. Publish configuration changes and roll them back as needed.'
          }}
        </p>
        <p v-if="error || props.error" role="alert" class="error-notice">{{ error || props.error }}</p>
        <form v-if="showInvite" class="access-form" @submit.prevent="register">
          <h2>Accept invitation</h2>
          <label
            >Invitation token<input v-model="token" type="password" autocomplete="off" required
          /></label>
          <label
            >Password<input
              v-model="password"
              type="password"
              autocomplete="new-password"
              required
              minlength="14"
              maxlength="72"
          /></label>
          <div class="action-row">
            <Button type="primary" html-type="submit" :loading="busy">Activate account</Button
            ><Button
              type="text"
              @click="closeForm"
              >Back</Button
            >
          </div>
        </form>
        <div v-else class="landing-actions">
          <a class="primary-link" href="/auth/login"
            >{{ inPortal ? 'Sign in to Developer Portal' : 'Sign in to Admin Console' }} <ArrowRight :size="17"
          /></a>
          <button
            v-if="inPortal"
            class="link-button"
            @click="showInvite = true"
          >
            I have an invitation
          </button>
        </div>
      </div>
      <div class="landing-flow" aria-label="API onboarding workflow">
        <div class="flow-top"><span>How it works</span><Cable :size="17" /></div>
        <div class="flow-step">
          <span><Braces :size="20" /></span>
          <div>
            <strong>{{ inPortal ? 'Create application' : 'Configure APIs' }}</strong
            ><small>{{ inPortal ? 'Get an AppKey and AppSecret' : 'Register upstreams and define requests and responses' }}</small>
          </div>
        </div>
        <ArrowDown class="flow-arrow" :size="16" />
        <div class="flow-step">
          <span><KeyRound :size="20" /></span>
          <div>
            <strong>{{ inPortal ? 'Request access' : 'Publish a release' }}</strong
            ><small>{{ inPortal ? 'Choose the APIs you need and submit a request' : 'The gateway loads your published configuration' }}</small>
          </div>
        </div>
        <ArrowDown class="flow-arrow" :size="16" />
        <div class="flow-step">
          <span><ShieldCheck :size="20" /></span>
          <div>
            <strong>{{ inPortal ? 'Make an API call' : 'Grant application access' }}</strong
            ><small>{{ inPortal ? 'Test requests with a short-lived token' : 'Approve access requests or grant access directly' }}</small>
          </div>
        </div>
      </div>
    </main>
    <footer class="landing-footer">Sonaops Open API</footer>
  </div>
</template>
