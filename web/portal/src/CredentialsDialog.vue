<script setup lang="ts">
import { t } from '../../shared/src/locale'
import { Alert, Button, Tag } from '@arco-design/web-vue'
import { onBeforeUnmount, onMounted, ref } from 'vue'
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
const pendingSecretAction = ref<{ kind: 'close' | 'create' | 'revoke'; credential?: Credential }>()
function canLeave() {
  if (mutationBusy.value) return false
  return !issued.value || window.confirm(t('credentialsSafety.leaveWarning'))
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (mutationBusy.value || issued.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
function requestAction(kind: 'close' | 'create' | 'revoke', credential?: Credential) {
  if (issued.value) {
    pendingSecretAction.value = { kind, credential }
    return
  }
  performAction(kind, credential)
}
function performAction(kind: 'close' | 'create' | 'revoke', credential?: Credential) {
  pendingSecretAction.value = undefined
  issued.value = undefined
  if (kind === 'close') emit('close')
  else if (kind === 'create') void createCredential()
  else if (credential) confirmRevoke(credential)
}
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
  }, t('managementClients.credentialRevoked'))
}
</script>

<template>
  <Modal
    v-if="pending"
    :title="t('credentialsDialog.revokeApplicationCredential')"
    :submit="t('credentialsDialog.confirmRevocation')"
    :busy="mutationBusy"
    :error="error"
    @close="pending = undefined"
    @submit="revoke"
  >
    <p>
      {{ t('credentialsDialog.revokeEffect', { id: pending.id }) }}
    </p>
  </Modal>
  <Modal
    v-else
    :title="t('credentialsDialog.applicationCredentials')"
    :busy="mutationBusy"
    :error="error || listError"
    wide
    @close="requestAction('close')"
  >
    <div class="action-row">
      <strong>{{ application.name }}</strong
      ><Button
        type="primary"
        :disabled="
          credentialsLoading ||
          !!listError ||
          mutationBusy ||
          !application.enabled ||
          credentials.filter((row) => !row.revoked_at).length >= 2
        "
        @click="requestAction('create')"
        >{{ t('credentialsDialog.generateCredential') }}</Button
      >
    </div>
    <p>{{ t('credentialsDialog.keepUpToTwoActiveCredentialsRevokeThe') }}</p>
    <div
      v-if="issued"
      class="secret-values"
    >
      <Alert type="warning">{{ t('credentialsDialog.theAppsecretIsShownOnlyOnceStoreIt') }}</Alert>
      <label
        >AppKey<code class="code-block">{{ issued.app_key }}</code></label
      ><label
        >AppSecret<code class="code-block">{{ issued.app_secret }}</code></label
      ><Button @click="issued = undefined">{{ t('upstreamCredentials.hideSavedSecret') }}</Button>
    </div>
    <p
      v-if="credentialsLoading"
      class="loading"
      role="status"
    >
      {{ t('credentialsDialog.loadingCredentials') }}
    </p>
    <Button
      v-else-if="listError"
      @click="refresh"
      >{{ t('pageView.refresh') }}</Button
    >
    <EmptyState
      v-else-if="!credentials.length"
      :title="t('credentialsDialog.noCredentialsYet')"
    />
    <div
      v-else
      class="table-wrap"
    >
      <DataTable
        :rows="credentials"
        :columns="[
          t('audit.credentialId'),
          t('common.created'),
          t('common.status'),
          t('common.actions'),
        ]"
      >
        <template #default="{ row, column }">
          <template v-if="column === 0"
            ><code>{{ row.id }}</code></template
          >
          <template v-if="column === 1">{{ timestamp(row.created_at) }}</template>
          <template v-if="column === 2"
            ><Tag :color="row.revoked_at ? 'gray' : 'green'">{{
              row.revoked_at ? t('managementClients.revoked') : t('credentialsDialog.active')
            }}</Tag></template
          >
          <template v-if="column === 3"
            ><Button
              v-if="!row.revoked_at"
              type="text"
              status="danger"
              @click="requestAction('revoke', row)"
              >{{ t('managementClients.revoke') }}</Button
            ></template
          >
        </template>
      </DataTable>
    </div>
  </Modal>
  <Modal
    v-if="pendingSecretAction"
    :title="t('credentialsSafety.title')"
    :submit="t('credentialsSafety.confirm')"
    :busy="false"
    @close="pendingSecretAction = undefined"
    @submit="performAction(pendingSecretAction.kind, pendingSecretAction.credential)"
  >
    <p>{{ t('credentialsSafety.leaveWarning') }}</p>
  </Modal>
</template>
