<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../shared/src/decision'
import { t } from '../../shared/src/locale'
import { Alert, Button } from '@arco-design/web-vue'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useAction } from '../../shared/src/pageData'
import Modal from '../../shared/src/Modal.vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import { APIError, message } from '../../shared/src/api'
import { admin } from './consoleAPI'
import type { Upstream, UpstreamCredential } from './consoleAPI'

type SigningUpstream = Pick<
  Upstream,
  | 'id'
  | 'name'
  | 'identifier'
  | 'has_active_credential'
  | 'active_credential_id'
  | 'pending_credential_id'
>
const props = defineProps<{
  upstream: SigningUpstream
  initialKey?: UpstreamCredential
  blocked?: boolean
  restricted?: boolean
}>()
const emit = defineEmits<{
  close: []
  changed: [change?: { action: 'activate' | 'discard'; id: string }]
  'hide-key': []
}>()
const issued = ref(props.initialKey)
const knownIssuedId = ref(props.initialKey?.id)
const confirmation = ref<{ action: 'activate' | 'discard'; id: string }>()
const recovered = ref<Upstream>()
const recoveryUnknown = ref(false)
const recoveryError = ref('')
const recoveryRestricted = ref(false)
const effectiveRestricted = computed(() => props.restricted || recoveryRestricted.value)
const effectiveBlocked = computed(() => props.blocked || recoveryRestricted.value)
const pendingID = computed(() =>
  recovered.value
    ? recovered.value.pending_credential_id
    : (props.upstream.pending_credential_id ?? issued.value?.id),
)
const { busy, error, run } = useAction()
const pendingSecretAction = ref<'close' | 'activate' | 'discard'>()
async function canLeave() {
  return (
    !busy.value &&
    (!issued.value || (await confirmDiscard(t('credentialsSafety.signingWarning'), true)))
  )
}
defineExpose({
  canLeave,
  expectedPendingId: () =>
    knownIssuedId.value ??
    (recoveryUnknown.value && recovered.value && !recoveryError.value
      ? recovered.value.pending_credential_id
      : undefined),
})
function beforeUnload(event: BeforeUnloadEvent) {
  if (busy.value || issued.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))

const path = computed(() => 'upstreams/' + props.upstream.id + '/credentials')

async function generate() {
  if (recoveryUnknown.value || effectiveBlocked.value) return
  knownIssuedId.value = undefined
  return run(async () => {
    try {
      issued.value = await admin.send<UpstreamCredential>(path.value, 'POST', {})
      knownIssuedId.value = issued.value.id
      recovered.value = undefined
    } catch (err) {
      if (err instanceof APIError && err.status < 500) throw err
      recoveryUnknown.value = true
      await refreshRecovery()
      return
    }
    emit('changed')
  })
}
async function refreshRecovery(notify = true) {
  recoveryError.value = ''
  try {
    const rows = await admin.list<Upstream>('upstreams')
    const current = rows.find((row) => row.id === props.upstream.id)
    if (!current) throw new Error(t('oneTimeRecovery.upstreamMissing'))
    recovered.value = current
    recoveryRestricted.value = false
    if (notify) emit('changed')
  } catch (err) {
    recovered.value = undefined
    if (err instanceof APIError && (err.status === 401 || err.status === 403))
      recoveryRestricted.value = true
    recoveryError.value = message(err)
  }
}
function retryRecovery() {
  return run(refreshRecovery)
}

function hideKey() {
  issued.value = undefined
  emit('hide-key')
}

function confirm(action: 'activate' | 'discard') {
  if (effectiveBlocked.value) return
  if (issued.value) {
    pendingSecretAction.value = action
    return
  }
  const id = pendingID.value
  if (!id) return
  error.value = ''
  hideKey()
  confirmation.value = { action, id }
}
function requestClose() {
  if (issued.value) pendingSecretAction.value = 'close'
  else emit('close')
}
function continueAfterSecret() {
  const action = pendingSecretAction.value
  if (action !== 'close' && effectiveBlocked.value) return
  const id = pendingID.value
  pendingSecretAction.value = undefined
  hideKey()
  if (action === 'close') emit('close')
  else if (action && id) confirmation.value = { action, id }
}

async function apply() {
  if (effectiveBlocked.value) return
  const pending = confirmation.value
  if (!pending) return
  return run(
    async () => {
      await admin.send(path.value + '/' + pending.id + '/' + pending.action, 'POST', {})
      confirmation.value = undefined
      if (recoveryUnknown.value) await refreshRecovery(false)
      emit('changed', pending)
    },
    pending.action === 'activate'
      ? t('upstreamCredentials.signingKeyActivated')
      : t('upstreamCredentials.stagedSigningKeyDiscarded'),
  )
}
</script>

<template>
  <Modal
    v-if="confirmation"
    :visible="!effectiveRestricted"
    :title="
      confirmation.action === 'activate'
        ? t('upstreamCredentials.activateSigningKey')
        : t('upstreamCredentials.discardStagedSigningKey')
    "
    :submit="
      confirmation.action === 'activate'
        ? t('upstreamCredentials.confirmActivation')
        : t('upstreamCredentials.confirmDiscard')
    "
    :busy="busy"
    :submit-disabled="effectiveBlocked"
    :error="error"
    @close="confirmation = undefined"
    @submit="apply"
  >
    <p
      v-if="effectiveBlocked"
      role="status"
    >
      {{ t('pageView.writeUnavailable') }}
    </p>
    <p v-if="confirmation.action === 'activate'">
      {{ t('upstreamCredentials.confirmThatTheUpstreamAcceptsTokensSignedBy') }}
    </p>
    <p v-else>{{ t('upstreamCredentials.discardTheStagedKeyAndGenerateAReplacement') }}</p>
    <code>{{ confirmation.id }}</code>
  </Modal>
  <Modal
    v-else
    :visible="!restricted || !!issued"
    :allow-when-restricted="!!issued"
    :title="t('upstreamCredentials.signingCredentials')"
    :busy="busy"
    :error="error"
    wide
    @close="requestClose"
  >
    <Alert
      v-if="effectiveBlocked"
      type="warning"
      role="status"
      >{{ t('pageView.writeUnavailable') }}</Alert
    >
    <Alert
      v-if="recoveryUnknown"
      type="warning"
      role="alert"
    >
      {{ t('oneTimeRecovery.upstream') }}
      <Button
        v-if="recovered && !pendingID"
        :disabled="busy"
        @click="recoveryUnknown = false"
      >
        {{ t('oneTimeRecovery.checked') }}
      </Button>
    </Alert>
    <Alert
      v-if="recoveryError"
      type="error"
      role="alert"
    >
      {{ t('oneTimeRecovery.refreshFailed') }} {{ recoveryError }}
      <Button
        :disabled="busy"
        @click="retryRecovery"
        >{{ t('oneTimeRecovery.retryRefresh') }}</Button
      >
    </Alert>
    <div
      v-if="!effectiveRestricted"
      class="action-row"
    >
      <span>{{ upstream.name }}</span>
      <StatusText
        :status="upstream.has_active_credential ? 'success' : 'warning'"
        :text="
          upstream.has_active_credential
            ? t('upstreamCredentials.activeSigningKey')
            : t('upstreamCredentials.noActiveSigningKey')
        "
      />
      <code v-if="upstream.active_credential_id">{{ upstream.active_credential_id }}</code>
    </div>
    <p v-if="!effectiveRestricted">
      {{
        t('upstreamCredentials.verification', {
          key: 'kid',
          issuer: 'sonaops-gateway',
          audience: upstream.identifier,
        })
      }}
    </p>
    <div
      v-if="issued"
      class="secret-values"
    >
      <Alert type="warning"
        ><strong>{{ t('upstreamCredentials.thisSigningSecretIsShownOnlyOnce') }}</strong>
        {{ t('upstreamCredentials.saveItSecurelyBeforeClosing') }}</Alert
      >
      <div>
        <span>{{ t('upstreamCredentials.keyId') }}</span>
        <code class="code-block">{{ issued.id }}</code>
        <CopyButton
          :value="issued.id"
          :name="t('upstreamCredentials.keyId')"
        />
      </div>
      <div>
        <span>{{ t('upstreamCredentials.signingSecret') }}</span>
        <code class="code-block">{{ issued.secret }}</code>
        <CopyButton
          :value="issued.secret"
          :name="t('upstreamCredentials.signingSecret')"
        />
      </div>
      <div class="action-row">
        <Button @click="hideKey">{{ t('upstreamCredentials.hideSavedSecret') }}</Button>
      </div>
    </div>
    <div
      v-if="pendingID && !effectiveRestricted"
      class="action-row"
    >
      <StatusText
        status="warning"
        :text="t('upstreamCredentials.stagedKey')"
      />
      <code>{{ pendingID }}</code>
      <Button
        type="primary"
        :disabled="busy || recoveryUnknown || effectiveBlocked"
        @click="confirm('activate')"
        >{{ t('upstreamCredentials.activateKey') }}</Button
      >
      <Button
        status="danger"
        :disabled="busy || !!recoveryError || effectiveBlocked"
        @click="confirm('discard')"
        >{{ t('upstreamCredentials.discardStagedKey') }}</Button
      >
    </div>
    <div
      v-else-if="!effectiveRestricted"
      class="action-row"
    >
      <Button
        type="primary"
        :loading="busy"
        :disabled="recoveryUnknown || effectiveBlocked"
        @click="generate"
        >{{ t('upstreamCredentials.generateSigningKey') }}</Button
      >
    </div>
  </Modal>
  <Modal
    v-if="pendingSecretAction"
    allow-when-restricted
    :title="t('credentialsSafety.title')"
    :submit="t('credentialsSafety.confirm')"
    :submit-disabled="effectiveBlocked && pendingSecretAction !== 'close'"
    :busy="false"
    @close="pendingSecretAction = undefined"
    @submit="continueAfterSecret"
  >
    <p
      v-if="effectiveBlocked && pendingSecretAction !== 'close'"
      role="status"
    >
      {{ t('pageView.writeUnavailable') }}
    </p>
    <p>{{ t('credentialsSafety.signingWarning') }}</p>
  </Modal>
</template>
