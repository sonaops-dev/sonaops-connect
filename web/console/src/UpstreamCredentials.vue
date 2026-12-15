<script setup lang="ts">
import { Alert, Button, Tag } from '@arco-design/web-vue'
import { computed, ref } from 'vue'
import { useAction } from '../../shared/src/pageData'
import Modal from '../../shared/src/Modal.vue'
import { admin } from './consoleAPI'
import type { Upstream, UpstreamCredential } from './consoleAPI'

type SigningUpstream = Pick<Upstream, 'id' | 'name' | 'identifier' | 'has_active_credential' | 'active_credential_id' | 'pending_credential_id'>
const props = defineProps<{ upstream: SigningUpstream; initialKey?: UpstreamCredential }>()
const emit = defineEmits<{ close: []; changed: []; 'hide-key': [] }>()
const issued = ref(props.initialKey)
const confirmation = ref<{ action: 'activate' | 'discard'; id: string }>()
const pendingID = computed(() => props.upstream.pending_credential_id ?? issued.value?.id)
const { busy, error, run } = useAction()

const path = computed(() => 'upstreams/' + props.upstream.id + '/credentials')

function generate() {
  return run(async () => {
    issued.value = await admin.send<UpstreamCredential>(path.value, 'POST', {})
    emit('changed')
  })
}

function hideKey() {
  issued.value = undefined
  emit('hide-key')
}

function confirm(action: 'activate' | 'discard') {
  const id = pendingID.value
  if (!id) return
  error.value = ''
  hideKey()
  confirmation.value = { action, id }
}

function apply() {
  const pending = confirmation.value
  if (!pending) return
  return run(async () => {
    await admin.send(path.value + '/' + pending.id + '/' + pending.action, 'POST', {})
    confirmation.value = undefined
    emit('changed')
  }, pending.action === 'activate' ? 'Signing key activated' : 'Staged signing key discarded')
}
</script>

<template>
  <Modal
    v-if="confirmation"
    :title="confirmation.action === 'activate' ? 'Activate signing key' : 'Discard staged signing key'"
    :submit="confirmation.action === 'activate' ? 'Confirm activation' : 'Confirm discard'"
    :busy="busy"
    :error="error"
    @close="confirmation = undefined"
    @submit="apply"
  >
    <p v-if="confirmation.action === 'activate'">
      Confirm that the upstream accepts tokens signed by the staged key. Keep the previous key available
      at the upstream until tokens it signed expire.
    </p>
    <p v-else>Discard the staged key and generate a replacement when ready.</p>
    <code>{{ confirmation.id }}</code>
  </Modal>
  <Modal v-else title="Signing credentials" :busy="busy" :error="error" wide @close="emit('close')">
    <div class="action-row">
      <strong>{{ upstream.name }}</strong>
      <Tag :color="upstream.has_active_credential ? 'green' : 'orange'">{{ upstream.has_active_credential ? 'Active signing key' : 'No active signing key' }}</Tag>
      <code v-if="upstream.active_credential_id">{{ upstream.active_credential_id }}</code>
    </div>
    <p>
      Configure the upstream to look up the key by <code>kid</code> and decode the base64url secret
      before HS256 verification. Require issuer <code>sonaops-gateway</code>, audience
      <code>{{ upstream.identifier }}</code>, and a current expiry.
    </p>
    <div v-if="issued" class="secret-values">
      <Alert type="warning"><strong>This signing secret is shown only once.</strong> Save it securely before closing.</Alert>
      <label>Key ID<code class="code-block">{{ issued.id }}</code></label>
      <label>Signing secret<code class="code-block">{{ issued.secret }}</code></label>
      <div class="action-row"><Button @click="hideKey">Hide saved secret</Button></div>
    </div>
    <div v-if="pendingID" class="action-row">
      <Tag color="orange">Staged key</Tag>
      <code>{{ pendingID }}</code>
      <Button type="primary" :disabled="busy" @click="confirm('activate')">Activate key</Button>
      <Button status="danger" :disabled="busy" @click="confirm('discard')">Discard staged key</Button>
    </div>
    <div v-else class="action-row">
      <Button type="primary" :loading="busy" @click="generate">Generate signing key</Button>
    </div>
  </Modal>
</template>
