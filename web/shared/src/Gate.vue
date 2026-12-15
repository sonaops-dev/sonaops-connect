<script setup lang="ts">
import { ArrowDown, ArrowRight, Blocks, Braces, Cable, KeyRound, ShieldCheck } from '@lucide/vue'
import { computed } from 'vue'
import type { PlatformBrand } from './usePlatform'

const props = defineProps<{ mode: 'console' | 'portal'; error: string; platform: PlatformBrand }>()
const inPortal = computed(() => props.mode === 'portal')
</script>

<template>
  <div class="landing">
    <header class="landing-nav">
      <div class="landing-brand">
        <span class="logomark"><Blocks :size="20" /></span>
        <span class="brand-name"><strong>{{ platform.title }}</strong></span>
        <span class="role-label">{{ inPortal ? 'Developer Portal' : 'Admin Console' }}</span>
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
              ? 'Sign in with the account provided by your platform administrator to browse your APIs and create applications.'
              : 'Manage APIs, upstreams, and developer access to the platform.'
          }}
        </p>
        <p v-if="props.error" role="alert" class="error-notice">{{ props.error }}</p>
        <div class="landing-actions">
          <a class="primary-link" href="/auth/login"
            >{{ inPortal ? 'Sign in to Developer Portal' : 'Sign in to Admin Console' }} <ArrowRight :size="17"
          /></a>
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
            <strong>{{ inPortal ? 'Choose APIs' : 'Publish a release' }}</strong
            ><small>{{ inPortal ? 'Select APIs from the developer grants for your application' : 'The gateway loads your published configuration' }}</small>
          </div>
        </div>
        <ArrowDown class="flow-arrow" :size="16" />
        <div class="flow-step">
          <span><ShieldCheck :size="20" /></span>
          <div>
            <strong>{{ inPortal ? 'Make an API call' : 'Grant developer access' }}</strong
            ><small>{{ inPortal ? 'Test requests with a short-lived token' : 'Create developer accounts and assign their APIs' }}</small>
          </div>
        </div>
      </div>
    </main>
    <footer v-if="platform.support_email" class="landing-footer">
      <a :href="'mailto:' + platform.support_email">Contact support</a>
    </footer>
  </div>
</template>
