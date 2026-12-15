<script setup lang="ts">
import { ref } from 'vue'
import Modal from '../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import type { APIRoute, Application } from '../../shared/src/api'
import { portal } from './portalAPI'

const props = defineProps<{ api?: APIRoute; apis: APIRoute[] }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const draft = ref({ app: '', api: props.api?.id ?? '', note: '' })
const {
  data: applications,
  busy: loading,
  error: loadError,
} = usePageData(() => portal.list<Application>('applications'), [])
const { busy, error, run } = useAction()
function save() {
  return run(async () => {
    await portal.send('permissions', 'POST', {
      application_id: draft.value.app,
      api_id: draft.value.api,
      note: draft.value.note,
    })
    emit('saved')
  }, 'Changes saved')
}
</script>

<template>
  <Modal
    title="Request API access"
    :submit="loading ? undefined : 'Submit request'"
    :busy="busy"
    :error="error || loadError"
    @close="emit('close')"
    @submit="save"
  >
    <div v-if="loading" class="loading" role="status">Loading applications…</div>
    <template v-else>
      <p v-if="api">
        Request access to <strong>{{ api.name }}</strong>
      </p>
      <label
        >Application<select v-model="draft.app" required aria-label="Application">
          <option value="" disabled>Select application</option>
          <option v-for="row in applications.filter((row) => row.enabled)" :key="row.id" :value="row.id">
            {{ row.name }}
          </option>
        </select>
        <small v-if="!applications.some((row) => row.enabled)"
          >No active applications. Create one from My Applications.</small
        >
      </label>
      <label v-if="!api"
        >API<select v-model="draft.api" required>
          <option value="" disabled>Select API</option>
          <option v-for="row in apis" :key="row.id" :value="row.id">{{ row.name }}</option></select
        ><small v-if="!apis.length">No APIs have been published.</small></label
      >
      <label>Notes<textarea v-model="draft.note" rows="3" maxlength="500"></textarea></label>
    </template>
  </Modal>
</template>
