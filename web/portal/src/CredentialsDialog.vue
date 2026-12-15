<script setup lang="ts">
import { Alert, Button, Tag } from '@arco-design/web-vue'
import { ref } from 'vue'
import type { Application } from '../../shared/src/api'
import { request, timestamp } from '../../shared/src/api'
import { useAction, usePageData } from '../../shared/src/pageData'
import Modal from '../../shared/src/Modal.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import DataTable from '../../shared/src/DataTable.vue'

interface Credential {
  id: string
  created_at: string
  revoked_at?: string
}
interface Issued {
  app_key: string
  app_secret: string
  credential_id: string
}

const props = defineProps<{ application: Application }>()
const emit = defineEmits<{ close: [] }>()
const base = '/auth/apps/' + props.application.id + '/credentials'
const {
  data: credentials,
  busy: credentialsLoading,
  error: listError,
  refresh,
} = usePageData(async () => (await request<Credential[]>(base)) ?? [], [])
const { busy: mutationBusy, error, run } = useAction()
const issued = ref<Issued>()
const pending = ref<Credential>()
function createCredential() {
  issued.value = undefined
  return run(async () => {
    issued.value = await request<Issued>(base, 'POST')
    await refresh()
  })
}
function confirmRevoke(row: Credential) {
  issued.value = undefined
  error.value = ''
  pending.value = row
}
function revoke() {
  const entry = pending.value
  if (!entry) return
  return run(async () => {
    await request(base + '/' + entry.id, 'DELETE')
    pending.value = undefined
    await refresh()
  }, 'Credential revoked')
}
</script>

<template>
  <Modal
    v-if="pending"
    title="Revoke application credential"
    submit="Confirm revocation"
    :busy="mutationBusy"
    :error="error"
    @close="pending = undefined"
    @submit="revoke"
  >
    <p>
      Revoking credential <code>{{ pending.id }}</code> also invalidates the access tokens issued with it.
    </p>
  </Modal>
  <Modal v-else title="Application credentials" :busy="mutationBusy" :error="error || listError" wide @close="emit('close')">
    <div class="action-row">
      <strong>{{ application.name }}</strong><Button
        type="primary"
        :disabled="
          credentialsLoading ||
          mutationBusy ||
          !application.enabled ||
          credentials.filter((row) => !row.revoked_at).length >= 2
        "
        @click="createCredential()"
        >Generate credential</Button
      >
    </div>
    <p>Keep up to two active credentials. Revoke the old credential after switching.</p>
    <div v-if="issued" class="secret-values">
      <Alert type="warning">The AppSecret is shown only once. Store it securely.</Alert>
      <label
        >AppKey<code class="code-block">{{ issued.app_key }}</code></label
      ><label
        >AppSecret<code class="code-block">{{ issued.app_secret }}</code></label
      ><Button @click="issued = undefined">Hide saved secret</Button>
    </div>
    <p v-if="credentialsLoading" class="loading" role="status">Loading credentials…</p>
    <EmptyState v-else-if="!credentials.length" title="No credentials yet" />
    <div v-else class="table-wrap">
      <DataTable :rows="credentials" :columns="['Credential ID', 'Created', 'Status', 'Actions']">
        <template #default="{ row, column }">
          <template v-if="column === 0"
            ><code>{{ row.id }}</code></template
          >
          <template v-if="column === 1">{{ timestamp(row.created_at) }}</template>
          <template v-if="column === 2"
            ><Tag :color="row.revoked_at ? 'gray' : 'green'">{{ row.revoked_at ? 'Revoked' : 'Active' }}</Tag></template
          >
          <template v-if="column === 3"
            ><Button v-if="!row.revoked_at" type="text" status="danger" @click="confirmRevoke(row)"
              >Revoke</Button
            ></template
          >
        </template>
      </DataTable>
    </div>
  </Modal>
</template>
