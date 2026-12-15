<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { RefreshCw } from '@lucide/vue'

defineProps<{ title: string; description: string; busy?: boolean; error?: string; reload?: () => void }>()
</script>

<template>
  <div class="page-title">
    <div>
      <h1>{{ title }}</h1>
      <p>{{ description }}</p>
    </div>
    <div v-if="reload || $slots.actions" class="action-row">
      <Button v-if="reload" aria-label="刷新" :loading="busy" @click="reload"
        ><RefreshCw :size="14"
      /></Button>
      <slot name="actions" />
    </div>
  </div>
  <p v-if="error" class="error-notice" role="alert">
    {{ error }} <a v-if="error.includes('会话已过期')" href="/auth/login">登录</a>
  </p>
  <div v-if="busy" class="loading" role="status">正在加载…</div>
  <slot v-else />
  <slot name="dialogs" />
</template>
