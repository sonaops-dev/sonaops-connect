<script setup lang="ts">
import { Alert, Button, Spin } from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
defineProps<{ title: string; description: string; busy?: boolean; error?: string; reload?: () => void }>()
</script>

<template>
  <div class="page-title">
    <div><h1>{{ title }}</h1><p>{{ description }}</p></div>
    <div v-if="reload || $slots.actions" class="action-row">
      <Button v-if="reload" aria-label="Refresh" :loading="busy" @click="reload"><IconRefresh /></Button>
      <slot name="actions" />
    </div>
  </div>
  <Alert v-if="error" type="error" class="page-alert" role="alert">
    {{ error }} <a v-if="error.includes('Session expired')" href="/auth/login">Sign in</a>
  </Alert>
  <div v-if="busy" class="loading" role="status"><Spin /> <span>Loading…</span></div>
  <slot v-else />
  <slot name="dialogs" />
</template>
