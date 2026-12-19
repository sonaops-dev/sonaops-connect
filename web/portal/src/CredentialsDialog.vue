<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../shared/src/decision'
import { t } from '../../shared/src/locale'
import { Alert, Button } from '@arco-design/web-vue'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import type { Application } from '../../shared/src/api'
import { APIError, request, timestamp } from '../../shared/src/api'
import { useAction, usePageData } from '../../shared/src/pageData'
import Modal from '../../shared/src/Modal.vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import DataTable from '../../shared/src/DataTable.vue'

interface Credential {
  last_issued_at: string | null
  id: string
  created_at: string
  revoked_at?: string
}
interface Issued {
  app_key: string
  app_secret: string
  credential_id: string
}

const props = defineProps<{
  application: Application
  allowMutations: boolean
  mayViewSnapshot: boolean
}>()
const emit = defineEmits<{ close: [] }>()
const base = '/auth/apps/' + props.application.id + '/credentials'
const {
  data: credentials,
  busy: credentialsLoading,
  error: listError,
  status: listStatus,
  refresh,
} = usePageData(async () => (await request<Credential[]>(base)) ?? [], [])
const canMutate = computed(() => props.allowMutations && listStatus.value === 'ready')
const mayViewCredentials = computed(
  () => props.mayViewSnapshot && ['ready', 'refreshing', 'stale'].includes(listStatus.value),
)
const { busy: mutationBusy, error, run } = useAction()
const issued = ref<Issued>()
const unknownOutcome = ref<'create' | 'revoke'>()
const pending = ref<Credential>()
const pendingSecretAction = ref<{ kind: 'close' | 'create' | 'revoke'; credential?: Credential }>()
async function canLeave() {
  if (mutationBusy.value) return false
  return !issued.value || (await confirmDiscard(t('credentialsSafety.leaveWarning'), true))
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
  if (kind !== 'close' && !canMutate.value) return
  if (issued.value) {
    pendingSecretAction.value = { kind, credential }
    return
  }
  performAction(kind, credential)
}
function performAction(kind: 'close' | 'create' | 'revoke', credential?: Credential) {
  if (kind !== 'close' && !canMutate.value) return
  pendingSecretAction.value = undefined
  issued.value = undefined
  if (kind === 'close') emit('close')
  else if (kind === 'create') void createCredential()
  else if (credential) confirmRevoke(credential)
}
async function createCredential() {
  if (!canMutate.value) return
  issued.value = undefined
  unknownOutcome.value = undefined
  return run(async () => {
    try {
      issued.value = await request<Issued>(base, 'POST')
    } catch (err) {
      if (!(err instanceof APIError) || err.status >= 500) {
        unknownOutcome.value = 'create'
        await refresh()
      }
      throw err
    }
    await refresh()
  })
}
function confirmRevoke(row: Credential) {
  if (!canMutate.value) return
  issued.value = undefined
  error.value = ''
  pending.value = row
}
async function revoke() {
  const entry = pending.value
  if (!entry || !canMutate.value) return
  unknownOutcome.value = undefined
  return run(async () => {
    try {
      await request(base + '/' + entry.id, 'DELETE')
    } catch (err) {
      if (!(err instanceof APIError) || err.status >= 500) {
        unknownOutcome.value = 'revoke'
        pending.value = undefined
        await refresh()
      }
      throw err
    }
    pending.value = undefined
    await refresh()
  }, t('managementClients.credentialRevoked'))
}
</script>

<template>
  <Modal
    v-if="pending && mayViewCredentials"
    :visible="mayViewCredentials"
    :title="t('credentialsDialog.revokeApplicationCredential')"
    :submit="t('credentialsDialog.confirmRevocation')"
    :submit-disabled="!canMutate"
    :busy="mutationBusy"
    :error="error"
    @close="pending = undefined"
    @submit="revoke"
  >
    <p>
      {{ t('credentialsDialog.revokeEffect', { id: pending.id }) }}
    </p>
    <Alert
      v-if="!canMutate"
      type="warning"
      >{{ t('pageView.writeUnavailable') }}</Alert
    >
  </Modal>
  <Modal
    v-else
    :visible="mayViewSnapshot || !!issued"
    :allow-when-restricted="!!issued"
    :title="t('credentialsDialog.applicationCredentials')"
    :busy="mutationBusy"
    :error="error || listError"
    wide
    @close="requestAction('close')"
  >
    <span v-if="mayViewSnapshot">{{ application.name }}</span>
    <p v-if="mayViewSnapshot">{{ t('credentialsDialog.keepUpToTwoActiveCredentialsRevokeThe') }}</p>
    <Alert
      v-if="!canMutate"
      type="warning"
      >{{ t('pageView.writeUnavailable') }}</Alert
    >
    <Alert
      v-if="listStatus === 'stale'"
      type="warning"
      role="alert"
      >{{ t('pageView.stale') }}</Alert
    >
    <p
      v-if="listStatus === 'refreshing'"
      role="status"
    >
      {{ t('pageView.refreshing') }}
    </p>
    <a
      v-if="listStatus === 'unauthenticated'"
      href="/auth/login"
      >{{ t('pageView.signIn') }}</a
    >
    <Alert
      v-if="unknownOutcome && mayViewSnapshot"
      type="warning"
      role="alert"
    >
      {{
        t(
          unknownOutcome === 'create'
            ? 'credentialRecovery.createUnknown'
            : 'credentialRecovery.revokeUnknown',
        )
      }}
    </Alert>
    <Alert
      v-if="listError && error && mayViewSnapshot"
      type="error"
      role="alert"
      >{{ listError }}</Alert
    >
    <div
      v-if="issued"
      class="secret-values"
    >
      <Alert type="warning">{{ t('credentialsDialog.theAppsecretIsShownOnlyOnceStoreIt') }}</Alert>
      <div>
        <span>AppKey</span>
        <code class="code-block">{{ issued.app_key }}</code>
        <CopyButton
          :value="issued.app_key"
          name="AppKey"
        />
      </div>
      <div>
        <span>AppSecret</span>
        <code class="code-block">{{ issued.app_secret }}</code>
        <CopyButton
          :value="issued.app_secret"
          name="AppSecret"
        />
      </div>
      <Button @click="issued = undefined">{{ t('upstreamCredentials.hideSavedSecret') }}</Button>
    </div>
    <p
      v-if="mayViewSnapshot && listStatus === 'initial-loading'"
      class="loading"
      role="status"
    >
      {{ t('credentialsDialog.loadingCredentials') }}
    </p>
    <p v-if="mayViewCredentials && credentials.length">{{ t('credentialUsage.note') }}</p>
    <Alert
      v-if="mayViewCredentials && credentials.filter((c) => !c.revoked_at).length > 1"
      type="warning"
      >{{ t('credentialUsage.overlap') }}</Alert
    >
    <EmptyState v-if="mayViewCredentials && !credentials.length" />
    <div
      v-else-if="mayViewCredentials"
      class="table-wrap"
    >
      <DataTable
        :action-column-width="104"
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
          <template v-if="column === 1"
            >{{ timestamp(row.created_at) }}
            <div class="muted">
              {{ t('credentialUsage.issued') }} ·
              {{ row.last_issued_at ? timestamp(row.last_issued_at) : t('credentialUsage.none') }}
            </div></template
          >
          <template v-if="column === 2"
            ><StatusText
              :status="row.revoked_at ? 'normal' : 'success'"
              :text="
                row.revoked_at ? t('managementClients.revoked') : t('credentialsDialog.active')
              "
          /></template>
          <template v-if="column === 3"
            ><Button
              v-if="!row.revoked_at"
              type="text"
              status="danger"
              :disabled="!canMutate"
              @click="requestAction('revoke', row)"
              >{{ t('managementClients.revoke') }}</Button
            ></template
          >
        </template>
      </DataTable>
    </div>
    <template #actions>
      <Button
        v-if="mayViewSnapshot && listError"
        :disabled="credentialsLoading"
        @click="refresh"
        >{{ t('pageView.refresh') }}</Button
      >
      <Button
        v-if="mayViewSnapshot"
        type="primary"
        :disabled="
          credentialsLoading ||
          !canMutate ||
          !!listError ||
          mutationBusy ||
          !application.enabled ||
          credentials.filter((row) => !row.revoked_at).length >= 2
        "
        @click="requestAction('create')"
        >{{ t('credentialsDialog.generateCredential') }}</Button
      >
    </template>
  </Modal>
  <Modal
    v-if="pendingSecretAction && (mayViewCredentials || pendingSecretAction.kind === 'close')"
    :allow-when-restricted="pendingSecretAction.kind === 'close' && !!issued"
    :title="t('credentialsSafety.title')"
    :submit="t('credentialsSafety.confirm')"
    :submit-disabled="!canMutate && pendingSecretAction.kind !== 'close'"
    :busy="false"
    @close="pendingSecretAction = undefined"
    @submit="performAction(pendingSecretAction.kind, pendingSecretAction.credential)"
  >
    <p>{{ t('credentialsSafety.leaveWarning') }}</p>
    <Alert
      v-if="!canMutate && pendingSecretAction.kind !== 'close'"
      type="warning"
      >{{ t('pageView.writeUnavailable') }}</Alert
    >
  </Modal>
</template>
