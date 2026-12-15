<script setup lang="ts">
import { Alert, Button, Card, Steps, Step } from '@arco-design/web-vue'
import { IconApps, IconArrowRight } from '@arco-design/web-vue/es/icon'
import { computed, onMounted } from 'vue'
import type { PlatformBrand } from './usePlatform'
const props = defineProps<{ mode: 'console' | 'portal'; error: string; platform: PlatformBrand }>()
const inPortal = computed(() => props.mode === 'portal')
onMounted(() => document.body.setAttribute('arco-theme', localStorage.getItem('sonaops-theme') === 'dark' ? 'dark' : 'light'))
</script>
<template>
  <div class="gate">
    <header class="gate-header"><div class="gate-brand"><IconApps /><strong>{{ platform.title }}</strong><span>{{ inPortal ? 'Developer Portal' : 'Admin Console' }}</span></div><Button href="/auth/login" type="outline">Sign in</Button></header>
    <main class="gate-main">
      <div class="gate-copy"><p class="gate-eyebrow">{{ inPortal ? 'Developer Portal' : 'Admin Console' }}</p><h1>{{ inPortal ? 'Make your first API request' : 'Manage your API platform' }}</h1><p>{{ inPortal ? 'Sign in with the account provided by your platform administrator to browse your APIs and create applications.' : 'Manage APIs, upstreams, and developer access to the platform.' }}</p><Alert v-if="error" type="error" role="alert">{{ error }}</Alert><Button href="/auth/login" type="primary" size="large">{{ inPortal ? 'Sign in to Developer Portal' : 'Sign in to Admin Console' }} <IconArrowRight /></Button></div>
      <Card title="Getting started" class="gate-card"><Steps direction="vertical" :current="1"><Step :title="inPortal ? 'Create application' : 'Configure APIs'" :description="inPortal ? 'Get an AppKey and AppSecret' : 'Register upstreams and define requests and responses'" /><Step :title="inPortal ? 'Choose APIs' : 'Publish a release'" :description="inPortal ? 'Select APIs granted to your application' : 'The gateway loads your published configuration'" /><Step :title="inPortal ? 'Make an API call' : 'Grant developer access'" :description="inPortal ? 'Test requests with a short-lived token' : 'Create developer accounts and assign their APIs'" /></Steps></Card>
    </main>
    <footer v-if="platform.support_email" class="gate-footer"><a :href="'mailto:' + platform.support_email">Contact support</a></footer>
  </div>
</template>
