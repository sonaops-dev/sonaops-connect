<script setup lang="ts">
import { ref, computed, onBeforeUnmount, watch } from 'vue'
import { Button, Input, Textarea, Select, Alert, Badge } from '@arco-design/web-vue'
import Modal from '../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin, type AuthProfile } from './consoleAPI'
import { t } from '../../shared/src/locale'
const props = defineProps<{ upstreamId: string; blocked?: boolean; restricted?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const path = 'upstreams/' + props.upstreamId + '/auth-profiles'
const { data, busy, error, status, refresh } = usePageData(() => admin.list<AuthProfile>(path), [])
const childRestricted = computed(() => !['ready', 'refreshing', 'stale'].includes(status.value))
const writeBlocked = computed(
  () => props.blocked || status.value !== 'ready' || selectionChanged.value,
)
const { busy: saving, error: actionError, run } = useAction()
const name = ref(''),
  kind = ref('basic'),
  selectedID = ref(''),
  message = ref('')
const selected = computed(() => data.value.find((p) => p.id === selectedID.value))
const fields = ref<Record<string, string>>({})
const initialKind = ref('basic')
const selectedBaseline = ref('')
const selectionChanged = computed(
  () =>
    !!selectedBaseline.value &&
    (hasCredentialInput() || !!pending.value) &&
    (!selected.value || JSON.stringify(selected.value) !== selectedBaseline.value),
)
const selectKey = ref(0)
function hasCredentialInput() {
  return Object.values(fields.value).some((value) => value.length > 0)
}
watch(data, () => {
  if (!hasCredentialInput() && !pending.value)
    selectedBaseline.value = JSON.stringify(selected.value) ?? ''
})
function hasWork() {
  return !!name.value.trim() || kind.value !== initialKind.value || hasCredentialInput()
}
function isBusy() {
  return saving.value
}
function canLeave() {
  return !saving.value && (!hasWork() || window.confirm(t('profileDraft.discard')))
}
defineExpose({ canLeave, hasWork, isBusy })
function close() {
  if (canLeave()) emit('close')
}
function selectProfile(value: unknown) {
  if (typeof value !== 'string' || value === selectedID.value) return
  if (hasCredentialInput() && !window.confirm(t('profileDraft.discardCredential'))) {
    selectKey.value++
    return
  }
  selectedID.value = value
  selectedBaseline.value = JSON.stringify(data.value.find((item) => item.id === value)) ?? ''
  fields.value = {}
  message.value = ''
}
const pending = ref<{
  action: 'disable' | 'activate' | 'revoke'
  profileId: string
  profileName: string
  credentialId?: string
}>()
const confirmationTitle = computed(() =>
  pending.value?.action === 'disable'
    ? t('backendAuth.disableProfile')
    : pending.value?.action === 'activate'
      ? t('backendAuth.activate')
      : t('backendAuth.revoke'),
)
const confirmationDetail = computed(() =>
  pending.value?.action === 'disable'
    ? t('profileConfirm.authDisable')
    : pending.value?.action === 'activate'
      ? t('profileConfirm.authActivate')
      : t('profileConfirm.authRevoke'),
)
const credentials = computed(() =>
  selected.value
    ? [
        ...(selected.value.pending_credential_id
          ? [{ id: selected.value.pending_credential_id, state: 'pending' }]
          : []),
        ...(selected.value.active_credential_id
          ? [{ id: selected.value.active_credential_id, state: 'active' }]
          : []),
      ]
    : [],
)
const fieldNames = computed(() =>
  selected.value?.kind === 'basic'
    ? ['username', 'password']
    : selected.value?.kind === 'oauth2_client_credentials'
      ? ['client_id', 'client_secret']
      : selected.value?.kind === 'client_certificate'
        ? ['certificate_pem', 'private_key_pem']
        : selected.value?.kind === 'bearer'
          ? ['token']
          : ['value'],
)
onBeforeUnmount(() => {
  fields.value = {}
})
function create() {
  if (writeBlocked.value) return
  if (hasCredentialInput() && !window.confirm(t('profileDraft.discardCredential'))) return
  return run(async () => {
    const result = await admin.send<AuthProfile>(path, 'POST', {
      name: name.value,
      kind: kind.value,
    })
    name.value = ''
    initialKind.value = kind.value
    fields.value = {}
    await refresh()
    selectedID.value = result.id
    selectedBaseline.value = JSON.stringify(data.value.find((item) => item.id === result.id)) ?? ''
  })
}
async function stage() {
  if (writeBlocked.value) return
  const profile = selected.value
  if (!profile) return
  message.value = ''
  await run(async () => {
    try {
      await admin.send(path + '/' + profile.id + '/credentials', 'POST', {
        secret: { ...fields.value },
      })
      fields.value = {}
      await refresh()
      message.value = t('backendAuth.saved')
    } finally {
      fields.value = {}
    }
  })
  if (actionError.value) message.value = t('profileDraft.secretCleared')
}
function enable() {
  if (writeBlocked.value) return
  const p = selected.value
  if (!p) return
  return run(async () => {
    await admin.send(path + '/' + p.id, 'PATCH', { enabled: !p.enabled })
    await refresh()
  })
}
function requestControl(action: 'disable' | 'activate' | 'revoke', credentialId?: string) {
  if (writeBlocked.value) return
  const profile = selected.value
  if (!profile) return
  selectedBaseline.value = JSON.stringify(profile)
  actionError.value = ''
  pending.value = { action, profileId: profile.id, profileName: profile.name, credentialId }
}
function confirmControl() {
  if (writeBlocked.value) return
  const action = pending.value
  if (!action) return
  return run(async () => {
    if (action.action === 'disable')
      await admin.send(path + '/' + action.profileId, 'PATCH', { enabled: false })
    else
      await admin.send(
        path + '/' + action.profileId + '/credentials/' + action.credentialId + '/' + action.action,
        'POST',
        {},
      )
    pending.value = undefined
    await refresh()
  })
}
</script>
<template>
  <Modal
    :visible="!restricted"
    :title="t('backendAuth.profiles')"
    :busy="saving"
    :error="actionError || error"
    @close="close"
  >
    <Alert
      v-if="writeBlocked"
      type="warning"
      role="status"
      >{{
        t(
          selectionChanged && status === 'ready'
            ? 'pageView.recordChanged'
            : 'pageView.writeUnavailable',
        )
      }}</Alert
    >
    <div v-show="!childRestricted">
      <Alert>{{ t('backendAuth.secretHelp') }}</Alert>
      <div class="form-grid">
        <label
          >{{ t('common.name')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('common.name') })"
            v-model="name"
            :disabled="saving"
            :input-attrs="{ 'aria-label': t('common.name') }"
        /></label>
        <div>
          <span>{{ t('backendAuth.kind') }}</span
          ><Select
            v-model="kind"
            :disabled="saving"
            :options="[
              'basic',
              'bearer',
              'api_key',
              'oauth2_client_credentials',
              'client_certificate',
            ]"
            :aria-label="t('backendAuth.kind')"
          />
        </div>
      </div>
      <Button
        :disabled="!name || saving || writeBlocked"
        @click="create"
        >{{ t('backendAuth.createProfile') }}</Button
      >
      <div>
        <span>{{ t('backendAuth.profile') }}</span
        ><Select
          :key="selectKey"
          :model-value="selectedID"
          :disabled="saving || writeBlocked"
          @change="selectProfile"
          :options="data.map((p) => ({ value: p.id, label: p.name + ' · ' + p.kind }))"
          :aria-label="t('backendAuth.profile')"
        />
      </div>
      <template v-if="selected"
        ><p>
          <code>{{ selected.id }}</code>
          <Badge
            :status="selected.enabled ? 'success' : 'normal'"
            :text="selected.enabled ? t('common.enabled') : t('common.disabled')"
          />
        </p>
        <Button
          :status="selected.enabled ? 'danger' : 'normal'"
          :disabled="saving"
          @click="selected.enabled ? requestControl('disable') : enable()"
          >{{
            selected.enabled ? t('backendAuth.disableProfile') : t('backendAuth.enableProfile')
          }}</Button
        >
        <div
          v-for="field in fieldNames"
          :key="field"
        >
          <label
            >{{ field
            }}<Textarea
              :placeholder="t('forms.enterText')"
              v-if="field.endsWith('_pem')"
              v-model="fields[field]"
              :disabled="saving"
              :textarea-attrs="{ 'aria-label': field, autocomplete: 'off', spellcheck: false }"
              :auto-size="{ minRows: 4, maxRows: 8 }" /><Input
              :placeholder="t('forms.enterText')"
              v-else
              v-model="fields[field]"
              :disabled="saving"
              :input-attrs="{
                'aria-label': field,
                type: ['username', 'client_id'].includes(field) ? 'text' : 'password',
                autocomplete: 'off',
                spellcheck: false,
              }"
          /></label>
        </div>
        <label v-if="selected.kind === 'client_certificate'"
          >ca_pem (optional)<Textarea
            :placeholder="t('forms.enterText')"
            v-model="fields.ca_pem"
            :disabled="saving"
            :textarea-attrs="{ 'aria-label': 'ca_pem', autocomplete: 'off' }" /></label
        ><Button
          :loading="saving"
          :disabled="writeBlocked || fieldNames.some((f) => !fields[f])"
          @click="stage"
          >{{ t('backendAuth.addVersion') }}</Button
        >
        <p
          v-if="message"
          role="status"
        >
          {{ message }}
        </p>
        <section
          v-for="credential in credentials"
          :key="credential.id"
          class="action-row"
        >
          <code>{{ credential.id }}</code
          ><Badge
            :status="'normal'"
            :text="credential.state"
          /><Button
            v-if="credential.state === 'pending'"
            :disabled="saving || writeBlocked"
            @click="requestControl('activate', credential.id)"
            >{{ t('backendAuth.activate') }}</Button
          ><Button
            status="danger"
            :disabled="saving || writeBlocked"
            @click="requestControl('revoke', credential.id)"
            >{{ t('backendAuth.revoke') }}</Button
          >
        </section></template
      >
    </div>
    <template #actions>
      <Button
        v-if="status !== 'ready'"
        :disabled="busy || saving"
        @click="refresh"
        >{{ t('oneTimeRecovery.retryRefresh') }}</Button
      >
    </template>
  </Modal>
  <Modal
    v-if="pending"
    :visible="!restricted && !childRestricted"
    :title="confirmationTitle"
    :submit="confirmationTitle"
    :busy="saving"
    :submit-disabled="writeBlocked"
    :error="actionError"
    @close="pending = undefined"
    @submit="confirmControl"
  >
    <p>{{ confirmationDetail }}</p>
    <p>
      {{ pending.profileName }} · <code>{{ pending.profileId }}</code>
    </p>
    <p v-if="pending.credentialId">
      <code>{{ pending.credentialId }}</code>
    </p>
  </Modal>
</template>
