<script setup lang="ts">
import { t } from '../../shared/src/locale'
import { computed, ref } from 'vue'
import { Alert, Button, Select, Textarea } from '@arco-design/web-vue'
import { timestamp } from '../../shared/src/api'
import Modal from '../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin } from './consoleAPI'
import type { Upstream, UpstreamVersion } from './consoleAPI'
import UpstreamChanges from './UpstreamChanges.vue'

const props = defineProps<{
  upstream: Upstream
  rollback: boolean
  blocked?: boolean
  restricted?: boolean
}>()
const emit = defineEmits<{ close: []; released: [] }>()
const path = 'upstreams/' + props.upstream.id
const {
  data,
  busy: loading,
  error: versionsError,
  status: versionsStatus,
  refresh: refreshVersions,
} = usePageData(
  () => (props.rollback ? admin.list<UpstreamVersion>(path + '/versions') : Promise.resolve([])),
  [],
)
const versions = computed(() => data.value.filter((version) => !version.active))
const versionID = ref<number | ''>('')
const note = ref('')
const { busy, error, run } = useAction()
const selected = computed(() => versions.value.find((row) => row.id === versionID.value))
const candidate = computed(() => (props.rollback ? selected.value?.config : props.upstream))
const childRestricted = computed(
  () => !['ready', 'refreshing', 'stale'].includes(versionsStatus.value),
)
const writeBlocked = computed(() => props.blocked || versionsStatus.value !== 'ready')

function save() {
  if (writeBlocked.value) return
  if (!candidate.value) return
  return run(
    async () => {
      if (props.rollback) {
        await admin.send(path + '/rollback', 'POST', {
          version_id: versionID.value,
          note: note.value,
        })
      } else {
        await admin.send(path + '/publish', 'POST', { note: note.value })
      }
      emit('released')
    },
    props.rollback
      ? t('upstreamRelease.upstreamRolledBack')
      : t('upstreamRelease.upstreamPublished'),
  )
}
</script>

<template>
  <Modal
    :visible="!restricted"
    :title="
      rollback ? t('upstreamRelease.rollBackUpstream') : t('upstreamRelease.previewUpstreamRelease')
    "
    :submit="
      candidate && (rollback || upstream.has_active_credential)
        ? rollback
          ? t('upstreamRelease.confirmRollback')
          : t('upstreamRelease.publishUpstream')
        : undefined
    "
    :busy="busy"
    :submit-disabled="writeBlocked"
    :error="error || versionsError"
    wide
    @close="emit('close')"
    @submit="save"
  >
    <p
      v-if="writeBlocked"
      role="status"
    >
      {{ t('pageView.writeUnavailable') }}
    </p>
    <div v-show="!childRestricted">
      <strong>{{ upstream.name }}</strong>
      <p
        v-if="rollback"
        class="muted"
      >
        {{ t('upstreamRelease.copyTheSelectedUpstreamConfigurationIntoANew') }}
      </p>
      <p
        v-else
        class="muted"
      >
        {{ t('upstreamRelease.publishThisUpstreamDraftAndRetainTheCurrently') }}
      </p>
      <Alert
        v-if="!rollback && !upstream.has_active_credential"
        type="warning"
        >{{ t('upstreamRelease.activateASigningKeyBeforePublishing') }}</Alert
      >
      <template v-if="rollback">
        <p
          v-if="loading"
          role="status"
        >
          {{ t('upstreamRelease.loadingUpstreamReleases') }}
        </p>
        <p
          v-else-if="!versions.length && !versionsError"
          class="muted"
        >
          {{ t('upstreamRelease.noEarlierConfigurationIsAvailable') }}
        </p>
        <div
          v-else-if="versions.length"
          style="display: grid; gap: 6px; font-size: 13px"
        >
          <span>{{ t('upstreamRelease.previousRelease') }}</span
          ><Select
            v-model="versionID"
            :aria-label="t('upstreamRelease.previousRelease')"
            :placeholder="t('upstreamRelease.selectARelease')"
            :options="
              versions.map((version) => ({
                value: version.id,
                label:
                  '#' +
                  version.id +
                  ' · ' +
                  timestamp(version.created_at) +
                  (version.note ? ' · ' + version.note : ''),
              }))
            "
          />
        </div>
      </template>
      <UpstreamChanges
        v-if="candidate"
        :current="upstream.published_config"
        :next="candidate"
        :next-label="rollback ? t('upstreamRelease.selectedRelease') : t('upstreamRelease.draft')"
      />
      <label v-if="candidate"
        >{{ t('common.notes')
        }}<Textarea
          v-model.trim="note"
          :placeholder="t('upstreamRelease.noteExample')"
          :max-length="500"
          :textarea-attrs="{ 'aria-label': t('common.notes'), rows: 2 }"
      /></label>
    </div>
    <template #actions>
      <Button
        v-if="rollback && versionsStatus !== 'ready'"
        :disabled="loading || busy"
        @click="refreshVersions"
        >{{ t('oneTimeRecovery.retryRefresh') }}</Button
      >
    </template>
  </Modal>
</template>
