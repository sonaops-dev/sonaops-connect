<script setup lang="ts">
import { Button, Modal } from '@arco-design/web-vue'
import { onBeforeUnmount } from 'vue'
import { vDialogFocus } from './dialogFocus'
import { finishDecision, pendingDecision as decision } from './decision'
import { t } from './locale'

onBeforeUnmount(() => finishDecision(false))
</script>

<template>
  <Modal
    body-class="business-copy"
    v-if="decision"
    visible
    :width="'min(440px, 94vw)'"
    :mask-closable="false"
    title-align="start"
    :title="decision.secret ? t('decision.secret') : t('decision.title')"
    @cancel="finishDecision(false)"
  >
    <div
      v-dialog-focus.modal
      :data-dialog-title="decision.message"
    >
      {{ decision.message }}
    </div>
    <template #footer>
      <Button @click="finishDecision(false)">{{
        decision.secret ? t('decision.back') : t('decision.keep')
      }}</Button>
      <Button
        type="primary"
        :status="decision.secret ? 'normal' : 'danger'"
        @click="finishDecision(true)"
      >
        {{ decision.secret ? t('decision.secured') : t('decision.discard') }}
      </Button>
    </template>
  </Modal>
</template>
