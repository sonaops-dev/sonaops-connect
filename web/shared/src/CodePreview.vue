<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import Modal from './Modal.vue'
import { t } from './locale'

const props = defineProps<{ value: string; title: string }>()
const open = ref(false)
const preview = computed(() => props.value.slice(0, 1200).split('\n').slice(0, 10).join('\n'))
</script>

<template>
  <pre
    class="code-preview"
  ><code>{{ preview }}{{ preview.length < value.length ? '\n…' : '' }}</code></pre>
  <Button
    v-if="preview.length < value.length"
    type="text"
    @click="open = true"
  >
    {{ t('codePreview.viewFull') }}
  </Button>
  <Modal
    v-if="open"
    :title="title"
    :busy="false"
    wide
    @close="open = false"
  >
    <pre class="code-preview"><code>{{ value }}</code></pre>
  </Modal>
</template>

<style scoped>
.code-preview {
  margin: 0;
  padding: 12px 16px;
  border-radius: 6px;
  background: var(--color-fill-2);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
