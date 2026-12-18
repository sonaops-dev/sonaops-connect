<script setup lang="ts">
import { t } from '../../shared/src/locale'
import Modal from '../../shared/src/Modal.vue'
import { useAction } from '../../shared/src/pageData'
import { admin } from './consoleAPI'

const props = withDefaults(
  defineProps<{
    entity: string
    item: { id: string; name: string; enabled: boolean }
    blocked?: boolean
    changed?: boolean
    visible?: boolean
  }>(),
  { visible: true },
)
const emit = defineEmits<{ close: []; saved: [] }>()
const { busy, error, run } = useAction()

function save() {
  if (props.blocked) return
  return run(async () => {
    await admin.send(props.entity + '/' + props.item.id, 'PATCH', { enabled: !props.item.enabled })
    emit('saved')
  }, t('enableDialog.changesSaved'))
}
</script>

<template>
  <Modal
    :visible="visible !== false"
    :title="
      t(item.enabled ? 'enableDialog.disableItem' : 'enableDialog.enableItem', { name: item.name })
    "
    :submit="item.enabled ? t('enableDialog.disable') : t('enableDialog.enable')"
    :danger="item.enabled"
    :busy="busy"
    :submit-disabled="blocked"
    :error="error"
    @close="emit('close')"
    @submit="save"
  >
    <p
      v-if="blocked"
      role="status"
    >
      {{ t(changed ? 'pageView.recordChanged' : 'pageView.writeUnavailable') }}
    </p>
    <p>
      <slot>{{ t('enableDialog.confirmStatusChange', { name: item.name }) }}</slot>
    </p>
  </Modal>
</template>
