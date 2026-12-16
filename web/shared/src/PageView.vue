<script setup lang="ts">
import { uiMessage } from './api'
import { t } from './locale'
import { Alert, Button, Spin } from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
defineProps<{
  title: string
  description: string
  busy?: boolean
  loadError?: string
  error?: string
  reload?: () => void
  reloadBusy?: boolean
}>()
</script>

<template>
  <div class="page-title">
    <div>
      <h1>{{ title }}</h1>
      <p>{{ description }}</p>
    </div>
    <div
      v-if="reload || ($slots.actions && !loadError)"
      class="action-row"
    >
      <Button
        v-if="reload"
        :aria-label="t('pageView.refresh')"
        :loading="reloadBusy ?? busy"
        :disabled="reloadBusy ?? busy"
        @click="reload"
        ><IconRefresh
      /></Button>
      <slot
        v-if="!loadError"
        name="actions"
      />
    </div>
  </div>
  <Alert
    v-if="loadError || error"
    type="error"
    class="page-alert"
    role="alert"
  >
    {{ uiMessage(loadError || error || '') }}
    <a
      v-if="loadError === 'common.sessionExpired' || error === 'common.sessionExpired'"
      href="/auth/login"
      >{{ t('pageView.signIn') }}</a
    >
  </Alert>
  <div
    v-if="busy"
    class="loading"
    role="status"
  >
    <Spin /> <span>{{ t('common.loading') }}</span>
  </div>
  <slot v-else-if="!loadError" />
  <slot name="dialogs" />
</template>
