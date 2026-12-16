<script setup lang="ts">
import { uiMessage } from './api'
import { t } from './locale'
import { Alert, Button, Spin } from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
defineProps<{ title: string; description: string; busy?: boolean; error?: string; reload?: () => void }>()
</script>

<template>
  <div class="page-title">
    <div><h1>{{ title }}</h1><p>{{ description }}</p></div>
    <div v-if="reload || $slots.actions" class="action-row">
      <Button v-if="reload" :aria-label="t('pageView.refresh')" :loading="busy" @click="reload"><IconRefresh /></Button>
      <slot name="actions" />
    </div>
  </div>
  <Alert v-if="error" type="error" class="page-alert" role="alert">
    {{ uiMessage(error) }} <a v-if="error === 'common.sessionExpired'" href="/auth/login">{{ t('pageView.signIn') }}</a>
  </Alert>
  <div v-if="busy" class="loading" role="status"><Spin /> <span>{{ t('common.loading') }}</span></div>
  <slot v-else />
  <slot name="dialogs" />
</template>
