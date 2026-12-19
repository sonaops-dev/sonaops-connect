<script setup lang="ts">
import { countCodePoints, sliceCodePoints, displayNameLimit } from '../../shared/src/displayText'
import StatusText from '../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../shared/src/decision'
import { ref, computed, onBeforeUnmount, watch } from 'vue'
import { Button, Input, Textarea, Select, Alert } from '@arco-design/web-vue'
import { serviceAuthOptions } from './servicePresentation'
import WorkspaceDrawer from '../../shared/src/WorkspaceDrawer.vue'
import PageRefreshNotice from '../../shared/src/PageRefreshNotice.vue'
import PageSkeleton from '../../shared/src/PageSkeleton.vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import Modal from '../../shared/src/Modal.vue'
import { timestamp, uiMessage } from '../../shared/src/api'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin, type AuthProfile } from './consoleAPI'
import { t } from '../../shared/src/locale'
const props = defineProps<{ serviceId: string; blocked?: boolean; restricted?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const path = 'services/' + props.serviceId + '/auth-profiles'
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
const kinds = computed(() => [
  ...serviceAuthOptions().filter((option) => !['none', 'signed_identity'].includes(option.value)),
  { value: 'client_certificate', label: t('serviceAuth.clientCertificateProfile') },
])
const fieldLabels = computed<Record<string, string>>(() => ({
  username: t('serviceAuth.username'),
  password: t('accountSecurity.password'),
  client_id: t('managementClients.clientId'),
  client_secret: t('managementClients.clientSecret'),
  certificate_pem: t('serviceAuth.certificate'),
  private_key_pem: t('serviceAuth.privateKey'),
  token: t('debugPanel.bearerToken'),
  value: 'API Key',
}))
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
watch(data, (profiles, previous) => {
  if (!previous.length && profiles.length && !hasWork() && !selectedID.value)
    selectedID.value = profiles[0].id
  if (!hasCredentialInput() && !pending.value)
    selectedBaseline.value = JSON.stringify(selected.value) ?? ''
})
function hasWork() {
  return !!name.value.trim() || kind.value !== initialKind.value || hasCredentialInput()
}
function isBusy() {
  return saving.value
}
async function canLeave() {
  return !saving.value && (!hasWork() || (await confirmDiscard(t('profileDraft.discard'))))
}
defineExpose({ canLeave, hasWork, isBusy })
async function close() {
  if (await canLeave()) emit('close')
}
async function selectProfile(value: unknown) {
  if (typeof value !== 'string' || value === selectedID.value) return
  if (hasCredentialInput() && !(await confirmDiscard(t('profileDraft.discardCredential')))) {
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
    ? t('serviceAuth.disableProfile')
    : pending.value?.action === 'activate'
      ? t('serviceAuth.activate')
      : t('serviceAuth.revoke'),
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
          ? [
              {
                id: selected.value.pending_credential_id,
                state: 'pending',
                expires: selected.value.pending_expires_at,
              },
            ]
          : []),
        ...(selected.value.active_credential_id
          ? [
              {
                id: selected.value.active_credential_id,
                state: 'active',
                expires: selected.value.active_expires_at,
              },
            ]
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
async function create() {
  if (writeBlocked.value) return
  if (hasCredentialInput() && !(await confirmDiscard(t('profileDraft.discardCredential')))) return
  return run(async () => {
    const result = await admin.send<AuthProfile>(path, 'POST', {
      name: name.value,
      kind: kind.value,
    })
    name.value = ''
    message.value = ''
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
      message.value = t('serviceAuth.saved')
    } finally {
      fields.value = {}
    }
  })
  if (actionError.value) message.value = t('profileDraft.secretCleared')
}
async function enable() {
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
async function confirmControl() {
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
  <WorkspaceDrawer
    :visible="!restricted"
    :title="t('serviceAuth.profiles')"
    width="min(600px, 100vw)"
    :busy="saving"
    @cancel="close"
  >
    <PageRefreshNotice :disabled="saving" />
    <PageSkeleton v-if="status === 'initial-loading'" />
    <Alert
      v-else-if="error"
      type="error"
      role="alert"
    >
      {{ uiMessage(error) }}
      <Button
        :loading="busy"
        :disabled="saving"
        @click="refresh"
        >{{ t('oneTimeRecovery.retryRefresh') }}</Button
      >
    </Alert>
    <Alert
      v-else-if="writeBlocked && !busy"
      type="warning"
      role="status"
    >
      {{
        t(
          selectionChanged && status === 'ready'
            ? 'pageView.recordChanged'
            : 'pageView.writeUnavailable',
        )
      }}
    </Alert>
    <div
      v-show="!childRestricted"
      class="profile-body"
    >
      <div
        v-if="data.length"
        class="profile-picker"
      >
        <span>{{ t('serviceAuth.profile') }}</span>
        <Select
          :key="selectKey"
          :model-value="selected?.id ?? ''"
          :disabled="saving || writeBlocked"
          :placeholder="t('serviceAuth.createProfile')"
          @change="selectProfile"
          :options="
            data.map((p) => ({
              value: p.id,
              label: p.name + ' · ' + kinds.find((k) => k.value === p.kind)?.label,
            }))
          "
          :aria-label="t('serviceAuth.profile')"
        />
        <Button
          v-if="selected"
          :disabled="saving || writeBlocked"
          @click="selectProfile('')"
          >{{ t('serviceAuth.createProfile') }}</Button
        >
      </div>
      <template v-if="!selected">
        <h3>{{ t('serviceAuth.createProfile') }}</h3>
        <label
          >{{ t('common.name')
          }}<Input
            v-model="name"
            :disabled="saving"
            :max-length="displayNameLimit"
            :word-length="countCodePoints"
            :word-slice="sliceCodePoints"
            :placeholder="t('forms.enterValue', { field: t('common.name') })"
            :input-attrs="{ 'aria-label': t('common.name') }"
        /></label>
        <div class="control-field">
          {{ t('serviceAuth.kind')
          }}<Select
            v-model="kind"
            :disabled="saving"
            :options="kinds"
            :aria-label="t('serviceAuth.kind')"
          />
        </div>
      </template>
      <template v-else>
        <div class="profile-line">
          <StatusText
            :status="selected.enabled ? 'success' : 'normal'"
            :text="t(selected.enabled ? 'common.enabled' : 'common.disabled')"
          />
          <CopyButton
            :name="t('serviceAuth.profileId')"
            :value="selected.id"
          />
          <Button
            type="text"
            :status="selected.enabled ? 'danger' : 'normal'"
            :disabled="saving || writeBlocked"
            @click="selected.enabled ? requestControl('disable') : enable()"
            >{{
              t(selected.enabled ? 'serviceAuth.disableProfile' : 'serviceAuth.enableProfile')
            }}</Button
          >
        </div>
        <div
          v-for="credential in credentials"
          :key="credential.id"
          class="profile-line"
        >
          <StatusText
            :status="credential.state === 'pending' ? 'warning' : 'success'"
            :text="
              t(credential.state === 'pending' ? 'serviceAuth.staged' : 'credentialsDialog.active')
            "
          />
          <template v-if="credential.expires"
            ><span
              >{{ t('credentialUsage.certificate') }} · {{ timestamp(credential.expires) }}</span
            ><StatusText
              v-if="Date.parse(credential.expires) - Date.now() <= 2592000000"
              :status="Date.parse(credential.expires) <= Date.now() ? 'danger' : 'warning'"
              :text="
                t(
                  Date.parse(credential.expires) <= Date.now()
                    ? 'managementClients.expired'
                    : 'credentialUsage.expiring',
                )
              "
          /></template>
          <CopyButton
            :name="t('audit.credentialId')"
            :value="credential.id"
          />
          <Button
            v-if="credential.state === 'pending'"
            type="text"
            :disabled="saving || writeBlocked"
            @click="requestControl('activate', credential.id)"
            >{{ t('serviceAuth.activate') }}</Button
          >
          <Button
            type="text"
            status="danger"
            :disabled="saving || writeBlocked"
            @click="requestControl('revoke', credential.id)"
            >{{ t('serviceAuth.revoke') }}</Button
          >
        </div>
        <h3>{{ t('serviceAuth.newSecret') }}</h3>
        <p class="muted">{{ t('serviceAuth.secretHelp') }}</p>
        <label
          v-for="field in fieldNames"
          :key="field"
        >
          {{ fieldLabels[field] }}
          <Textarea
            v-if="field.endsWith('_pem')"
            v-model="fields[field]"
            :disabled="saving"
            :textarea-attrs="{
              'aria-label': fieldLabels[field],
              autocomplete: 'off',
              spellcheck: false,
            }"
            :auto-size="{ minRows: 4, maxRows: 8 }"
          />
          <Input
            v-else
            v-model="fields[field]"
            :disabled="saving"
            :input-attrs="{
              'aria-label': fieldLabels[field],
              type: ['username', 'client_id'].includes(field) ? 'text' : 'password',
              autocomplete: 'off',
              spellcheck: false,
            }"
          />
        </label>
        <label v-if="selected.kind === 'client_certificate'"
          >{{ t('serviceAuth.ca') }}
          <Textarea
            v-model="fields.ca_pem"
            :disabled="saving"
            :textarea-attrs="{ 'aria-label': t('serviceAuth.ca'), autocomplete: 'off' }"
        /></label>
        <p
          v-if="message"
          role="status"
        >
          {{ message }}
        </p>
      </template>
      <Alert
        v-if="actionError && !pending"
        type="error"
        role="alert"
        >{{ uiMessage(actionError) }}</Alert
      >
    </div>
    <template #footer>
      <Button
        :disabled="saving"
        @click="close"
        >{{ t('common.close') }}</Button
      >
      <Button
        v-if="!childRestricted && !selected"
        type="primary"
        :loading="saving"
        :disabled="!name.trim() || writeBlocked"
        @click="create"
        >{{ t('serviceAuth.createProfile') }}</Button
      >
      <Button
        v-else-if="!childRestricted && selected"
        type="primary"
        :loading="saving && !pending"
        :disabled="saving || writeBlocked || fieldNames.some((f) => !fields[f])"
        @click="stage"
        >{{ t('serviceAuth.addVersion') }}</Button
      >
    </template>
  </WorkspaceDrawer>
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
      {{ pending.profileName }}
      <CopyButton
        :value="pending.profileId"
        :name="t('serviceAuth.profileId')"
      />
    </p>
    <p v-if="pending.credentialId">
      {{
        t(
          pending.credentialId === selected?.pending_credential_id
            ? 'serviceAuth.staged'
            : 'credentialsDialog.active',
        )
      }}
      <CopyButton
        :value="pending.credentialId"
        :name="t('audit.credentialId')"
      />
    </p>
  </Modal>
</template>
<style scoped>
.profile-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
}
.profile-body h3:not(:first-child) {
  border-block-start: 1px solid var(--line);
  padding-top: 20px;
}
.profile-picker,
.profile-line {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
}
.profile-picker > span:first-child {
  width: 100%;
  color: var(--color-text-2);
}
.profile-picker :deep(.arco-select-view) {
  flex: 1 1 220px;
  min-width: 0;
}
.profile-line .copy-button {
  margin-inline-end: auto;
}
.profile-body p {
  line-height: 22px;
}
</style>
