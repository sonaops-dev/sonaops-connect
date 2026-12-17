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
  unmountOnClose?: boolean
}>()
const emit = defineEmits<{ cancel: []; open: [] }>()
</script>

<template>
  <Drawer
    :visible="visible"
    :width="width"
    :mask-closable="false"
    :closable="false"
    :footer="Boolean($slots.actions)"
    :esc-to-close="!busy"
    :unmount-on-close="unmountOnClose"
    body-class="workspace-drawer-body"
    @cancel="!busy && emit('cancel')"
    @open="emit('open')"
  >
    <template #header>
      <div class="arco-drawer-title">{{ title }}</div>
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
      :data-drawer-title="title"
      class="drawer-content"
    >
      <slot />
    </section>
    <template #footer>
      <Button
        :disabled="busy"
        @click="emit('cancel')"
      >
        {{ t('common.cancel') }}
      </Button>
      <slot name="actions" />
    </template>
  </Drawer>
</template>

<style scoped>
.drawer-content {
  display: grid;
  gap: 16px;
  min-width: 0;
}
</style>
