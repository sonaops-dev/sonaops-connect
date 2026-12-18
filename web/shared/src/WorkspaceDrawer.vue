<script setup lang="ts">
import { Button, Drawer } from '@arco-design/web-vue'
import { IconClose } from '@arco-design/web-vue/es/icon'
import { vDialogFocus } from './dialogFocus'
import { t } from './locale'

defineProps<{
  visible: boolean
  title: string
  width: string
  busy?: boolean
  maskClosable?: boolean
  unmountOnClose?: boolean
}>()
const emit = defineEmits<{ cancel: []; open: []; close: [] }>()
</script>

<template>
  <Drawer
    :visible="visible"
    :width="width"
    :mask-closable="maskClosable && !busy"
    :closable="false"
    :footer="Boolean($slots.footer || $slots.actions)"
    :esc-to-close="false"
    :unmount-on-close="unmountOnClose"
    body-class="workspace-drawer-body"
    @cancel="!busy && emit('cancel')"
    @keydown.esc="visible && !busy && !$event.defaultPrevented && emit('cancel')"
    @open="emit('open')"
    @close="emit('close')"
  >
    <template #header>
      <slot name="header"
        ><div class="arco-drawer-title">{{ title }}</div></slot
      >
      <Button
        type="text"
        shape="square"
        :aria-label="t('common.close')"
        :disabled="busy"
        @click="emit('cancel')"
      >
        <template #icon><IconClose /></template>
      </Button>
    </template>
    <section
      v-dialog-focus.drawer="visible"
      :data-dialog-title="title"
      class="drawer-content"
    >
      <slot />
    </section>
    <template #footer>
      <slot name="footer">
        <Button
          :disabled="busy"
          @click="emit('cancel')"
        >
          {{ t('common.cancel') }}
        </Button>
        <slot name="actions" />
      </slot>
    </template>
  </Drawer>
</template>

<style scoped>
.drawer-content {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  min-width: 0;
}
</style>
