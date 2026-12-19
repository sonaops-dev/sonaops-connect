<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../../shared/src/decision'
import SuggestKey from '../SuggestKey.vue'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Alert, Button, Dropdown, Doption, Input, Select, Textarea } from '@arco-design/web-vue'
import { APIError, message, timestamp, uiMessage } from '../../../shared/src/api'
import DataTable from '../../../shared/src/DataTable.vue'
import ListToolbar from '../../../shared/src/ListToolbar.vue'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import CopyButton from '../../../shared/src/CopyButton.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import PageView from '../../../shared/src/PageView.vue'
import { t, type MessageKey } from '../../../shared/src/locale'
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
interface DeliverySummary {
  total: number
  succeeded: number
  failed: number
  p50_ms: number | null
  backlog: {
    pending: number
    sending: number
    due: number
    oldest_seconds: number | null
    failed: number
    failed_over_day: number
    failures: { reason: string; count: number }[]
  }
  p95_ms: number | null
  failures: { reason: string; count: number }[]
}
const summary = ref<DeliverySummary>()
interface Delivery {
  id: string
  event_id: string
  event_key: string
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
const deliveryTotal = ref(0)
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
const eventOpen = ref(false)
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
async function canLeave() {
  return (
    !working.value &&
    (!credential.value || (await confirmDiscard(t('credentialsSafety.signingWarning'), true))) &&
    (!hasDraft.value || (await confirmDiscard(t('draftGuard.webhookChanges'))))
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
async function reload() {
  if (!(await canLeave())) return
  const current = selectedKey.value
  await refresh()
  if (ready.value && current && current === selectedKey.value) await refreshDeliveries()
}
function closeSecret() {
  credential.value = undefined
  secretCloseConfirm.value = false
}
async function closeTarget() {
  if (
    working.value ||
    (targetDirty.value && !(await confirmDiscard(t('draftGuard.webhookTarget'))))
  )
    return
  createOpen.value = false
  newTarget.value = { key: '', url: '' }
}
async function changeTarget(value: unknown) {
  if (typeof value !== 'string' || value === selectedKey.value) return
  if (eventDirty.value && !(await confirmDiscard(t('draftGuard.webhookEvent')))) return
  selectedKey.value = value
}
async function closeEvent() {
  if (working.value || (eventDirty.value && !(await confirmDiscard(t('draftGuard.webhookEvent')))))
    return
  event.value = { id: '', payload: '' }
  sentEvent.value = JSON.stringify(event.value)
  eventOpen.value = false
}
const deliveryReasons: Record<string, MessageKey> = {
  lease_expired: 'webhookDelivery.leaseExpired',
  retention_expired: 'webhookDelivery.retentionExpired',
  target_restricted: 'webhookDelivery.reasonTargetRestricted',
  target_unavailable: 'webhookDelivery.reasonTargetUnavailable',
  signing_key_unavailable: 'webhookDelivery.reasonSigningKey',
  event_unavailable: 'webhookDelivery.reasonEventMissing',
  storage_unavailable: 'webhookDelivery.reasonStorage',
  resolve_failed: 'webhookDelivery.reasonResolve',
  cancelled: 'webhookDelivery.reasonCancelled',
  timeout: 'webhookDelivery.reasonTimeout',
  transport_failed: 'webhookDelivery.reasonTransport',
  delivered: 'webhookDelivery.reasonDelivered',
  http_retryable: 'webhookDelivery.reasonRetry',
  http_rejected: 'webhookDelivery.reasonRejected',
}
function reasonLabel(reason: string) {
  return t(
    Object.hasOwn(deliveryReasons, reason)
      ? deliveryReasons[reason]!
      : 'webhookDelivery.reasonUnknown',
  )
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
    const query = new URLSearchParams({
      page: String(deliveryPage.value),
      page_size: String(deliveryPageSize.value),
    })
    const next = await admin.get<{ rows: Delivery[]; total: number; summary: DeliverySummary }>(
      area + '/targets/' + key + '/deliveries?' + query,
    )
    if (request === deliveryLoad) {
      summary.value = next.summary
      deliveries.value = next.rows
      deliveryTotal.value = next.total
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
  deliveryTotal.value = 0
  summary.value = undefined
  deliveries.value = []
  eventOpen.value = false
  viewing.value = undefined
  receipt.value = undefined
  event.value = { id: '', payload: '' }
  sentEvent.value = JSON.stringify(event.value)
  eventTargetBaseline.value = JSON.stringify(target.value) ?? ''
})
watch([selectedKey, deliveryPage, deliveryPageSize], () => void refreshDeliveries(), {
  flush: 'post',
})
watch(targets, (rows) => {
  if (!rows.some((row) => row.key === selectedKey.value) && !eventDirty.value)
    selectedKey.value = rows[0]?.key || ''
  if (!eventDirty.value) eventTargetBaseline.value = JSON.stringify(target.value) ?? ''
})

async function createTarget() {
  if (!ready.value || createConflict.value) return
  if (eventDirty.value && !(await confirmDiscard(t('draftGuard.webhookEvent')))) return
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

async function retrySecretRecovery() {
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
async function confirmAction() {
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

async function scheduleEvent() {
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
    eventOpen.value = false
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
    layout="list"
    :title="heading.title"
    :load-status="status"
    :reload-busy="busy || (!!target && deliveryState === 'loading')"
    :reload-disabled="working"
    :load-error="error"
    :reload="reload"
    ><template #actions>
      <Button
        v-if="target?.enabled && allow('webhooks:send')"
        type="primary"
        :disabled="!ready || working"
        @click="eventOpen = true"
        >{{ t('webhookDelivery.queue') }}</Button
      >
      <Button
        v-if="access.isAdmin()"
        :type="target?.enabled && allow('webhooks:send') ? 'secondary' : 'primary'"
        :disabled="!ready || working"
        @click="createOpen = true"
        >{{ t('webhookDelivery.addTarget') }}</Button
      >
      <Dropdown
        v-if="target?.enabled && allow('webhooks:targets')"
        trigger="click"
      >
        <Button :disabled="working || !ready">{{ t('apIs.more') }}</Button>
        <template #content>
          <Doption @click="requestConfirmation('rotate', target!.key)">{{
            t('webhookDelivery.rotate')
          }}</Doption>
          <Doption @click="requestConfirmation('disable', target!.key)">{{
            t('enableDialog.disable')
          }}</Doption>
        </template>
      </Dropdown>
    </template>
    <section class="panel list-surface">
      <ListToolbar>
        <template
          v-if="targets.length"
          #default
        >
          <Select
            :model-value="selectedKey"
            :aria-label="t('webhookDelivery.target')"
            :placeholder="t('webhookDelivery.target')"
            :disabled="working || !ready"
            :options="targets.map((item) => ({ label: item.key, value: item.key }))"
            class="list-toolbar__field"
            @change="changeTarget"
          />
          <StatusText
            v-if="target"
            :status="target.enabled ? 'success' : 'normal'"
            :text="t(target.enabled ? 'common.enabled' : 'common.disabled')"
          />
        </template>
      </ListToolbar>
      <Alert
        v-if="(actionError && !eventOpen) || loadError"
        type="error"
        role="alert"
      >
        {{ actionError || loadError }}
        <a
          v-if="deliveryState === 'unauthenticated'"
          href="/auth/login"
          >{{ t('pageView.signIn') }}</a
        >
      </Alert>
      <Alert
        v-if="receipt"
        type="success"
        role="status"
        closable
        @close="receipt = undefined"
      >
        {{ t(receipt.replayed ? 'webhookDelivery.existingEvent' : 'webhookDelivery.eventQueued') }}
      </Alert>
      <section v-if="summary && target && deliveryState === 'ready' && !deliveryRestricted">
        <h3>{{ t('webhookDelivery.retained') }}</h3>
        <div class="action-row">
          <span>{{
            t('webhookDelivery.backlog', {
              pending: summary.backlog.pending,
              sending: summary.backlog.sending,
              due: summary.backlog.due,
            })
          }}</span>
          <span v-if="summary.backlog.oldest_seconds !== null">{{
            t('webhookDelivery.oldest', { seconds: summary.backlog.oldest_seconds })
          }}</span>
          <span>{{
            t('webhookDelivery.longFailure', {
              count: summary.backlog.failed,
              day: summary.backlog.failed_over_day,
            })
          }}</span>
        </div>
        <ul v-if="summary.backlog.failures.length">
          <li
            v-for="failure in summary.backlog.failures"
            :key="failure.reason"
          >
            {{ reasonLabel(failure.reason) }} · {{ failure.count }}
          </li>
        </ul>
        <h3>{{ t('webhookDelivery.summary') }}</h3>
        <div class="action-row">
          <span>{{
            t('webhookDelivery.totals', {
              total: summary.total,
              succeeded: summary.succeeded,
              failed: summary.failed,
            })
          }}</span>
          <span v-if="summary.p50_ms !== null && summary.p95_ms !== null">{{
            t('webhookDelivery.duration', { median: summary.p50_ms, tail: summary.p95_ms })
          }}</span>
          <span v-else>{{ t('webhookDelivery.noSamples') }}</span>
        </div>
        <ul v-if="summary.failures.length">
          <li
            v-for="failure in summary.failures"
            :key="failure.reason"
          >
            {{ reasonLabel(failure.reason) }} · {{ failure.count }}
          </li>
        </ul>
      </section>
      <DataTable
        :action-column-width="168"
        v-if="target && !deliveryRestricted"
        v-model:page="deliveryPage"
        v-model:page-size="deliveryPageSize"
        :rows="deliveries"
        :total="deliveryTotal"
        :columns="[
          t('webhookDelivery.eventName'),
          t('common.status'),
          t('webhookDelivery.attempts'),
          t('common.actions'),
        ]"
      >
        <template #default="{ row, column }">
          <span v-if="column === 0">{{ row.event_key }}</span>
          <template v-if="column === 1">
            <StatusText
              :status="
                row.state === 'succeeded'
                  ? 'success'
                  : row.state === 'sending'
                    ? 'processing'
                    : row.state === 'failed'
                      ? 'danger'
                      : row.state === 'pending'
                        ? 'normal'
                        : 'warning'
              "
              :text="t(statuses[row.state])"
            />
            <small v-if="row.last_reason">{{ reasonLabel(row.last_reason) }}</small>
            <time
              v-if="row.state === 'pending'"
              :datetime="row.next_attempt_at"
              >{{ timestamp(row.next_attempt_at) }}</time
            >
          </template>
          <span v-if="column === 2">{{ row.attempts }}</span>
          <template v-if="column === 3">
            <Button
              type="text"
              :aria-label="
                t('rowActions.resource', {
                  action: t('audit.viewDetails'),
                  name: row.event_key,
                  id: row.id,
                })
              "
              @click="showAttempts(row)"
              >{{ t('rowActions.details') }}</Button
            >
            <Button
              v-if="
                target.enabled &&
                row.state === 'failed' &&
                row.replays < 3 &&
                allow('webhooks:replay')
              "
              type="text"
              :aria-label="
                t('rowActions.resource', {
                  action: t('webhookDelivery.replay'),
                  name: row.event_key,
                  id: row.id,
                })
              "
              :disabled="working || !ready || deliveryState !== 'ready'"
              @click="requestConfirmation('replay', row.id)"
              >{{ t('webhookDelivery.replayShort') }}</Button
            >
          </template>
        </template>
        <template #empty>
          <EmptyState
            :description="deliveryState === 'loading' ? t('pageView.refreshing') : undefined"
          />
        </template>
      </DataTable>
      <EmptyState v-else-if="!targets.length" />
    </section>
    <template #dialogs>
      <WorkspaceDrawer
        :visible="eventOpen && !restricted"
        :title="t('webhookDelivery.queue')"
        :width="'min(560px, 100vw)'"
        :busy="working"
        @cancel="closeEvent"
      >
        <p v-if="target">{{ target.key }} · {{ target.url }}</p>
        <Alert
          v-if="!ready || eventTargetChanged"
          type="warning"
          role="status"
        >
          {{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}
        </Alert>
        <form
          id="webhook-event-form"
          class="dialog-form"
          @submit.prevent="scheduleEvent"
        >
          <label
            >{{ t('webhookDelivery.eventID') }}
            <Input
              v-model="event.id"
              placeholder="order_created-2026"
              :disabled="working"
              :input-attrs="{ required: true, maxlength: 128, pattern: '[A-Za-z0-9_\\-]{1,128}' }"
            />
          </label>
          <label
            >{{ t('webhookDelivery.payload') }}
            <Textarea
              v-model="event.payload"
              placeholder='{"order_id":"A123"}'
              :disabled="working"
              :max-length="65536"
              :textarea-attrs="{ required: true, rows: 8, spellcheck: false }"
            />
          </label>
          <Alert
            v-if="actionError"
            type="error"
            role="alert"
            >{{ actionError }}</Alert
          >
        </form>
        <template #actions>
          <Button
            type="primary"
            html-type="submit"
            form="webhook-event-form"
            :loading="working"
            :disabled="!ready || eventTargetChanged || !target?.enabled || !allow('webhooks:send')"
          >
            {{ t('webhookDelivery.queue') }}
          </Button>
        </template>
      </WorkspaceDrawer>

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
          <Input
            v-model.trim="newTarget.key"
            :disabled="working"
            placeholder="orders.callback"
            :input-attrs="{ required: true, maxlength: 65, pattern: '[a-z][a-z0-9._\\-]{0,64}' }"
            ><template #suffix
              ><SuggestKey
                v-model="newTarget.key"
                :name="''"
                :disabled="working"
                prefix="target" /></template
          ></Input>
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
        <p>
          <span>{{ viewing.event_key }}</span> · <code>{{ viewing.event_id }}</code>
          <CopyButton
            :value="viewing.event_id"
            :name="t('webhookDelivery.eventID')"
          />
        </p>
        <p v-if="viewing.last_reason">
          <code>{{ viewing.last_reason }}</code>
        </p>
        <ol v-if="attempts.length && !attemptRestricted">
          <li
            v-for="attempt in attempts"
            :key="attempt.number"
          >
            {{ timestamp(attempt.started_at) }} · {{ t(statuses[attempt.outcome]) }}
            <span v-if="attempt.status">HTTP {{ attempt.status }}</span>
            <span v-if="attempt.reason"
              >{{ reasonLabel(attempt.reason) }} · <code>{{ attempt.reason }}</code></span
            >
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
