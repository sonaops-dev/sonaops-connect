<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button, Select, Input, Checkbox } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import { formatSocketMessage, socketReport, type SocketEntry } from './socketHistory'

const props = defineProps<{ entries: SocketEntry[] }>()
const direction = ref<'all' | 'queued' | 'received'>('all')
const query = ref('')
const pretty = ref(false)
const filtered = computed(() => {
  const term = query.value.trim().toLowerCase()
  return props.entries.filter(
    (entry) =>
      (direction.value === 'all' || entry.direction === direction.value) &&
      (!term || entry.text.toLowerCase().includes(term)),
  )
})
const displayed = computed(() =>
  filtered.value.map((entry) => ({
    entry,
    content:
      pretty.value && entry.retainedBytes === entry.bytes
        ? formatSocketMessage(entry.text)
        : entry.text,
  })),
)
function download() {
  const link = document.createElement('a')
  link.href = URL.createObjectURL(
    new Blob([socketReport(filtered.value)], { type: 'application/json' }),
  )
  link.download = 'websocket-metadata.json'
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 1000)
}
</script>
<template>
  <div class="action-row">
    <Select
      v-model="direction"
      :aria-label="t('socket.direction')"
      :options="[
        { label: t('socket.all'), value: 'all' },
        { label: t('socket.queued'), value: 'queued' },
        { label: t('socket.received'), value: 'received' },
      ]"
    />
    <Input
      v-model="query"
      :max-length="256"
      :placeholder="t('socket.search')"
      :input-attrs="{ 'aria-label': t('socket.search') }"
      allow-clear
    />
    <Checkbox v-model="pretty">{{ t('socket.pretty') }}</Checkbox>
    <Button
      :disabled="!filtered.length"
      @click="download"
      >{{ t('socket.export') }}</Button
    >
  </div>
  <p class="muted">{{ t('socket.metadata', { count: filtered.length, total: entries.length }) }}</p>
  <div role="log">
    <div
      v-for="({ entry, content }, index) in displayed"
      :key="index"
    >
      <span>{{ entry.time }} · {{ t(`socket.${entry.direction}`) }} · {{ entry.bytes }} B</span>
      <pre class="code-block">{{ content }}</pre>
    </div>
  </div>
</template>
