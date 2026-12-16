<script setup lang="ts">
import { t } from '../../shared/src/locale'
import Modal from '../../shared/src/Modal.vue'
import { useAction } from '../../shared/src/pageData'
import { admin } from './consoleAPI'

const props = defineProps<{ entity: string; item: { id: string; name: string; enabled: boolean } }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { busy, error, run } = useAction()

function save() {
  return run(async () => {
    await admin.send(props.entity + '/' + props.item.id, 'PATCH', { enabled: !props.item.enabled })
    emit('saved')
  }, t('enableDialog.changesSaved'))
}
</script>

<template>
  <Modal
    :title="t(item.enabled ? 'enableDialog.disableItem' : 'enableDialog.enableItem', { name: item.name })"
    :submit="item.enabled ? t('enableDialog.disable') : t('enableDialog.enable')"
    :busy="busy"
    :error="error"
    @close="emit('close')"
    @submit="save"
  >
    <p>
      {{ t('enableDialog.confirmStatusChange', { name: item.name }) }}
    </p>
  </Modal>
</template>
