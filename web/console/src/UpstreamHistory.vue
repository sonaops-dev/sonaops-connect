<script setup lang="ts">
import { ref } from 'vue'
import { Alert, Badge, Button } from '@arco-design/web-vue'
import { timestamp, uiMessage } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import Modal from '../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin } from './consoleAPI'
import type { AuthProfile, Upstream, UpstreamHistoryRecord } from './consoleAPI'
import UpstreamChanges from './UpstreamChanges.vue'

const props = defineProps<{
  upstream: Upstream
  profiles: AuthProfile[]
  canRestore: boolean
  blocked: boolean
}>()
const emit = defineEmits<{ restored: [] }>()
const history = usePageData(
  () => admin.list<UpstreamHistoryRecord>('upstreams/' + props.upstream.id + '/history'),
  [],
)
const selected = ref<UpstreamHistoryRecord>()
const { busy, error, run } = useAction()
defineExpose({ hasWork: () => !!selected.value, isBusy: () => busy.value })

function restore() {
  const record = selected.value
  if (!record || props.blocked) return
  return run(async () => {
    await admin.send('upstreams/' + props.upstream.id + '/restore', 'POST', {
      generation: props.upstream.draft_generation,
      record_id: record.id,
    })
    selected.value = undefined
    emit('restored')
  }, t('upstreams.historyRestored'))
}

function reviewRestore(record: UpstreamHistoryRecord) {
  error.value = ''
  selected.value = record
}
</script>

<template>
  <section class="panel">
    <div class="history-content">
      <Alert
        v-if="history.error.value"
        type="error"
        >{{ uiMessage(history.error.value) }}</Alert
      >
      <p
        v-else-if="history.busy.value"
        role="status"
      >
        {{ t('upstreams.loadingHistory') }}
      </p>
      <ul v-else-if="history.data.value.length">
        <li
          v-for="record in history.data.value"
          :key="record.id"
        >
          <details>
            <summary>
              {{ timestamp(record.created_at) }}
              <Badge
                v-if="record.current"
                status="processing"
                :text="t('upstreams.targetConfiguration')"
              />
              <span
                v-if="record.note"
                class="muted"
                >{{ record.note }}</span
              >
            </summary>
            <UpstreamChanges
              :current="null"
              :current-label="t('upstreams.targetConfiguration')"
              :next="record.config"
              :next-label="t('upstreams.historyConfig')"
              :profiles="profiles"
            />
            <Button
              v-if="canRestore && (!record.current || upstream.pending_changes)"
              :disabled="blocked"
              @click="reviewRestore(record)"
            >
              {{ t('upstreams.restoreRecord') }}
            </Button>
          </details>
        </li>
      </ul>
      <p
        v-else
        class="muted"
      >
        {{ t('upstreams.noHistory') }}
      </p>
    </div>
    <Modal
      v-if="selected"
      :title="t('upstreams.restoreRecord')"
      :submit="t('upstreams.restoreToPending')"
      :busy="busy"
      :submit-disabled="blocked"
      :error="error"
      @close="selected = undefined"
      @submit="restore"
    >
      <p>{{ t('upstreams.restoreHelp') }}</p>
      <UpstreamChanges
        :current="upstream"
        :next="selected.config"
        :current-label="t('upstreams.savedConfig')"
        :next-label="t('upstreams.historyConfig')"
        :profiles="profiles"
      />
    </Modal>
  </section>
</template>

<style scoped>
.history-content {
  padding: 12px 20px;
}
.history-content ul {
  list-style: none;
  margin: 0;
  padding: 0;
}
.history-content li + li {
  border-top: 1px solid var(--line);
}
.history-content summary {
  gap: 10px;
  overflow-wrap: anywhere;
}
</style>
