<script setup lang="ts">
import { computed, ref, onBeforeUnmount, onMounted } from 'vue'
import { Alert, Button, Input, Select, Textarea } from '@arco-design/web-vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import { confirmDiscard } from '../../shared/src/decision'
import { t } from '../../shared/src/locale'
import { timestamp, uiMessage } from '../../shared/src/api'
import { portal } from './portalAPI'
import { examples } from './webhookExamples'
import {
  endpointState,
  eventLabel,
  type EventEndpoint,
  type EventType,
} from '../../shared/src/webhook'
import Modal from '../../shared/src/Modal.vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import SecretInput from '../../shared/src/SecretInput.vue'
import CodePreview from '../../shared/src/CodePreview.vue'
import WebhookDeliveries from '../../shared/src/WebhookDeliveries.vue'
const props = defineProps<{ application: string; disabled: boolean }>()
const root = 'event-endpoints'
const { status, refresh, error, data } = usePageData(
  async () => {
    const [types, endpoints] = await Promise.all([
      portal.list<EventType>('event-types'),
      portal.list<EventEndpoint>(root),
    ])
    return { types, endpoints: endpoints.filter((e) => e.application_id === props.application) }
  },
  { types: [], endpoints: [] },
)
const { busy, error: issue, run } = useAction()
const selected = ref('')
const deliveryId = ref('')
const histories = ref<InstanceType<typeof WebhookDeliveries>[]>([])
const historyBusy = () => histories.value.some((panel) => panel.isBusy())
const current = computed(() => data.value.endpoints.find((e) => e.id === selected.value))
const delivery = computed(() => data.value.endpoints.find((e) => e.id === deliveryId.value))
const language = ref<keyof typeof examples>('Python')
const action = ref<'add' | 'edit' | 'verify' | 'rotate' | 'test' | 'pause' | 'resume' | 'secret'>()
const url = ref('')
const subscriptions = ref<string[]>([])
const testType = ref('')
const payload = ref('{}')
const secret = ref('')
const ready = computed(() => !props.disabled && status.value === 'ready')
const available = computed(() =>
  data.value.types.filter((type) => current.value?.event_type_ids.includes(type.id)),
)
const fields = () => JSON.stringify([url.value, subscriptions.value, testType.value, payload.value])
let baseline = ''
const dirty = () => !!secret.value || (!!action.value && baseline !== fields())
function beforeUnload(event: BeforeUnloadEvent) {
  if (busy.value || dirty()) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', beforeUnload)
  secret.value = ''
})
async function canLeave() {
  if (busy.value || historyBusy()) return false
  return (
    !dirty() ||
    (await confirmDiscard(
      secret.value ? t('webhookDelivery.storeCredential') : t('draftSafety.discard'),
      !!secret.value,
    ))
  )
}
defineExpose({ canLeave })
async function close() {
  if (!(await canLeave())) return
  action.value = undefined
  secret.value = ''
  issue.value = ''
  payload.value = '{}'
}
function open(next: NonNullable<typeof action.value>, item?: EventEndpoint) {
  issue.value = ''
  selected.value = item?.id ?? ''
  url.value = item?.url ?? ''
  subscriptions.value = data.value.types
    .filter((type) => item?.event_type_ids.includes(type.id))
    .map((type) => type.id)
  testType.value = available.value[0]?.id ?? ''
  payload.value = '{}'
  baseline = fields()
  action.value = next
}
const valid = computed(() => {
  if (action.value === 'test') return !!testType.value && payload.value.trim() !== ''
  if (action.value !== 'edit' && action.value !== 'add') return true
  try {
    const target = new URL(url.value)
    return (
      subscriptions.value.length > 0 &&
      target.protocol === 'https:' &&
      !target.username &&
      !target.password &&
      !target.hash
    )
  } catch {
    return false
  }
})
function save() {
  const next = action.value
  if (!next || next === 'secret' || !ready.value || !valid.value) return
  return run(async () => {
    const path = root + '/' + selected.value
    const config = { url: url.value, event_type_ids: subscriptions.value }
    if (next === 'rotate' || next === 'add') {
      const result = await portal.send<{ endpoint: EventEndpoint; secret: string }>(
        next === 'rotate' ? path + '/rotate' : root,
        'POST',
        next === 'rotate' ? {} : { ...config, application_id: props.application },
      )
      secret.value = result.secret
      selected.value = result.endpoint.id
      action.value = 'secret'
    } else {
      if (next === 'test') {
        let body: unknown
        try {
          body = JSON.parse(payload.value)
        } catch {
          throw new Error(t('wh.json'))
        }
        await portal.send(path + '/test', 'POST', { event_type_id: testType.value, data: body })
        deliveryId.value = selected.value
      } else if (next === 'edit') await portal.send(path, 'PUT', config)
      else await portal.send(path + '/' + next, 'POST', {})
      action.value = undefined
    }
    await refresh()
  })
}
function names(endpoint: EventEndpoint) {
  return (
    data.value.types
      .filter((type) => endpoint.event_type_ids.includes(type.id))
      .map(eventLabel)
      .join(', ') || '-'
  )
}
</script>
<template>
  <section class="hooks">
    <div class="action-row">
      <Button
        type="primary"
        :disabled="!ready || busy || !data.types.length"
        @click="open('add')"
        >{{ t('wh.add') }}</Button
      >
      <Button
        :disabled="busy || !!action || historyBusy()"
        @click="refresh"
        >{{ t('wh.refresh') }}</Button
      >
    </div>
    <Alert
      v-if="error"
      type="error"
      >{{ uiMessage(error) }}</Alert
    >
    <template v-if="status === 'ready'">
      <p v-if="!data.types.length">{{ t('wh.noEvents') }}</p>
      <p v-else>{{ t('wh.challenge') }}</p>
      <article
        v-for="item in data.endpoints"
        :key="item.id"
      >
        <h3>{{ item.url }}</h3>
        <p>
          {{ t(endpointState(item)) }} · {{ t('wh.revision') }} {{ item.revision }} ·
          {{ timestamp(item.created_at) }}
        </p>
        <p>{{ names(item) }}</p>
        <div
          class="action-row"
          :inert="busy || !ready || historyBusy()"
        >
          <Button @click="open('edit', item)">{{ t('wh.edit') }}</Button>
          <Button
            v-if="!item.verified"
            @click="open('verify', item)"
            >{{ t('wh.verify') }}</Button
          >
          <Button
            v-else
            @click="open(item.enabled ? 'pause' : 'resume', item)"
            >{{ t(item.enabled ? 'wh.pause' : 'wh.resume') }}</Button
          >
          <Button @click="open('rotate', item)">{{ t('wh.rotate') }}</Button>
          <Button
            :disabled="
              !item.enabled ||
              !item.verified ||
              !data.types.some((type) => item.event_type_ids.includes(type.id))
            "
            @click="open('test', item)"
            >{{ t('wh.test') }}</Button
          >
          <Button @click="deliveryId = deliveryId === item.id ? '' : item.id">{{
            t('wh.event-deliveries')
          }}</Button>
        </div>
        <WebhookDeliveries
          v-if="delivery?.id === item.id"
          :key="item.id + ':' + item.revision"
          ref="histories"
          :endpoint="item"
          :api="portal"
          :replay="ready"
          :selected-types="data.types.filter((type) => item.event_type_ids.includes(type.id))"
        />
      </article>
      <section v-if="data.types.length">
        <h3>{{ t('wh.docs') }}</h3>
        <details
          v-for="event in data.types"
          :key="event.id"
        >
          <summary>{{ eventLabel(event) }}</summary>
          <CodePreview
            :title="t('wh.schema')"
            :value="JSON.stringify(event.schema, null, 2)"
          />
        </details>
        <p>{{ t('wh.wire') }}</p>
        <p>{{ t('wh.signature') }}</p>
        <Select
          :aria-label="t('wh.language')"
          v-model="language"
          :options="Object.keys(examples)"
        />
        <CodePreview
          :title="language"
          :value="examples[language]"
        />
      </section>
    </template>
    <Modal
      v-if="action"
      :title="t(`wh.${action}`)"
      :busy="busy"
      :error="issue"
      :submit="action === 'secret' ? undefined : t(`wh.${action}`)"
      :submit-disabled="!valid || !ready"
      @submit="save"
      @close="close"
    >
      <template v-if="secret">
        <Alert type="warning">{{ t('webhookDelivery.storeCredential') }}</Alert>
        <SecretInput
          :model-value="secret"
          readonly
          :name="t('wh.secret')"
        />
        <CopyButton
          :value="secret"
          :name="t('wh.secret')"
          masked
        />
      </template>
      <template v-else-if="action === 'add' || action === 'edit'">
        <label
          >{{ t('webhookDelivery.url')
          }}<Input
            v-model.trim="url"
            placeholder="https://example.org/events"
            :input-attrs="{ type: 'url', required: true }"
        /></label>
        <div class="control-field">
          <span>{{ t('wh.event-types') }}</span>
          <Select
            :aria-label="t('wh.event-types')"
            multiple
            allow-search
            v-model="subscriptions"
            :options="data.types.map((type) => ({ label: eventLabel(type), value: type.id }))"
          />
        </div>
        <p>{{ t('wh.addressHint') }}</p>
      </template>
      <template v-else-if="action === 'test'">
        <Alert type="warning">{{ t('wh.real') }}</Alert>
        <div class="control-field">
          <span>{{ t('wh.event-types') }}</span>
          <Select
            :aria-label="t('wh.event-types')"
            v-model="testType"
            :options="available.map((type) => ({ label: eventLabel(type), value: type.id }))"
          />
        </div>
        <label
          >{{ t('wh.payload')
          }}<Textarea
            v-model="payload"
            :auto-size="{ minRows: 5, maxRows: 12 }"
        /></label>
      </template>
      <template v-else>
        <code>{{ current?.url }}</code>
        <p>
          {{
            t(
              action === 'verify'
                ? 'wh.challenge'
                : action === 'rotate'
                  ? 'webhookDelivery.confirmRotate'
                  : action === 'pause'
                    ? 'wh.pauseHint'
                    : 'wh.resumeHint',
            )
          }}
        </p>
      </template>
    </Modal>
  </section>
</template>
<style scoped>
.hooks,
.hooks article,
.hooks section {
  display: grid;
  gap: 12px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.hooks article,
.hooks section {
  border-top: 1px solid var(--color-border-2);
  padding-top: 16px;
}
summary {
  cursor: pointer;
  line-height: 32px;
  color: rgb(var(--primary-6));
}
</style>
