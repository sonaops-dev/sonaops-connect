<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../shared/src/decision'
import { Alert, Button, Input, InputNumber } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import { timestamp, uiMessage } from '../../shared/src/api'
import WorkspaceDrawer from '../../shared/src/WorkspaceDrawer.vue'
import PageRefreshNotice from '../../shared/src/PageRefreshNotice.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import PageSkeleton from '../../shared/src/PageSkeleton.vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import Modal from '../../shared/src/Modal.vue'
import { t } from '../../shared/src/locale'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin, type InboundWebhookProfile } from './consoleAPI'

function credentialState(state: string) {
  switch (state) {
    case 'pending':
      return t('backendAuth.staged')
    case 'active':
      return t('credentialsDialog.active')
    case 'retiring':
      return t('backendAuth.retiring')
    case 'revoked':
      return t('managementClients.revoked')
    default:
      return state
  }
}
const props = defineProps<{
  upstreamId: string
  canWrite: boolean
  canRotate: boolean
  blocked?: boolean
  restricted?: boolean
}>()
const emit = defineEmits<{ close: [] }>()
const path = `upstreams/${props.upstreamId}/webhook-profiles`
const {
  data: profiles,
  refresh,
  error: loadError,
  busy: loading,
  status,
} = usePageData(() => admin.list<InboundWebhookProfile>(path), [])
const { busy, error, run } = useAction()
const name = ref('')
const key = ref('')
const selected = ref('')
const secret = ref('')
const overlap = ref(300)
const stageMessage = ref('')
const profileBaseline = ref('')
const childRestricted = computed(() => !['ready', 'refreshing', 'stale'].includes(status.value))
const profileChanged = computed(() => {
  const id = pending.value?.profileId || selected.value
  const current = profiles.value.find((item) => item.id === id)
  return (
    !!profileBaseline.value &&
    (!!secret.value || !!pending.value) &&
    (!current || JSON.stringify(current) !== profileBaseline.value)
  )
})
const writeBlocked = computed(
  () => props.blocked || status.value !== 'ready' || profileChanged.value,
)
watch(profiles, () => {
  if (!secret.value && !pending.value)
    profileBaseline.value =
      JSON.stringify(profiles.value.find((item) => item.id === selected.value)) ?? ''
})
function hasWork() {
  return !!name.value || !!key.value || !!secret.value || overlap.value !== 300
}
function isBusy() {
  return busy.value
}
async function canLeave() {
  return !busy.value && (!hasWork() || (await confirmDiscard(t('profileDraft.discard'))))
}
defineExpose({ canLeave, hasWork, isBusy })
async function close() {
  if (await canLeave()) emit('close')
}
const pending = ref<{
  action: 'disable' | 'activate' | 'revoke'
  profileId: string
  profileName: string
  profileKey: string
  credentialId?: string
  overlapSeconds?: number
}>()
const confirmationTitle = computed(() =>
  pending.value?.action === 'disable'
    ? t('workspace.webhook.disable')
    : pending.value?.action === 'activate'
      ? t('workspace.webhook.activate')
      : t('workspace.webhook.revoke'),
)
const confirmationDetail = computed(() =>
  pending.value?.action === 'disable'
    ? t('profileConfirm.webhookDisable')
    : pending.value?.action === 'activate'
      ? t('profileConfirm.webhookActivate')
      : t('profileConfirm.webhookRevoke'),
)

async function selectProfile(id: string) {
  if (
    id !== selected.value &&
    secret.value &&
    !(await confirmDiscard(t('profileDraft.discardCredential')))
  )
    return
  selected.value = id
  profileBaseline.value = JSON.stringify(profiles.value.find((item) => item.id === id)) ?? ''
  secret.value = ''
  stageMessage.value = ''
}

async function create() {
  if (writeBlocked.value) return
  await run(async () => {
    await admin.send(path, 'POST', { name: name.value.trim(), key: key.value.trim() })
    name.value = ''
    key.value = ''
    await refresh()
  })
}

async function stage(profile: string) {
  if (writeBlocked.value) return
  const value = secret.value
  secret.value = ''
  stageMessage.value = ''
  await run(async () => {
    await admin.send(`${path}/${profile}/credentials`, 'POST', { secret: value })
    selected.value = ''
    await refresh()
  })
  if (error.value) stageMessage.value = t('profileDraft.secretCleared')
}

async function toggle(profile: InboundWebhookProfile) {
  if (writeBlocked.value) return
  await run(async () => {
    await admin.send(`${path}/${profile.id}`, 'PATCH', { enabled: !profile.enabled })
    await refresh()
  })
}
function requestControl(
  profile: InboundWebhookProfile,
  action: 'disable' | 'activate' | 'revoke',
  credentialId?: string,
) {
  if (writeBlocked.value) return
  profileBaseline.value = JSON.stringify(profile)
  error.value = ''
  pending.value = {
    action,
    profileId: profile.id,
    profileName: profile.name,
    profileKey: profile.key,
    credentialId,
    overlapSeconds: action === 'activate' ? overlap.value : undefined,
  }
}
async function confirmControl() {
  if (writeBlocked.value) return
  const action = pending.value
  if (!action) return
  await run(async () => {
    if (action.action === 'disable')
      await admin.send(`${path}/${action.profileId}`, 'PATCH', { enabled: false })
    else
      await admin.send(
        `${path}/${action.profileId}/credentials/${action.credentialId}/${action.action}`,
        'POST',
        action.action === 'activate' ? { overlap_seconds: action.overlapSeconds } : {},
      )
    pending.value = undefined
    if (action.action === 'activate') overlap.value = 300
    await refresh()
  })
}
</script>

<template>
  <WorkspaceDrawer
    :visible="!restricted"
    :title="t('workspace.webhook.profiles')"
    :busy="busy"
    width="min(640px, 100vw)"
    @cancel="close"
  >
    <PageRefreshNotice :disabled="busy" />
    <PageSkeleton v-if="status === 'initial-loading'" />
    <Alert
      v-else-if="loadError || (error && !pending)"
      type="error"
      role="alert"
      >{{ uiMessage(loadError || error) }}</Alert
    >
    <p
      v-else-if="writeBlocked && !loading"
      role="status"
    >
      {{
        t(
          profileChanged && status === 'ready'
            ? 'pageView.recordChanged'
            : 'pageView.writeUnavailable',
        )
      }}
    </p>
    <div
      v-show="!childRestricted"
      class="profiles"
    >
      <div
        v-if="canWrite"
        class="form-grid"
      >
        <label
          >{{ t('common.name')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('common.name') })"
            v-model.trim="name"
            :disabled="busy"
            :max-length="120"
        /></label>
        <label
          >{{ t('workspace.webhook.key')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('workspace.webhook.key') })"
            v-model.trim="key"
            :disabled="busy"
            :max-length="80"
        /></label>
        <Button
          type="primary"
          class="full create-profile"
          html-type="button"
          :disabled="busy || writeBlocked || !name || !key"
          @click="create"
        >
          {{ t('workspace.webhook.addProfile') }}
        </Button>
      </div>
      <EmptyState v-if="!canWrite && !profiles.length" />
      <section
        v-for="profile in profiles"
        :key="profile.id"
      >
        <div class="action-row">
          <h3>{{ profile.name }}</h3>
          <code class="muted">{{ profile.key }}</code>
          <CopyButton
            :name="t('backendAuth.profileId')"
            :value="profile.id"
          />
          <StatusText
            :status="profile.enabled ? 'success' : 'normal'"
            :text="t(profile.enabled ? 'common.enabled' : 'common.disabled')"
          />
        </div>
        <div
          class="action-row"
          v-if="canRotate"
        >
          <Button
            html-type="button"
            :disabled="busy || writeBlocked"
            @click="profile.enabled ? requestControl(profile, 'disable') : toggle(profile)"
          >
            {{ t(profile.enabled ? 'workspace.webhook.disable' : 'workspace.webhook.enable') }}
          </Button>
          <Button
            v-if="
              selected !== profile.id &&
              !profile.versions.some((version) => version.state === 'pending')
            "
            html-type="button"
            :disabled="busy || writeBlocked"
            @click="selectProfile(profile.id)"
          >
            {{ t('workspace.webhook.stage') }}
          </Button>
        </div>
        <div
          v-if="canRotate && selected === profile.id"
          class="profile-secret"
        >
          <label
            >{{ t('workspace.webhook.secret')
            }}<Input
              :placeholder="t('forms.enterValue', { field: t('workspace.webhook.secret') })"
              v-model="secret"
              :disabled="busy"
              type="password"
              :input-attrs="{ autocomplete: 'off' }"
          /></label>
          <p
            v-if="stageMessage"
            role="status"
          >
            {{ stageMessage }}
          </p>
          <Button
            html-type="button"
            :disabled="busy || writeBlocked || !secret"
            @click="stage(profile.id)"
          >
            {{ t('workspace.webhook.stage') }}
          </Button>
        </div>
        <label v-if="canRotate && profile.versions.some((version) => version.state === 'pending')">
          {{ t('workspace.webhook.overlap') }}
          <InputNumber
            :placeholder="t('forms.enterNumber')"
            v-model="overlap"
            :disabled="busy"
            :precision="0"
            :min="0"
            :max="3600"
          />
        </label>
        <ul v-if="profile.versions.length">
          <li
            v-for="version in profile.versions"
            :key="version.id"
            class="action-row"
          >
            <StatusText
              :status="
                version.state === 'active'
                  ? 'success'
                  : version.state === 'pending'
                    ? 'warning'
                    : 'normal'
              "
              :text="credentialState(version.state)"
            />
            <CopyButton
              :name="t('audit.credentialId')"
              :value="version.id"
            />
            <time
              v-if="version.expires_at"
              class="muted"
              >{{ timestamp(version.expires_at) }}</time
            >
            <Button
              v-if="canRotate && version.state === 'pending'"
              html-type="button"
              :disabled="busy || writeBlocked"
              @click="requestControl(profile, 'activate', version.id)"
            >
              {{ t('workspace.webhook.activate') }}
            </Button>
            <Button
              v-if="canRotate && version.state !== 'revoked'"
              html-type="button"
              :disabled="busy || writeBlocked"
              @click="requestControl(profile, 'revoke', version.id)"
            >
              {{ t('workspace.webhook.revoke') }}
            </Button>
          </li>
        </ul>
      </section>
    </div>
    <template #footer>
      <Button
        :disabled="busy"
        @click="close"
        >{{ t('common.close') }}</Button
      >
      <Button
        v-if="loadError"
        :disabled="loading || busy"
        @click="refresh"
        >{{ t('oneTimeRecovery.retryRefresh') }}</Button
      >
    </template>
  </WorkspaceDrawer>
  <Modal
    v-if="pending"
    :visible="!restricted && !childRestricted"
    :title="confirmationTitle"
    :submit="confirmationTitle"
    :busy="busy"
    :submit-disabled="writeBlocked"
    :error="error"
    @close="pending = undefined"
    @submit="confirmControl"
  >
    <p>{{ confirmationDetail }}</p>
    <p>
      {{ pending.profileName }} · <code>{{ pending.profileKey }}</code>
      <CopyButton
        :name="t('backendAuth.profileId')"
        :value="pending.profileId"
      />
    </p>
    <p v-if="pending.credentialId">
      {{ t('audit.credentialId') }} · <code>{{ pending.credentialId }}</code>
    </p>
    <p v-if="pending.action === 'activate'">
      {{ t('workspace.webhook.overlap') }}: {{ pending.overlapSeconds }}
    </p>
  </Modal>
</template>
<style scoped>
.profiles,
.profiles section,
.profiles ul,
.profile-secret {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  overflow-wrap: anywhere;
}
.profiles section:not(:first-child) {
  padding-top: 20px;
  border-top: 1px solid var(--line);
}
.profiles ul {
  padding: 0;
  margin: 0;
  gap: 8px;
}
.create-profile,
.profile-secret > button {
  justify-self: start;
}
</style>
