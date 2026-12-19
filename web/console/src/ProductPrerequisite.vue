<script setup lang="ts">
import { Alert, Button } from '@arco-design/web-vue'
import { uiMessage } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import { useConsoleAccess } from './access'
import { useProducts } from './products'

const access = useConsoleAccess()
const { status, busy, error, refresh } = useProducts()
</script>

<template>
  <Alert
    v-if="!access.can('products:read')"
    type="info"
    >{{ t('setup.productPermission') }}</Alert
  >
  <Alert
    v-else-if="status === 'ready'"
    type="info"
  >
    {{ t(access.isAdmin() ? 'setup.productRequired' : 'setup.productPermission') }}
    <template
      v-if="access.isAdmin()"
      #action
    >
      <Button href="#products">{{ t('products.title') }}</Button>
    </template>
  </Alert>
  <Alert
    v-else-if="error"
    type="error"
    role="alert"
  >
    {{ uiMessage(error) }}
    <template #action>
      <Button
        :loading="busy"
        @click="refresh"
        >{{ t('pageView.retryPage') }}</Button
      >
    </template>
  </Alert>
</template>
