<script setup lang="ts">
import { Button, Input, InputNumber } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import Modal from '../../shared/src/Modal.vue'
import { t } from '../../shared/src/locale'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin, type InboundWebhookProfile } from './consoleAPI'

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
function canLeave() {
  return !busy.value && (!hasWork() || window.confirm(t('profileDraft.discard')))
}
defineExpose({ canLeave, hasWork, isBusy })
function close() {
  if (canLeave()) emit('close')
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

function selectProfile(id: string) {
  if (id !== selected.value && secret.value && !window.confirm(t('profileDraft.discardCredential')))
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
  <Modal
    :visible="!restricted"
    :title="t('workspace.webhook.profiles')"
    :error="error || loadError"
    :busy="busy"
    wide
    @close="close"
  >
    <p
      v-if="writeBlocked"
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
    <div v-show="!childRestricted">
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
          html-type="button"
          :disabled="busy || writeBlocked || !name || !key"
          @click="create"
        >
          {{ t('workspace.webhook.addProfile') }}
        </Button>
      </div>
      <section
        v-for="profile in profiles"
        :key="profile.id"
      >
        <h3>
          {{ profile.name }} · <code>{{ profile.key }}</code>
        </h3>
        <Button
          v-if="canRotate"
          html-type="button"
          :disabled="busy || writeBlocked"
          @click="profile.enabled ? requestControl(profile, 'disable') : toggle(profile)"
        >
          {{ t(profile.enabled ? 'workspace.webhook.disable' : 'workspace.webhook.enable') }}
        </Button>
        <div
          v-if="canRotate && selected === profile.id"
          class="form-grid"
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
        <Button
          v-else-if="canRotate && !profile.versions.some((version) => version.state === 'pending')"
          html-type="button"
          :disabled="busy"
          @click="selectProfile(profile.id)"
        >
          {{ t('workspace.webhook.stage') }}
        </Button>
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
        <ul>
          <li
            v-for="version in profile.versions"
            :key="version.id"
            class="action-row"
          >
            <code>{{ version.id }}</code>
            <span>{{ version.state }}</span>
            <time v-if="version.expires_at">{{ version.expires_at }}</time>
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
    <template #actions>
      <Button
        v-if="status !== 'ready'"
        :disabled="loading || busy"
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
    :busy="busy"
    :submit-disabled="writeBlocked"
    :error="error"
    @close="pending = undefined"
    @submit="confirmControl"
  >
    <p>{{ confirmationDetail }}</p>
    <p>
      {{ pending.profileName }} · <code>{{ pending.profileKey }}</code> ·
      <code>{{ pending.profileId }}</code>
    </p>
    <p v-if="pending.credentialId">
      <code>{{ pending.credentialId }}</code>
    </p>
    <p v-if="pending.action === 'activate'">
      {{ t('workspace.webhook.overlap') }}: {{ pending.overlapSeconds }}
    </p>
  </Modal>
</template>
