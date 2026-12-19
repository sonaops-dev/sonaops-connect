<script setup lang="ts">
import { vDialogFocus } from './dialogFocus'
import { uiMessage } from './api'
import { t } from './locale'
import { Button, Form, Modal as ArcoModal } from '@arco-design/web-vue'
import { computed, inject, ref, useId } from 'vue'
import { pageVisibilityKey } from './pageVisibility'
import PageRefreshNotice from './PageRefreshNotice.vue'
const props = withDefaults(
  defineProps<{
    title: string
    busy: boolean
    error?: string
    submit?: string
    danger?: boolean
    submitDisabled?: boolean
    visible?: boolean
    allowWhenRestricted?: boolean
    wide?: boolean
    novalidate?: boolean
  }>(),
  { visible: true },
)
const pageVisible = inject(pageVisibilityKey, ref(true))
const modalVisible = computed(
  () => props.visible && (pageVisible.value || props.allowWhenRestricted),
)
const formId = `modal-form-${useId()}`
const emit = defineEmits<{ close: []; submit: [] }>()
</script>

<template>
  <ArcoModal
    body-class="business-copy"
    :visible="modalVisible"
    :title="title"
    :width="wide ? 'min(760px, 94vw)' : 'min(520px, 94vw)'"
    :mask-closable="false"
    :esc-to-close="!busy"
    :closable="!busy"
    modal-class="workspace-modal"
    @cancel="!busy && emit('close')"
  >
    <section
      v-dialog-focus.modal="modalVisible"
      :data-dialog-title="title"
    >
      <Form
        :id="formId"
        class="dialog-form"
        :model="{}"
        layout="vertical"
        :novalidate="novalidate"
        @submit="submit && !busy && !submitDisabled && emit('submit')"
      >
        <PageRefreshNotice :disabled="busy" />
        <slot />
        <p
          v-if="error"
          class="error-notice"
          role="alert"
        >
          {{ uiMessage(error) }}
        </p>
      </Form>
    </section>
    <template #footer>
      <div class="dialog-actions">
        <Button
          :disabled="busy"
          @click="emit('close')"
          >{{ submit || $slots.actions ? t('common.cancel') : t('common.close') }}</Button
        >
        <slot name="actions" />
        <Button
          v-if="submit"
          type="primary"
          :status="danger ? 'danger' : 'normal'"
          html-type="submit"
          :form="formId"
          :loading="busy"
          :disabled="submitDisabled"
          >{{ submit }}</Button
        >
      </div>
    </template>
  </ArcoModal>
</template>
