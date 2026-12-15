<script setup lang="ts">
import { Button, Form, Modal as ArcoModal } from '@arco-design/web-vue'
defineProps<{ title: string; busy: boolean; error?: string; submit?: string; wide?: boolean }>()
const emit = defineEmits<{ close: []; submit: [] }>()
</script>

<template>
  <ArcoModal
    :visible="true"
    :title="title"
    :width="wide ? 'min(760px, 94vw)' : 'min(520px, 94vw)'"
    :mask-closable="false"
    :esc-to-close="!busy"
    :closable="!busy"
    :footer="false"
    @cancel="emit('close')"
  >
    <section role="dialog" aria-modal="true" :aria-label="title">
      <Form class="dialog-form" :model="{}" layout="vertical" @submit="emit('submit')">
        <slot />
        <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
        <div class="dialog-actions">
          <Button :disabled="busy" @click="emit('close')">{{ submit ? 'Cancel' : 'Close' }}</Button>
          <Button v-if="submit" type="primary" html-type="submit" :loading="busy">{{ submit }}</Button>
        </div>
      </Form>
    </section>
  </ArcoModal>
</template>
