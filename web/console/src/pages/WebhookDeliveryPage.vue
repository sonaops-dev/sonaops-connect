<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Alert, Button, Input, Tag, Textarea } from '@arco-design/web-vue'
import { APIError, message, timestamp, uiMessage } from '../../../shared/src/api'
import TablePagination from '../../../shared/src/TablePagination.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import CopyButton from '../../../shared/src/CopyButton.vue'
import { vScrollableRegion } from '../../../shared/src/scrollableRegion'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import PageView from '../../../shared/src/PageView.vue'
import { t } from '../../../shared/src/locale'
import { useAction, usePageData, type PageHeading } from '../../../shared/src/pageData'
import { useConsoleAccess } from '../access'
import { admin } from '../consoleAPI'

defineProps<{ heading: PageHeading }>()

interface Target {
  id: string
  key: string
  url: string
  enabled: boolean
  rotated_at: string
}
interface Credential {
  target: Target
  secret: string
}
interface Delivery {
  id: string
  event_id: string
  state: 'pending' | 'sending' | 'succeeded' | 'failed'
  attempts: number
  replays: number
  last_reason?: string
  last_status?: number
  next_attempt_at: string
}
interface Attempt {
  number: number
  started_at: string
  finished_at?: string
  outcome: 'sending' | 'succeeded' | 'retry' | 'failed' | 'lease_expired'
  reason?: string
  status?: number
}
interface EventReceipt {
  id: string
  replayed: boolean
}

const area = 'webhook-delivery'
const access = useConsoleAccess()
const {
  data: targets,
  busy,
  error,
  status,
  refresh,
} = usePageData(() => admin.list<Target>(area + '/targets'), [])
providePageVisibility(status, refresh)
const selectedKey = ref('')
const target = computed(() => targets.value.find((item) => item.key === selectedKey.value))
const ready = computed(() => status.value === 'ready')
const restricted = computed(
  () => status.value === 'unauthenticated' || status.value === 'forbidden',
)
const eventTargetBaseline = ref('')
const eventTargetChanged = computed(
  () =>
    eventDirty.value &&
    (!target.value || JSON.stringify(target.value) !== eventTargetBaseline.value),
)
const createConflict = computed(
  () => !!newTarget.value.key && targets.value.some((item) => item.key === newTarget.value.key),
)
const confirmationBaseline = ref('')
const deliveryBaseline = ref('')
const confirmationChanged = computed(
  () =>
    !!confirmation.value &&
    (!target.value ||
      JSON.stringify(target.value) !== confirmationBaseline.value ||
      (confirmation.value.action === 'replay' &&
        JSON.stringify(deliveries.value.find((row) => row.id === confirmation.value?.id)) !==
          deliveryBaseline.value)),
)
const allow = (scope: string) =>
  !!target.value && access.can(scope, 'webhook_target', target.value.id)
const deliveries = ref<Delivery[]>([])
const deliveryPage = ref(1)
const deliveryPageSize = ref(10)
const visibleDeliveries = computed(() =>
  deliveries.value.slice(
    (deliveryPage.value - 1) * deliveryPageSize.value,
    deliveryPage.value * deliveryPageSize.value,
  ),
)
watch(
  () => deliveries.value.length,
  (length) => {
    deliveryPage.value = Math.min(
      deliveryPage.value,
      Math.max(1, Math.ceil(length / deliveryPageSize.value)),
    )
  },
)
const loadError = ref('')
const deliveryState = ref<'loading' | 'ready' | 'stale' | 'unauthenticated' | 'forbidden'>(
  'loading',
)
const deliveryPermissionLocked = ref(false)
const deliveryRestricted = computed(
  () =>
    deliveryPermissionLocked.value ||
    deliveryState.value === 'unauthenticated' ||
    deliveryState.value === 'forbidden',
)
const attemptError = ref('')
const attemptState = ref<'loading' | 'ready' | 'stale' | 'unauthenticated' | 'forbidden'>('loading')
const attemptPermissionLocked = ref(false)
const attemptRestricted = computed(
  () =>
    attemptPermissionLocked.value ||
    attemptState.value === 'unauthenticated' ||
    attemptState.value === 'forbidden',
)
let deliveryLoad = 0
const createOpen = ref(false)
const newTarget = ref({ key: '', url: '' })
const credential = ref<Credential>()
const secretRecovery = ref<{ action: 'create' | 'rotate'; key: string }>()
const showSigningSecret = ref(false)
watch(credential, () => {
  showSigningSecret.value = false
})
const event = ref({ id: '', payload: '' })
const sentEvent = ref(JSON.stringify(event.value))
const targetDirty = computed(
  () => createOpen.value && !!(newTarget.value.key || newTarget.value.url),
)
const eventDirty = computed(() => JSON.stringify(event.value) !== sentEvent.value)
const hasDraft = computed(() => targetDirty.value || eventDirty.value)
const receipt = ref<EventReceipt>()
const viewing = ref<Delivery>()
const attempts = ref<Attempt[]>([])
let attemptLoad = 0
const { busy: working, error: actionError, run } = useAction()
const secretCloseConfirm = ref(false)
function canLeave() {
  return (
    !working.value &&
    (!credential.value || window.confirm(t('credentialsSafety.signingWarning'))) &&
    (!hasDraft.value || window.confirm(t('draftGuard.webhookChanges')))
  )
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (working.value || credential.value || hasDraft.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
function reload() {
  if (canLeave()) return refresh()
}
function closeSecret() {
  credential.value = undefined
  secretCloseConfirm.value = false
}
function closeTarget() {
  if (working.value || (targetDirty.value && !window.confirm(t('draftGuard.webhookTarget')))) return
  createOpen.value = false
  newTarget.value = { key: '', url: '' }
}
function changeTarget(value: string, element: HTMLSelectElement) {
  if (value === selectedKey.value) return
  if (eventDirty.value && !window.confirm(t('draftGuard.webhookEvent'))) {
    element.value = selectedKey.value
    return
  }
  selectedKey.value = value
}
const statuses = {
  pending: 'webhookDelivery.pending',
  sending: 'webhookDelivery.sending',
  succeeded: 'webhookDelivery.succeeded',
  failed: 'webhookDelivery.failed',
  retry: 'webhookDelivery.retry',
  lease_expired: 'webhookDelivery.leaseExpired',
} as const

async function refreshDeliveries() {
  const key = selectedKey.value
  const request = ++deliveryLoad
  loadError.value = ''
  if (!key) return
  deliveryState.value = 'loading'
  try {
    const next = await admin.list<Delivery>(area + '/targets/' + key + '/deliveries')
    if (request === deliveryLoad) {
      deliveries.value = next
      deliveryState.value = 'ready'
      deliveryPermissionLocked.value = false
    }
  } catch (err) {
    if (request === deliveryLoad) {
      loadError.value = message(err)
      if (err instanceof APIError && (err.status === 401 || err.status === 403))
        deliveryPermissionLocked.value = true
      deliveryState.value =
        err instanceof APIError && err.status === 401
          ? 'unauthenticated'
          : err instanceof APIError && err.status === 403
            ? 'forbidden'
            : 'stale'
    }
  }
}
watch(selectedKey, () => {
  deliveryPage.value = 1
  deliveries.value = []
  viewing.value = undefined
  receipt.value = undefined
  event.value = { id: '', payload: '' }
  sentEvent.value = JSON.stringify(event.value)
  eventTargetBaseline.value = JSON.stringify(target.value) ?? ''
  void refreshDeliveries()
})
watch(targets, (rows) => {
  if (!rows.some((row) => row.key === selectedKey.value) && !eventDirty.value)
    selectedKey.value = rows[0]?.key || ''
  if (!eventDirty.value) eventTargetBaseline.value = JSON.stringify(target.value) ?? ''
})

function createTarget() {
  if (!ready.value || createConflict.value) return
  if (eventDirty.value && !window.confirm(t('draftGuard.webhookEvent'))) return
  const key = newTarget.value.key
  return run(async () => {
    let issued: Credential
    try {
      issued = await admin.send<Credential>(area + '/targets', 'POST', newTarget.value)
    } catch (err) {
      if (err instanceof APIError && err.status < 500) throw err
      secretRecovery.value = { action: 'create', key }
      await refresh()
      if (!error.value && targets.value.some((item) => item.key === key)) selectedKey.value = key
      return
    }
    createOpen.value = false
    newTarget.value = { key: '', url: '' }
    credential.value = issued
    await refresh()
    selectedKey.value = issued.target.key
  })
}

function retrySecretRecovery() {
  const pending = secretRecovery.value
  if (!pending) return
  return run(async () => {
    await refresh()
    if (
      !error.value &&
      pending.action === 'create' &&
      targets.value.some((item) => item.key === pending.key)
    )
      selectedKey.value = pending.key
  })
}

const confirmation = ref<{ action: 'rotate' | 'disable' | 'replay'; id: string }>()
function requestConfirmation(action: 'rotate' | 'disable' | 'replay', id: string) {
  if (!ready.value || !target.value || (action === 'replay' && deliveryState.value !== 'ready'))
    return
  confirmationBaseline.value = JSON.stringify(target.value)
  deliveryBaseline.value = JSON.stringify(deliveries.value.find((row) => row.id === id)) ?? ''
  actionError.value = ''
  confirmation.value = { action, id }
}
const confirmationText = computed(() => {
  if (confirmation.value?.action === 'rotate') return t('webhookDelivery.confirmRotate')
  if (confirmation.value?.action === 'disable') return t('webhookDelivery.confirmDisable')
  return t('webhookDelivery.confirmReplay')
})
const confirmationTitle = computed(() => {
  if (confirmation.value?.action === 'rotate') return t('webhookDelivery.rotate')
  if (confirmation.value?.action === 'disable') return t('enableDialog.disable')
  return t('webhookDelivery.replay')
})
function confirmAction() {
  const current = confirmation.value
  if (
    !current ||
    !ready.value ||
    confirmationChanged.value ||
    (current.action === 'replay' && deliveryState.value !== 'ready')
  )
    return
  return run(async () => {
    if (current.action === 'rotate') {
      try {
        credential.value = await admin.send<Credential>(
          area + '/targets/' + current.id + '/rotate',
          'POST',
          {},
        )
      } catch (err) {
        if (err instanceof APIError && err.status < 500) throw err
        secretRecovery.value = { action: 'rotate', key: current.id }
        confirmation.value = undefined
        await refresh()
        return
      }
      await refresh()
    } else if (current.action === 'disable') {
      await admin.send(area + '/targets/' + current.id + '/disable', 'POST', {})
      await refresh()
      await refreshDeliveries()
    } else {
      await admin.send(area + '/deliveries/' + current.id + '/replay', 'POST', {})
      await refreshDeliveries()
      if (viewing.value?.id === current.id) await showAttempts(viewing.value)
    }
    confirmation.value = undefined
  })
}

function scheduleEvent() {
  const current = target.value
  if (!current || !ready.value || eventTargetChanged.value) return
  const draft = { ...event.value }
  return run(async () => {
    let payload: unknown
    try {
      payload = JSON.parse(draft.payload)
    } catch {
      throw new Error(t('debugPanel.requestBodyMustContainValidJson'))
    }
    receipt.value = await admin.send<EventReceipt>(area + '/events', 'POST', {
      id: draft.id,
      targets: [current.key],
      payload,
    })
    sentEvent.value = JSON.stringify(draft)
    await refreshDeliveries()
  })
}

async function showAttempts(delivery: Delivery) {
  if (viewing.value?.id !== delivery.id) attempts.value = []
  viewing.value = delivery
  const request = ++attemptLoad
  attemptError.value = ''
  attemptState.value = 'loading'
  try {
    const rows = await admin.list<Attempt>(area + '/deliveries/' + delivery.id + '/attempts')
    if (request === attemptLoad && viewing.value?.id === delivery.id) {
      attempts.value = rows
      attemptState.value = 'ready'
      attemptPermissionLocked.value = false
    }
  } catch (err) {
    if (request === attemptLoad && viewing.value?.id === delivery.id) {
      attemptError.value = message(err)
      if (err instanceof APIError && (err.status === 401 || err.status === 403))
        attemptPermissionLocked.value = true
      attemptState.value =
        err instanceof APIError && err.status === 401
          ? 'unauthenticated'
          : err instanceof APIError && err.status === 403
            ? 'forbidden'
            : 'stale'
    }
  }
}
</script>

<template>
  <PageView
    :title="heading.title"
    :description="heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="reload"
  >
    <template #actions>
      <Button
        v-if="access.isAdmin()"
        type="primary"
        :disabled="!ready"
        @click="createOpen = true"
        >{{ t('webhookDelivery.addTarget') }}</Button
      >
    </template>
    <section
      v-if="targets.length"
      class="panel padded"
    >
      <div class="action-row">
        <label
          >{{ t('webhookDelivery.target') }}
          <select
            :value="selectedKey"
            :aria-label="t('webhookDelivery.target')"
            :disabled="working || !ready"
            @change="
              changeTarget(
                ($event.target as HTMLSelectElement).value,
                $event.target as HTMLSelectElement,
              )
            "
          >
            <option
              v-for="item in targets"
              :key="item.id"
              :value="item.key"
            >
              {{ item.key }}
            </option>
          </select>
        </label>
        <Tag
          v-if="target"
          :color="target.enabled ? 'green' : 'gray'"
        >
          {{ t(target.enabled ? 'common.enabled' : 'common.disabled') }}
        </Tag>
        <code v-if="target">{{ target.url }}</code>
        <template v-if="target?.enabled && allow('webhooks:targets')">
          <Button
            :disabled="working || !ready"
            @click="requestConfirmation('rotate', target.key)"
            >{{ t('webhookDelivery.rotate') }}</Button
          >
          <Button
            :disabled="working || !ready"
            status="danger"
            @click="requestConfirmation('disable', target.key)"
            >{{ t('enableDialog.disable') }}</Button
          >
        </template>
      </div>
    </section>
    <section
      v-else
      class="panel padded"
    >
      <EmptyState />
    </section>
    <Alert
      v-if="actionError || loadError"
      type="error"
      role="alert"
      >{{ actionError || loadError }}
      <a
        v-if="deliveryState === 'unauthenticated'"
        href="/auth/login"
        >{{ t('pageView.signIn') }}</a
      ></Alert
    >
    <section
      v-if="(target?.enabled && allow('webhooks:send')) || eventDirty"
      class="panel padded"
    >
      <h2>{{ t('webhookDelivery.queue') }}</h2>
      <p
        v-if="!ready || eventTargetChanged"
        role="status"
      >
        {{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}
      </p>
      <form
        class="dialog-form"
        @submit.prevent="scheduleEvent"
      >
        <label
          >{{ t('webhookDelivery.eventID') }}
          <input
            :placeholder="t('forms.enterValue', { field: t('webhookDelivery.eventID') })"
            v-model="event.id"
            :disabled="working"
            :aria-label="t('webhookDelivery.eventID')"
            required
            pattern="[A-Za-z0-9_\-]{1,128}"
          />
        </label>
        <label
          >{{ t('webhookDelivery.payload') }}
          <Textarea
            :placeholder="t('forms.enterValue', { field: t('webhookDelivery.payload') })"
            v-model="event.payload"
            :disabled="working"
            :max-length="65536"
            :textarea-attrs="{
              'aria-label': t('webhookDelivery.payload'),
              required: true,
              rows: 4,
              spellcheck: false,
            }"
          />
        </label>
        <div>
          <Button
            type="primary"
            html-type="submit"
            :disabled="!ready || eventTargetChanged || !target?.enabled"
            :loading="working"
            >{{ t('webhookDelivery.queue') }}</Button
          >
        </div>
      </form>
      <p
        v-if="receipt"
        role="status"
      >
        {{ t(receipt.replayed ? 'webhookDelivery.existingEvent' : 'webhookDelivery.eventQueued') }}
        <code>{{ receipt.id }}</code>
      </p>
    </section>
    <section
      v-if="target"
      class="panel padded"
    >
      <div class="action-row">
        <h2>{{ t('webhookDelivery.history') }}</h2>
        <Button
          :disabled="working || deliveryState === 'loading'"
          @click="refreshDeliveries"
          >{{ t('pageView.refresh') }}</Button
        >
      </div>
      <p
        v-if="deliveryState === 'loading'"
        role="status"
      >
        {{ t('pageView.refreshing') }}
      </p>
      <p
        v-if="deliveryState === 'stale'"
        role="status"
      >
        {{ t('pageView.stale') }}
      </p>
      <div v-show="!deliveryRestricted">
        <div
          v-if="deliveries.length"
          v-scrollable-region
          class="table-wrap"
        >
          <table>
            <colgroup>
              <col span="3" />
              <col style="width: 220px" />
            </colgroup>
            <thead>
              <tr>
                <th>{{ t('webhookDelivery.eventID') }}</th>
                <th>{{ t('common.status') }}</th>
                <th>{{ t('webhookDelivery.attempts') }}</th>
                <th>{{ t('common.actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="delivery in visibleDeliveries"
                :key="delivery.id"
              >
                <td>
                  <code>{{ delivery.event_id }}</code>
                </td>
                <td>
                  {{ t(statuses[delivery.state]) }}
                  <span v-if="delivery.last_status">HTTP {{ delivery.last_status }}</span>
                  <code v-if="delivery.last_reason">{{ delivery.last_reason }}</code>
                  <time
                    v-if="delivery.state === 'pending'"
                    :datetime="delivery.next_attempt_at"
                    >{{ timestamp(delivery.next_attempt_at) }}</time
                  >
                </td>
                <td>{{ delivery.attempts }}</td>
                <td>
                  <Button
                    type="text"
                    @click="showAttempts(delivery)"
                    >{{ t('webhookDelivery.attempts') }}</Button
                  >
                  <Button
                    v-if="
                      target.enabled &&
                      delivery.state === 'failed' &&
                      delivery.replays < 3 &&
                      allow('webhooks:replay')
                    "
                    :loading="working"
                    :disabled="!ready || deliveryState !== 'ready'"
                    type="text"
                    @click="requestConfirmation('replay', delivery.id)"
                    >{{ t('webhookDelivery.replay') }}</Button
                  >
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <EmptyState v-else-if="deliveryState === 'ready'" />
        <TablePagination
          v-if="deliveries.length"
          v-model:page="deliveryPage"
          v-model:page-size="deliveryPageSize"
          :total="deliveries.length"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="secretRecovery"
        :visible="!restricted"
        :title="t('webhookRecovery.title')"
        :busy="working"
        @close="secretRecovery = undefined"
      >
        <p>
          <code>{{ secretRecovery.key }}</code>
        </p>
        <p>
          {{
            t(
              secretRecovery.action === 'create'
                ? 'webhookRecovery.create'
                : 'webhookRecovery.rotate',
            )
          }}
        </p>
        <Alert
          v-if="error"
          type="error"
          role="alert"
        >
          {{ t('webhookRecovery.refreshFailed') }} {{ uiMessage(error) }}
          <Button
            :disabled="working"
            @click="retrySecretRecovery"
            >{{ t('oneTimeRecovery.retryRefresh') }}</Button
          >
        </Alert>
      </Modal>
      <Modal
        v-if="confirmation"
        :visible="!restricted && (confirmation.action !== 'replay' || !deliveryRestricted)"
        :title="confirmationTitle"
        :busy="working"
        :submit-disabled="
          !ready ||
          confirmationChanged ||
          (confirmation.action === 'replay' && deliveryState !== 'ready')
        "
        :error="actionError"
        :submit="confirmationTitle"
        @close="confirmation = undefined"
        @submit="confirmAction"
      >
        <p
          v-if="!ready || confirmationChanged"
          role="status"
        >
          {{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}
        </p>
        <p>{{ confirmationText }}</p>
        <code>{{ confirmation.id }}</code>
      </Modal>
      <Modal
        v-if="createOpen"
        :visible="!restricted"
        :title="t('webhookDelivery.addTarget')"
        :busy="working"
        :submit-disabled="!ready || createConflict"
        :error="actionError"
        :submit="t('webhookDelivery.addTarget')"
        @close="closeTarget"
        @submit="createTarget"
      >
        <p
          v-if="!ready || createConflict"
          role="status"
        >
          {{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}
        </p>
        <label
          >{{ t('webhookDelivery.targetKey') }}
          <input
            :placeholder="t('forms.enterValue', { field: t('webhookDelivery.targetKey') })"
            v-model.trim="newTarget.key"
            :disabled="working"
            :aria-label="t('webhookDelivery.targetKey')"
            required
            pattern="[a-z][a-z0-9._\-]{0,64}"
          />
        </label>
        <label
          >{{ t('webhookDelivery.url') }}
          <Input
            v-model.trim="newTarget.url"
            :disabled="working"
            placeholder="https://example.com/webhooks"
            :input-attrs="{ 'aria-label': t('webhookDelivery.url'), required: true, type: 'url' }"
          />
        </label>
      </Modal>
      <Modal
        v-if="credential"
        allow-when-restricted
        :title="t('webhookDelivery.credential')"
        :busy="working"
        @close="secretCloseConfirm = true"
      >
        <p>{{ t('webhookDelivery.storeCredential') }}</p>
        <label
          >{{ t('webhookDelivery.credential') }}
          <Input
            :model-value="credential.secret"
            :type="showSigningSecret ? 'text' : 'password'"
            readonly
            :input-attrs="{
              id: 'webhook-signing-secret',
              'aria-label': t('webhookDelivery.credential'),
              autocomplete: 'off',
            }"
          />
        </label>
        <CopyButton
          :value="credential.secret"
          :name="t('webhookDelivery.credential')"
          :masked="!showSigningSecret"
        />
        <template #actions>
          <Button
            type="text"
            aria-controls="webhook-signing-secret"
            @click="showSigningSecret = !showSigningSecret"
          >
            {{ t(showSigningSecret ? 'copyValue.hideSecret' : 'copyValue.showSecret') }}
          </Button>
        </template>
      </Modal>
      <Modal
        v-if="secretCloseConfirm"
        allow-when-restricted
        :title="t('credentialsSafety.title')"
        :submit="t('credentialsSafety.confirm')"
        :busy="false"
        @close="secretCloseConfirm = false"
        @submit="closeSecret"
      >
        <p>{{ t('credentialsSafety.signingWarning') }}</p>
      </Modal>
      <Modal
        v-if="viewing"
        :visible="!restricted && !deliveryRestricted"
        :title="t('webhookDelivery.attempts')"
        :busy="false"
        :error="attemptError"
        @close="viewing = undefined"
      >
        <p
          v-if="attemptState === 'loading'"
          role="status"
        >
          {{ t('pageView.refreshing') }}
        </p>
        <p
          v-if="attemptState === 'stale'"
          role="status"
        >
          {{ t('pageView.stale') }}
        </p>
        <a
          v-if="attemptState === 'unauthenticated'"
          href="/auth/login"
          >{{ t('pageView.signIn') }}</a
        >
        <ol v-if="attempts.length && !attemptRestricted">
          <li
            v-for="attempt in attempts"
            :key="attempt.number"
          >
            {{ timestamp(attempt.started_at) }} · {{ t(statuses[attempt.outcome]) }}
            <span v-if="attempt.status">HTTP {{ attempt.status }}</span>
            <code v-if="attempt.reason">{{ attempt.reason }}</code>
          </li>
        </ol>
        <p v-else-if="attemptState === 'ready'">{{ t('webhookDelivery.noAttempts') }}</p>
        <template #actions>
          <Button
            v-if="attemptState !== 'ready' && attemptState !== 'loading'"
            @click="showAttempts(viewing)"
            >{{ t('oneTimeRecovery.retryRefresh') }}</Button
          >
        </template>
      </Modal>
    </template>
  </PageView>
</template>
