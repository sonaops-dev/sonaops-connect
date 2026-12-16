<script setup lang="ts">
import { t } from '../../shared/src/locale'
import { Alert, Button, Tag } from '@arco-design/web-vue'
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
const props = defineProps<{ upstream: SigningUpstream; initialKey?: UpstreamCredential }>()
const emit = defineEmits<{ close: []; changed: []; 'hide-key': [] }>()
const issued = ref(props.initialKey)
const confirmation = ref<{ action: 'activate' | 'discard'; id: string }>()
const recovered = ref<Upstream>()
const recoveryUnknown = ref(false)
const recoveryError = ref('')
const pendingID = computed(() =>
  recovered.value
    ? recovered.value.pending_credential_id
    : (props.upstream.pending_credential_id ?? issued.value?.id),
)
const { busy, error, run } = useAction()
const pendingSecretAction = ref<'close' | 'activate' | 'discard'>()
function canLeave() {
  return !busy.value && (!issued.value || window.confirm(t('credentialsSafety.signingWarning')))
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (busy.value || issued.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))

const path = computed(() => 'upstreams/' + props.upstream.id + '/credentials')

function generate() {
  if (recoveryUnknown.value) return
  return run(async () => {
    try {
      issued.value = await admin.send<UpstreamCredential>(path.value, 'POST', {})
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
async function refreshRecovery() {
  recoveryError.value = ''
  try {
    const rows = await admin.list<Upstream>('upstreams')
    const current = rows.find((row) => row.id === props.upstream.id)
    if (!current) throw new Error(t('oneTimeRecovery.upstreamMissing'))
    recovered.value = current
    emit('changed')
  } catch (err) {
    recovered.value = undefined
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
  const id = pendingID.value
  pendingSecretAction.value = undefined
  hideKey()
  if (action === 'close') emit('close')
  else if (action && id) confirmation.value = { action, id }
}

function apply() {
  const pending = confirmation.value
  if (!pending) return
  return run(
    async () => {
      await admin.send(path.value + '/' + pending.id + '/' + pending.action, 'POST', {})
      confirmation.value = undefined
      emit('changed')
      if (recoveryUnknown.value) await refreshRecovery()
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
    :error="error"
    @close="confirmation = undefined"
    @submit="apply"
  >
    <p v-if="confirmation.action === 'activate'">
      {{ t('upstreamCredentials.confirmThatTheUpstreamAcceptsTokensSignedBy') }}
    </p>
    <p v-else>{{ t('upstreamCredentials.discardTheStagedKeyAndGenerateAReplacement') }}</p>
    <code>{{ confirmation.id }}</code>
  </Modal>
  <Modal
    v-else
    :title="t('upstreamCredentials.signingCredentials')"
    :busy="busy"
    :error="error"
    wide
    @close="requestClose"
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
    <div class="action-row">
      <strong>{{ upstream.name }}</strong>
      <Tag :color="upstream.has_active_credential ? 'green' : 'orange'">{{
        upstream.has_active_credential
          ? t('upstreamCredentials.activeSigningKey')
          : t('upstreamCredentials.noActiveSigningKey')
      }}</Tag>
      <code v-if="upstream.active_credential_id">{{ upstream.active_credential_id }}</code>
    </div>
    <p>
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
      v-if="pendingID"
      class="action-row"
    >
      <Tag color="orange">{{ t('upstreamCredentials.stagedKey') }}</Tag>
      <code>{{ pendingID }}</code>
      <Button
        type="primary"
        :disabled="busy || recoveryUnknown"
        @click="confirm('activate')"
        >{{ t('upstreamCredentials.activateKey') }}</Button
      >
      <Button
        status="danger"
        :disabled="busy || !!recoveryError"
        @click="confirm('discard')"
        >{{ t('upstreamCredentials.discardStagedKey') }}</Button
      >
    </div>
    <div
      v-else
      class="action-row"
    >
      <Button
        type="primary"
        :loading="busy"
        :disabled="recoveryUnknown"
        @click="generate"
        >{{ t('upstreamCredentials.generateSigningKey') }}</Button
      >
    </div>
  </Modal>
  <Modal
    v-if="pendingSecretAction"
    :title="t('credentialsSafety.title')"
    :submit="t('credentialsSafety.confirm')"
    :busy="false"
    @close="pendingSecretAction = undefined"
    @submit="continueAfterSecret"
  >
    <p>{{ t('credentialsSafety.signingWarning') }}</p>
  </Modal>
</template>
