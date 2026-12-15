<script setup lang="ts">
import { computed, ref } from 'vue'
import { Alert, Select, Textarea } from '@arco-design/web-vue'
import { timestamp } from '../../shared/src/api'
import Modal from '../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin } from './consoleAPI'
import type { Upstream, UpstreamVersion } from './consoleAPI'
import UpstreamChanges from './UpstreamChanges.vue'

const props = defineProps<{ upstream: Upstream; rollback: boolean }>()
const emit = defineEmits<{ close: []; released: [] }>()
const path = 'upstreams/' + props.upstream.id
const { data, busy: loading, error: versionsError } = usePageData(
  () => props.rollback ? admin.list<UpstreamVersion>(path + '/versions') : Promise.resolve([]),
  [],
)
const versions = computed(() => data.value.filter((version) => !version.active))
const versionID = ref<number | ''>('')
const note = ref('')
const { busy, error, run } = useAction()
const selected = computed(() => versions.value.find((row) => row.id === versionID.value))
const candidate = computed(() => props.rollback ? selected.value?.config : props.upstream)

function save() {
  if (!candidate.value) return
  return run(async () => {
    if (props.rollback) {
      await admin.send(path + '/rollback', 'POST', { version_id: versionID.value, note: note.value })
    } else {
      await admin.send(path + '/publish', 'POST', { note: note.value })
    }
    emit('released')
  }, props.rollback ? 'Upstream rolled back' : 'Upstream published')
}
</script>

<template>
  <Modal
    :title="rollback ? 'Roll back upstream' : 'Preview upstream release'"
    :submit="candidate && (rollback || upstream.has_active_credential) ? (rollback ? 'Confirm rollback' : 'Publish upstream') : undefined"
    :busy="busy"
    :error="error || versionsError"
    wide
    @close="emit('close')"
    @submit="save"
  >
    <strong>{{ upstream.name }}</strong>
    <p v-if="rollback" class="muted">
      Copy the selected upstream configuration into a new release. Current signing keys and availability still apply.
    </p>
    <p v-else class="muted">Publish this upstream draft and retain the currently published API routes.</p>
    <Alert v-if="!rollback && !upstream.has_active_credential" type="warning">Activate a signing key before publishing.</Alert>
    <template v-if="rollback">
      <p v-if="loading" role="status">Loading upstream releases…</p>
      <p v-else-if="!versions.length && !versionsError" class="muted">No earlier configuration is available.</p>
      <div v-else-if="versions.length" style="display: grid; gap: 6px; font-size: 13px"><span>Previous release</span><Select v-model="versionID" aria-label="Previous release" placeholder="Select a release" :options="versions.map(version => ({value: version.id, label: '#' + version.id + ' · ' + timestamp(version.created_at) + (version.note ? ' · ' + version.note : '')}))" /></div>
    </template>
    <UpstreamChanges
      v-if="candidate"
      :current="upstream.published_config"
      :next="candidate"
      :next-label="rollback ? 'Selected release' : 'Draft'"
    />
    <label v-if="candidate">Notes<Textarea v-model.trim="note" :max-length="500" :textarea-attrs="{ 'aria-label': 'Notes', rows: 2 }" /></label>
  </Modal>
</template>
