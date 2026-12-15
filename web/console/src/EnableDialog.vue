<script setup lang="ts">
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
  }, 'Changes saved')
}
</script>

<template>
  <Modal
    :title="(item.enabled ? 'Disable ' : 'Enable ') + item.name"
    :submit="item.enabled ? 'Disable' : 'Enable'"
    :busy="busy"
    :error="error"
    @close="emit('close')"
    @submit="save"
  >
    <p>
      Change the status of <strong>{{ item.name }}</strong>?
    </p>
  </Modal>
</template>
