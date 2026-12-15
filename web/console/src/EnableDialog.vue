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
  }, '操作已完成')
}
</script>

<template>
  <Modal
    :title="(item.enabled ? '停用 ' : '启用 ') + item.name"
    :submit="item.enabled ? '停用' : '启用'"
    :busy="busy"
    :error="error"
    @close="emit('close')"
    @submit="save"
  >
    <p>
      确认更新 <strong>{{ item.name }}</strong> 的启用状态。
    </p>
  </Modal>
</template>
