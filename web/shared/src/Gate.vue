<script setup lang="ts">
import LanguageSelect from './LanguageSelect.vue'
import { uiMessage } from './api'
import { t } from './locale'
import { Alert, Button } from '@arco-design/web-vue'
import type { PlatformBrand } from './usePlatform'

defineProps<{ mode: 'console' | 'portal'; error: string; platform: PlatformBrand }>()
defineEmits<{ retry: [] }>()
</script>

<template>
  <main class="gate">
    <section class="gate-fallback">
      <LanguageSelect />
      <p>{{ platform.title }}</p>
      <h1>{{ mode === 'portal' ? t('common.developerPortal') : t('common.adminConsole') }}</h1>
      <Alert v-if="error" type="error" role="alert">{{ uiMessage(error) }}</Alert>
      <Button type="primary" @click="$emit('retry')">{{ t('gate.continueToSignIn') }}</Button>
    </section>
  </main>
</template>

<style scoped>
.gate { min-height: 100svh; display: grid; place-items: center; padding: 16px; }
.gate-fallback { display: grid; gap: 12px; width: min(100%, 416px); padding: 24px; background: var(--color-bg-2); border: 1px solid var(--line); border-radius: 12px; }
</style>
