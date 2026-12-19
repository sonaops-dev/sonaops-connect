<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { computed, ref } from 'vue'
import { Alert, Button } from '@arco-design/web-vue'
import { IconDown, IconRight } from '@arco-design/web-vue/es/icon'
import { timestamp, uiMessage } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import Modal from '../../shared/src/Modal.vue'
import PageSkeleton from '../../shared/src/PageSkeleton.vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin } from './consoleAPI'
import type { AuthProfile, Upstream, UpstreamHistoryRecord } from './consoleAPI'
import { upstreamChanges } from './upstreamComparison'
import { upstreamAddress } from './upstreamPresentation'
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
const expanded = ref<number[]>([])
const { busy, error, run } = useAction()
defineExpose({ isBusy: () => busy.value })

const records = computed(() =>
  history.data.value.map((record, index, all) => {
    const previous = all[index + 1]
    const changes = previous ? upstreamChanges(previous.config, record.config, props.profiles) : []
    const summary = previous
      ? changes.length > 2
        ? t('upstreams.changedFields', {
            count: changes.length,
            fields: changes
              .slice(0, 2)
              .map((change) => change.label)
              .join(' · '),
          })
        : changes.map((change) => change.label).join(' · ') ||
          t('upstreamChanges.noConfigurationDifferences')
      : t(all.length < 100 ? 'upstreams.firstApplied' : 'upstreams.historyConfig') +
        ' · ' +
        upstreamAddress(record.config)
    return { record, previous, summary }
  }),
)
function toggle(id: number) {
  expanded.value = expanded.value.includes(id)
    ? expanded.value.filter((item) => item !== id)
    : [...expanded.value, id]
}
function restore() {
  const record = selected.value
  if (!record || props.blocked || history.status.value !== 'ready') return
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
  <section class="history-content">
    <Alert
      v-if="history.error.value"
      type="error"
    >
      {{ uiMessage(history.error.value) }}
      <template #action
        ><Button
          :loading="history.busy.value"
          @click="history.refresh"
          >{{ t('pageView.retryPage') }}</Button
        ></template
      >
    </Alert>
    <PageSkeleton
      v-else-if="history.status.value === 'initial-loading'"
      layout="list"
    />
    <ul v-else-if="records.length">
      <li
        v-for="{ record, previous, summary } in records"
        :key="record.id"
      >
        <div class="record-header">
          <button
            class="record-trigger"
            type="button"
            :aria-expanded="expanded.includes(record.id)"
            :aria-controls="'upstream-release-' + record.id"
            @click="toggle(record.id)"
          >
            <time :datetime="record.created_at">{{ timestamp(record.created_at) }}</time>
            <span class="record-summary">{{ summary }}</span>
            <StatusText
              v-if="record.current"
              status="processing"
              :text="t('upstreams.targetConfiguration')"
            />
            <IconDown
              v-if="expanded.includes(record.id)"
              aria-hidden="true"
            /><IconRight
              v-else
              aria-hidden="true"
            />
          </button>
          <Button
            v-if="canRestore && (!record.current || upstream.pending_changes)"
            type="text"
            :disabled="blocked || history.status.value !== 'ready'"
            @click="reviewRestore(record)"
          >
            {{ t('upstreams.restoreRecord') }}
          </Button>
        </div>
        <p
          v-if="record.actor_name || record.note"
          class="record-note"
        >
          <span v-if="record.actor_name">{{ t('audit.actor') }} · {{ record.actor_name }}</span>
          <span v-if="record.note">{{ record.note }}</span>
        </p>
        <div
          v-show="expanded.includes(record.id)"
          :id="'upstream-release-' + record.id"
          class="record-diff"
        >
          <UpstreamChanges
            v-if="expanded.includes(record.id)"
            :current="previous?.config ?? null"
            :current-label="t('upstreams.beforeApply')"
            :next="record.config"
            :next-label="t('upstreams.afterApply')"
            :profiles="profiles"
          />
        </div>
      </li>
    </ul>
    <p
      v-else
      class="muted"
    >
      {{ t('upstreams.noHistory') }}
    </p>
    <Modal
      v-if="selected"
      :title="t('upstreams.restoreRecord')"
      :submit="t('upstreams.restoreToPending')"
      :busy="busy"
      :submit-disabled="blocked || history.status.value !== 'ready'"
      :error="error"
      wide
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
  container-type: inline-size;
  line-height: 22px;
}
ul {
  list-style: none;
  margin: 0;
  padding: 0;
}
li {
  padding-block: 12px;
  overflow-wrap: anywhere;
}
li + li {
  border-top: 1px solid var(--color-border-2);
}
.record-header,
.record-trigger {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
}
.record-trigger {
  flex: 1 1 360px;
  min-width: 0;
  min-height: 32px;
  background: none;
  border: 0;
  padding: 0;
  color: var(--color-text-2);
  font: inherit;
  text-align: start;
  cursor: pointer;
  column-gap: 16px;
}
.record-trigger:hover {
  color: rgb(var(--primary-6));
}
.record-trigger svg {
  font-size: 14px;
  flex-shrink: 0;
}
.record-summary {
  flex: 1 1 220px;
}
time {
  color: var(--color-text-2);
  font-variant-numeric: tabular-nums;
}
.record-note {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  margin: 4px 0 0;
  color: var(--color-text-2);
  white-space: pre-wrap;
}
.record-diff {
  margin-top: 12px;
}
@container (max-width:620px) {
  .record-trigger {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    column-gap: 8px;
    row-gap: 4px;
  }
  .record-trigger svg {
    grid-row: 1;
    grid-column: 2;
  }
  .record-summary {
    grid-column: 1/-1;
  }
}
</style>
