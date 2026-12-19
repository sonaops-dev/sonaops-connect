<script setup lang="ts">
import { ref, watch } from 'vue'
import { Alert, Button } from '@arco-design/web-vue'
import DataTable from './DataTable.vue'
import Modal from './Modal.vue'
import { timestamp, uiMessage } from './api'
import { t, type MessageKey } from './locale'
import { useAction, usePageData, type manageAPI } from './pageData'
import type { EventType, Delivery, Attempt, DeliverySummary, EventEndpoint } from './webhook'
const props = defineProps<{
  api: ReturnType<typeof manageAPI>
  endpoint: EventEndpoint
  replay: boolean
  selectedTypes?: EventType[]
}>()
const page = ref(1)
const size = ref(10)
const { busy, error, run } = useAction()
const viewing = ref<Delivery>()
const confirming = ref<Delivery>()
const history = ref<Attempt[]>([])
const {
  data,
  status,
  error: loadError,
  refresh,
} = usePageData(
  () =>
    props.api.get<{ rows: Delivery[]; total: number; summary: DeliverySummary }>(
      'event-endpoints/' +
        props.endpoint.id +
        '/deliveries?page=' +
        page.value +
        '&page_size=' +
        size.value,
    ),
  null,
)
watch([page, size], () => {
  viewing.value = undefined
  void refresh()
})
function details(row: Delivery) {
  viewing.value = undefined
  return run(async () => {
    history.value = await props.api.list<Attempt>('event-deliveries/' + row.id + '/attempts')
    viewing.value = row
  })
}
function submitReplay() {
  const row = confirming.value
  if (!row || !props.replay) return
  return run(async () => {
    await props.api.send('event-deliveries/' + row.id + '/replay', 'POST', {})
    confirming.value = undefined
    viewing.value = undefined
    await refresh()
  })
}
const deliveryReasons: Record<string, MessageKey> = {
  authorization_revoked: 'wh.revoked',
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
  cancelled: 'wh.cancelled',
  pending: 'webhookDelivery.pending',
  sending: 'webhookDelivery.sending',
  succeeded: 'webhookDelivery.succeeded',
  failed: 'webhookDelivery.failed',
  retry: 'webhookDelivery.retry',
  lease_expired: 'webhookDelivery.leaseExpired',
} as const
defineExpose({ isBusy: () => busy.value })
</script>
<template>
  <div class="deliveries">
    <div class="action-row">
      <h3>{{ t('wh.event-deliveries') }}</h3>
      <Button
        :disabled="busy"
        @click="refresh"
        >{{ t('wh.refresh') }}</Button
      >
    </div>
    <Alert
      v-if="loadError || (error && !confirming)"
      type="error"
      >{{ uiMessage(loadError || error) }}</Alert
    >
    <template v-if="data && status === 'ready'">
      <div>
        <h4>{{ t('webhookDelivery.summary') }}</h4>
        <p>
          {{
            t('webhookDelivery.totals', {
              total: data.summary.total,
              succeeded: data.summary.succeeded,
              failed: data.summary.failed,
            })
          }}
        </p>
        <p>P50 {{ data.summary.p50_ms ?? '-' }} ms · P95 {{ data.summary.p95_ms ?? '-' }} ms</p>
        <p
          v-for="item in data.summary.failures"
          :key="item.reason"
        >
          {{ reasonLabel(item.reason) }} · {{ item.count }}
        </p>
        <h4>{{ t('webhookDelivery.retained') }}</h4>
        <p>
          {{
            t('webhookDelivery.backlog', {
              pending: data.summary.backlog.pending,
              sending: data.summary.backlog.sending,
              due: data.summary.backlog.due,
            })
          }}
        </p>
        <p>
          {{
            t('webhookDelivery.longFailure', {
              count: data.summary.backlog.failed,
              day: data.summary.backlog.failed_over_day,
            })
          }}
        </p>
        <p v-if="data.summary.backlog.oldest_seconds != null">
          {{ t('webhookDelivery.oldest', { seconds: data.summary.backlog.oldest_seconds }) }}
        </p>
        <p
          v-for="item in data.summary.backlog.failures"
          :key="item.reason"
        >
          {{ reasonLabel(item.reason) }} · {{ item.count }}
        </p>
      </div>
      <DataTable
        :rows="data.rows"
        :columns="[
          t('webhookDelivery.eventID'),
          t('common.status'),
          t('webhookDelivery.attempts'),
          t('common.actions'),
        ]"
        :total="data.total"
        v-model:page="page"
        v-model:page-size="size"
      >
        <template #default="{ row, column }">
          <code v-if="column === 0"
            >{{ row.event_key }}<br />{{ row.event_type }} · {{ row.version }}
            {{ row.synthetic ? t('wh.synthetic') : '' }}</code
          >
          <span v-if="column === 1"
            >{{ t(statuses[row.state]) }} {{ row.last_status }}
            {{ row.last_reason ? reasonLabel(row.last_reason) : '' }}</span
          >
          <span v-if="column === 2">{{ row.attempts }}</span>
          <div
            v-if="column === 3"
            class="action-row"
          >
            <Button
              :disabled="busy"
              @click="details(row)"
              >{{ t('webhookDelivery.attempts') }}</Button
            >
            <Button
              v-if="
                replay &&
                row.state === 'failed' &&
                row.replays < 3 &&
                (!selectedTypes ||
                  selectedTypes.some(
                    (event) => event.key === row.event_type && event.version === row.version,
                  )) &&
                row.revision === endpoint.revision &&
                endpoint.enabled &&
                endpoint.verified
              "
              :disabled="busy"
              @click="
                () => {
                  confirming = row
                  error = ''
                }
              "
              >{{ t('webhookDelivery.replayShort') }}</Button
            >
          </div></template
        ></DataTable
      >
      <Modal
        v-if="viewing"
        :title="t('webhookDelivery.attempts')"
        :busy="false"
        @close="viewing = undefined"
      >
        <code>{{ viewing.event_id }}</code>
        <p>{{ timestamp(viewing.created_at) }} · {{ t('wh.revision') }} {{ viewing.revision }}</p>
        <p>{{ viewing.last_reason }}</p>
        <p v-if="!history.length">{{ t('webhookDelivery.noAttempts') }}</p>
        <p
          v-for="item in history"
          :key="item.number"
        >
          {{ item.number }} · {{ timestamp(item.started_at) }} · {{ t(statuses[item.outcome]) }}
          {{ item.status }} {{ item.reason ? reasonLabel(item.reason) : '' }}
        </p>
      </Modal>
      <Modal
        v-if="confirming"
        :busy="busy"
        :error="error"
        :title="t('webhookDelivery.replay')"
        :submit="t('webhookDelivery.replayShort')"
        @close="
          () => {
            confirming = undefined
            error = ''
          }
        "
        @submit="submitReplay"
      >
        <p>{{ t('webhookDelivery.confirmReplay') }}</p>
        <code>{{ confirming.event_key }}</code>
        <p>{{ endpoint.url }}</p>
      </Modal>
    </template>
  </div>
</template>
<style scoped>
.deliveries {
  display: grid;
  gap: 12px;
  min-width: 0;
  overflow-wrap: anywhere;
}
</style>
