<script setup lang="ts">
import { useDebugSocket } from './useDebugSocket'
import StatusText from '../../shared/src/StatusText.vue'
import { businessColumns } from '../../shared/src/typography'
import { confirmDiscard } from '../../shared/src/decision'
import { t } from '../../shared/src/locale'
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Form,
  FormItem,
  Input,
  Select,
  Split,
  TabPane,
  Table,
  Tabs,
  Textarea,
} from '@arco-design/web-vue'
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { readEvents } from '../../shared/src/sse'
import { readRecords } from '../../shared/src/ndjson'
import EmptyState from '../../shared/src/EmptyState.vue'
import HttpMethod from '../../shared/src/HttpMethod.vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import QueryEditor from './QueryEditor.vue'
import SecretInput from '../../shared/src/SecretInput.vue'
import Modal from '../../shared/src/Modal.vue'
import { message } from '../../shared/src/api'
import type { Application, PublicAPI } from '../../shared/src/api'
import OpaqueInput from '../../shared/src/OpaqueInput.vue'
import { opaqueDraft, opaqueBody, boundedDownload, downloadName } from '../../shared/src/opaque'
import { taskApplication, taskPeers } from './taskOperations'
import { debugContract } from './debugContract'

const props = defineProps<{
  catalog: PublicAPI[]
  applications: Application[]
  selected: string
  selectedApplication: string
  dataReady: boolean
}>()
const emit = defineEmits<{ selectApi: [id: string]; selectApplication: [id: string] }>()
const apiID = ref(props.selected)
const apiSelectKey = ref(0)
const requestTab = ref('parameters')
const route = computed(() => props.catalog.find((row) => row.id === apiID.value))
const lastRoute = shallowRef<PublicAPI | undefined>(route.value)
const displayRoute = computed(() =>
  lastRoute.value?.id === apiID.value ? lastRoute.value : route.value,
)
const routeChanged = computed(
  () =>
    !!route.value &&
    !!displayRoute.value &&
    debugContract(route.value) !== debugContract(displayRoute.value),
)
const exactUpload = computed(() => displayRoute.value?.task?.file_input === 'raw_sha256_atomic')
const bodyDigest = ref('')
const cursor = ref('')
const latestCursor = ref('')
const parameters = ref<Record<string, string>>({})
const query = ref('')
const headerValues = ref<Record<string, string>>({})
const sendHeaders = ref<Record<string, boolean>>({})
const body = ref('')
const rawInput = ref(opaqueDraft(displayRoute.value?.public_request.raw))
const download = ref<{ url: string; name: string; bytes: number }>()
function clearDownload() {
  if (download.value) URL.revokeObjectURL(download.value.url)
  download.value = undefined
}
const token = ref('')
const idempotencyKey = ref('')
const application = computed(() => taskApplication(token.value, props.applications))
const task = ref<{ id?: string; state?: string; key?: string; unknown?: boolean }>()
const enabledApps = computed(() => props.applications.filter((app) => app.enabled))
const selectedApp = computed(() =>
  enabledApps.value.find((app) => app.id === props.selectedApplication),
)
const availableAPIs = computed(() =>
  props.selectedApplication
    ? props.catalog.filter((api) => api.id && selectedApp.value?.api_ids.includes(api.id))
    : props.catalog,
)
const documentation = computed(() => {
  const params = new URLSearchParams({ api: apiID.value })
  if (selectedApp.value?.api_ids.includes(apiID.value))
    params.set('application_id', selectedApp.value.id)
  return '#catalog?' + params
})
const appError = computed(() => {
  if (props.selectedApplication && !selectedApp.value) return t('workbench.appUnavailable')
  if (route.value && !availableAPIs.value.includes(route.value))
    return t('workbench.apiUnavailable')
  if (
    token.value.trim() &&
    route.value?.id &&
    (!application.value?.api_ids.includes(route.value.id) ||
      (selectedApp.value && application.value.id !== selectedApp.value.id))
  ) {
    return t('workbench.tokenMismatch')
  }
  return ''
})
const taskAuthorized = computed(
  () =>
    !!route.value?.id &&
    !routeChanged.value &&
    !!application.value?.api_ids.includes(route.value.id),
)
const relatedTasks = computed(() => {
  if (!taskAuthorized.value || !task.value) return []
  return taskPeers(props.catalog, route.value, application.value?.api_ids).filter((peer) => {
    if (peer.task?.role === 'submit') return false
    if (peer.task?.role === 'lookup') return !!task.value?.key
    return !!task.value?.id
  })
})
function chooseTaskOperation(peer: PublicAPI) {
  if (!peer.id || !relatedTasks.value.includes(peer)) return
  const context = task.value
  apiID.value = peer.id
  task.value = context
  parameters.value =
    peer.task?.role === 'lookup' ? { key: context?.key || '' } : { id: context?.id || '' }
}

const busy = ref(false)
const {
  active: connected,
  state,
  entries,
  draft,
  buffered,
  requestID,
  reason,
  closeCode,
  invalid,
  send,
  connect,
  reset,
  stop: disconnect,
} = useDebugSocket()
const socketPolicy = computed(() => displayRoute.value?.websocket_policy)
const environment = location.origin
const socketAllowed = computed(
  () =>
    location.protocol === 'https:' && socketPolicy.value?.allowed_origins?.includes(environment),
)
watch([token, routeChanged, appError], () => reset(), { flush: 'sync' })
function sendMessage() {
  if (!socketPolicy.value) return
  send(socketPolicy.value.max_message_bytes)
  if (invalid.value) document.querySelector<HTMLTextAreaElement>('.socket-editor textarea')?.focus()
}
const cancelPath = ref('')
let controller: AbortController | undefined
let contextGeneration = 0
const events = ref<{ event: string; data: string; id: string; ms: number }[]>([])
const firstEvent = ref<number>()
const stopped = ref(false)
function stop() {
  stopped.value = true
  controller?.abort()
}
onBeforeUnmount(() => {
  resetRequestResult()
})
const error = ref('')
const errorTarget = ref('')
function hasRequestWork() {
  const raw = rawInput.value
  const initialRaw = opaqueDraft(displayRoute.value?.public_request.raw)
  return (
    busy.value ||
    connected.value ||
    !!draft.value ||
    !!query.value ||
    !!body.value ||
    !!cursor.value ||
    !!idempotencyKey.value ||
    !!bodyDigest.value ||
    Object.values(parameters.value).some(Boolean) ||
    Object.values(headerValues.value).some(Boolean) ||
    Object.values(sendHeaders.value).some(Boolean) ||
    !!raw.file ||
    !!raw.text ||
    raw.mediaType !== initialRaw.mediaType ||
    raw.mode !== initialRaw.mode ||
    raw.fieldName !== initialRaw.fieldName ||
    !!raw.boundary
  )
}
function hasWork() {
  return !!token.value || hasRequestWork()
}
watch(
  route,
  (value) => {
    if (value && (lastRoute.value?.id !== apiID.value || !hasRequestWork())) lastRoute.value = value
  },
  { flush: 'sync' },
)
async function canLeave() {
  if (!hasWork()) return true
  return await confirmDiscard(t(busy.value ? 'debugDraft.running' : 'debugDraft.leave'))
}
async function canChangeSelection(value: string, app = props.selectedApplication) {
  if (app !== props.selectedApplication) return canLeave()
  return (
    value === apiID.value ||
    !hasRequestWork() ||
    (await confirmDiscard(t(busy.value ? 'debugDraft.running' : 'debugDraft.changeApi')))
  )
}
defineExpose({ hasWork, canLeave, canChangeSelection })
async function selectApi(value: unknown) {
  if (typeof value !== 'string' || value === apiID.value) return
  if (!(await canChangeSelection(value))) {
    apiSelectKey.value++
    return
  }
  apiID.value = value
}
const applicationSelectKey = ref(0)
async function selectApplication(value: unknown) {
  const id = typeof value === 'string' ? value : ''
  if (id === props.selectedApplication) return
  if (await canChangeSelection(apiID.value, id)) emit('selectApplication', id)
  else applicationSelectKey.value++
}
watch(
  () => props.selectedApplication,
  () => {
    token.value = ''
    resetApiInputs()
  },
)
function invalidAttrs(label: string) {
  return errorTarget.value === label
    ? { 'aria-invalid': true, 'aria-describedby': 'debug-error' }
    : {}
}
function focusInvalid(label: string, tab?: string) {
  errorTarget.value = label
  if (tab) requestTab.value = tab
  void nextTick(() => {
    const fields = document.querySelectorAll<HTMLElement>('.debug-request [aria-label]')
    ;[...fields].find((field) => field.getAttribute('aria-label') === label)?.focus()
  })
}
const result = ref<{
  status: number
  requestID: string
  ms: number
  payload: string
  headers: { name: string; value: string }[]
}>()
const supportedHeaders = computed(() =>
  Object.entries(displayRoute.value?.public_request.headers ?? {}).filter(([name]) =>
    /^X-Api-Param-/i.test(name),
  ),
)
const unsupportedHeaders = computed(() =>
  Object.keys(displayRoute.value?.public_request.headers ?? {}).filter(
    (name) => !/^X-Api-Param-/i.test(name),
  ),
)
const placeholders = computed(() =>
  Array.from(displayRoute.value?.path.matchAll(/\{([-_A-Za-z0-9]+)\}/g) ?? [], (entry) => entry[1]),
)
function resetRequestResult() {
  cancelPath.value = ''
  contextGeneration++
  stop()
  events.value = []
  firstEvent.value = undefined
  clearDownload()
  result.value = undefined
  error.value = ''
  errorTarget.value = ''
  task.value = undefined
  latestCursor.value = ''
}
function resetApiInputs() {
  reset()
  resetRequestResult()
  parameters.value = {}
  query.value = ''
  headerValues.value = {}
  sendHeaders.value = {}
  body.value = ''
  rawInput.value = opaqueDraft(displayRoute.value?.public_request.raw)
  idempotencyKey.value = ''
  bodyDigest.value = ''
  cursor.value = ''
}
async function useLatestApi() {
  if (!route.value || busy.value) return
  if (hasRequestWork() && !(await confirmDiscard(t('debugDraft.changeApi')))) return
  lastRoute.value = route.value
  resetApiInputs()
}
watch(
  apiID,
  (id, previous) => {
    if (
      socketPolicy.value ||
      connected.value ||
      props.catalog.find((api) => api.id === previous)?.websocket_policy
    )
      token.value = ''
    if (props.selected !== id) emit('selectApi', id)
    resetApiInputs()
  },
  { flush: 'sync' },
)
watch(
  token,
  (current, previous) => {
    const previousApp = taskApplication(previous, props.applications)
    const currentApp = taskApplication(current, props.applications)
    if (previousApp?.id === currentApp?.id) return
    if (previousApp) cursor.value = ''
    if (!previousApp || !displayRoute.value?.task) return
    resetRequestResult()
    parameters.value = {}
    idempotencyKey.value = ''
  },
  { flush: 'sync' },
)
watch(
  () => parameters.value.id,
  (id) => {
    const role = route.value?.task?.role
    if (role && role !== 'submit' && role !== 'lookup' && task.value?.id && task.value.id !== id)
      task.value = undefined
  },
)
watch(
  () => parameters.value.key,
  (key) => {
    if (route.value?.task?.role === 'lookup' && task.value?.key !== key) task.value = undefined
  },
)
watch(idempotencyKey, (key) => {
  if (route.value?.task?.role === 'submit' && task.value?.key && task.value.key !== key.trim())
    task.value = undefined
})
watch(
  () => props.selected,
  (value) => {
    if (value === apiID.value) return
    apiID.value = value
  },
  { flush: 'sync' },
)
// A cancellation must be confirmed again if any request context changes while
// the confirmation is open. The server still checks authorization on delivery.
watch(
  [
    route,
    () => props.applications,
    token,
    parameters,
    query,
    cursor,
    idempotencyKey,
    headerValues,
    sendHeaders,
    body,
    rawInput,
  ],
  () => {
    cancelPath.value = ''
  },
  { deep: true, flush: 'sync' },
)
async function run(confirmedCancel = false) {
  const active = route.value
  if (!props.dataReady || !active || routeChanged.value || busy.value || appError.value) return
  error.value = ''
  errorTarget.value = ''
  if (!token.value.trim()) {
    focusInvalid(t('debugPanel.bearerToken'), 'authentication')
    error.value = t('debugPanel.enterABearerToken')
    return
  }
  const entered = new URLSearchParams(query.value.trim())
  const missing = Object.entries(active.public_request.query ?? {}).find(
    ([name, field]) => field.required && !entered.has(name),
  )
  if (missing) {
    focusInvalid(
      document.querySelector('.query-editor .query-row')
        ? missing[0]
        : t('debugPanel.queryParameters'),
      'parameters',
    )
    error.value =
      t('debugPanel.queryParameters') + ' · ' + missing[0] + ' · ' + t('common.required')
    return
  }
  if (
    active.public_request.body_required &&
    active.public_request.raw &&
    !rawInput.value.file &&
    !rawInput.value.text.trim()
  ) {
    focusInvalid(
      t(
        rawInput.value.mode === 'text' &&
          !exactUpload.value &&
          rawInput.value.mediaType !== 'multipart/form-data'
          ? 'raw.body'
          : 'raw.file',
      ),
      'body',
    )
    error.value = t('raw.required')
    return
  }
  if (active.public_request.body_required && !active.public_request.raw && !body.value.trim()) {
    focusInvalid(t('requestEditor.jsonBody'), 'body')
    error.value = t('debugPanel.enterAJsonBody')
    return
  }
  busy.value = true
  try {
    const path = active.path.replace(/\{([-_A-Za-z0-9]+)\}/g, (_match, key: string) => {
      const value = parameters.value[key]
      if (!value || value === '.' || value === '..' || /[/\\\x00\r\n]/.test(value)) {
        focusInvalid(t('debugPanel.pathParameter', { name: key }), 'parameters')
        throw new Error(t('debugPanel.invalidPathParameter', { name: key }))
      }
      return encodeURIComponent(value)
    })
    if (
      !path.startsWith('/api/') ||
      path.includes('\\') ||
      path.split('/').some((part) => part === '.' || part === '..')
    )
      throw new Error(t('debugPanel.invalidApiPath'))
    const url = new URL(path, location.origin)
    if (url.origin !== location.origin || !url.pathname.startsWith('/api/'))
      throw new Error(t('debugPanel.invalidApiPath'))
    url.search = new URLSearchParams(query.value.trim()).toString()
    const records = active.public_response.mode === 'records'
    const streaming = active.public_response.mode !== 'single'
    const canResume = active.stream_policy?.resume === 'upstream_cursor'
    const media = records ? 'application/x-ndjson' : 'text/event-stream'
    const headers = new Headers({
      Accept: streaming
        ? media
        : active.public_response.raw?.media_types.join(', ') || 'application/json',
      Authorization: 'Bearer ' + token.value.trim(),
    })
    if (canResume && cursor.value) {
      if (!/^[!-~]{1,256}$/.test(cursor.value) || cursor.value.includes(',')) {
        focusInvalid(t('stream.lastEventID'), 'parameters')
        throw new Error(t('stream.invalidCursor'))
      }
      headers.set('Last-Event-ID', cursor.value)
    }
    let requestKey: string | undefined
    if (active.call_policy?.idempotency) {
      requestKey = idempotencyKey.value.trim()
      if (!requestKey) {
        focusInvalid('Idempotency-Key')
        throw new Error(t('task.keyRequired'))
      }
      headers.set('Idempotency-Key', requestKey)
    }
    for (const [name, parameter] of Object.entries(active.public_request.headers ?? {})) {
      if (!/^X-Api-Param-/i.test(name)) continue
      if (parameter.required || sendHeaders.value[name])
        headers.set(name, headerValues.value[name] ?? '')
    }
    if (active.websocket_policy) {
      if (!socketAllowed.value || !application.value || connected.value) return
      const names = Object.keys(active.public_request.headers ?? {}).filter((key) =>
        headers.has(key),
      )
      connect(
        JSON.stringify({
          type: 'open',
          api_id: active.id,
          access_token: token.value.trim(),
          path: parameters.value,
          query: Object.fromEntries(
            Array.from(new Set(entered.keys()), (key) => [key, entered.getAll(key)]),
          ),
          headers: Object.fromEntries(names.map((key) => [key, headers.get(key)])),
        }),
      )
      return
    }
    let data: BodyInit | undefined
    if (active.public_request.body && body.value.trim()) {
      try {
        JSON.parse(body.value)
        data = body.value
      } catch {
        focusInvalid(t('requestEditor.jsonBody'), 'body')
        throw new Error(t('debugPanel.requestBodyMustContainValidJson'))
      }
      headers.set('Content-Type', 'application/json')
    }
    if (active.public_request.raw) {
      const raw = opaqueBody(rawInput.value, active.public_request.raw, exactUpload.value)
      data = raw.body
      if (raw.contentType) headers.set('Content-Type', raw.contentType)
      if (exactUpload.value) {
        const digest = bodyDigest.value.trim()
        if (!/^sha-256=:[A-Za-z0-9+/]{43}=:$/.test(digest)) {
          focusInvalid('Content-Digest', 'body')
          throw new Error(t('task.digestRequired'))
        }
        headers.set('Content-Digest', digest)
      }
    }
    if (active.task?.role === 'cancel' && !confirmedCancel) {
      cancelPath.value = url.pathname
      return
    }
    stopped.value = false
    clearDownload()
    result.value = undefined
    events.value = []
    firstEvent.value = undefined
    if (active.task?.role === 'submit' || active.task?.role === 'lookup') task.value = undefined
    if (active.task?.role === 'lookup') requestKey = parameters.value.key
    const generation = contextGeneration
    const start = performance.now()
    controller = new AbortController()
    const response = await fetch(url, {
      method: active.method,
      body: data,
      headers,
      credentials: 'same-origin',
      redirect: 'error',
      cache: 'no-store',
      signal: streaming
        ? controller.signal
        : AbortSignal.any([
            controller.signal,
            AbortSignal.timeout(active.transfer_policy?.max_duration_ms || 15_000),
          ]),
    })
    if (generation !== contextGeneration) return
    if (streaming && response.ok) {
      if (response.headers.get('Content-Type')?.split(';')[0].trim() !== media || !response.body)
        throw new Error(t('stream.invalidResponse'))
      result.value = {
        status: response.status,
        requestID: response.headers.get('X-Request-ID') ?? '',
        ms: 0,
        payload: '',
        headers: [...response.headers.entries()].map(([name, value]) => ({ name, value })),
      }
      let completed = false
      let streamError = false
      const add = (event: { event: string; data: string; id: string }) => {
        if (generation !== contextGeneration) return
        const ms = Math.round(performance.now() - start)
        firstEvent.value ??= ms
        events.value.push({ ...event, ms })
        if (events.value.length > 200) events.value.shift()
        if (result.value) result.value.ms = ms
      }
      if (records) {
        await readRecords(
          response.body,
          (record) => {
            const fields =
              record && typeof record === 'object' ? (record as Record<string, unknown>) : {}
            const policy = active.stream_policy
            streamError =
              policy?.emit_error_record === true && Object.hasOwn(fields, '_stream_error')
            completed =
              policy?.completion === 'record' &&
              fields[policy.terminal_field ?? ''] === policy.terminal_value
            add({ event: '', id: '', data: JSON.stringify(record) })
            return !streamError && !completed
          },
          controller.signal,
        )
        completed ||= active.stream_policy?.completion === 'eof' && !streamError
      } else
        await readEvents(
          response.body,
          (event) => {
            if (generation !== contextGeneration) return
            if (event.event === active.stream_policy?.completion_event) completed = true
            if (event.event === active.stream_policy?.error_event) streamError = true
            add(canResume ? { ...event, id: '' } : event)
            if (canResume && !streamError && event.id) latestCursor.value = event.id
          },
          controller.signal,
        )
      if (generation !== contextGeneration) return
      if (
        !stopped.value &&
        (streamError || (active.stream_policy?.kind === 'finite' && !completed))
      )
        throw new Error(t(records ? 'stream.incompleteRecords' : 'stream.incomplete'))
      return
    }
    if (response.ok && active.public_response.raw) {
      const blob = await boundedDownload(response)
      if (generation !== contextGeneration) return
      download.value = {
        url: URL.createObjectURL(blob),
        name: downloadName(response.headers.get('Content-Disposition')),
        bytes: blob.size,
      }
      result.value = {
        status: response.status,
        requestID: response.headers.get('X-Request-ID') || '',
        ms: Math.round(performance.now() - start),
        payload: t('raw.ready', { bytes: blob.size }),
        headers: [...response.headers.entries()].map(([name, value]) => ({ name, value })),
      }
      return
    }
    const payload = await response.text()
    if (generation !== contextGeneration) return
    let formatted = payload
    let requestID = response.headers.get('X-Request-Id') ?? ''
    try {
      const value = JSON.parse(payload)
      requestID ||= value?.request_id || ''
      if (active.task && value?.code === 'OK' && typeof value.data?.task_id === 'string') {
        task.value = {
          id: value.data.task_id,
          state: value.data.state,
          key: requestKey ?? task.value?.key,
        }
      } else if (
        active.task?.role === 'submit' &&
        response.status === 504 &&
        value?.code === 'OUTCOME_UNKNOWN'
      ) {
        const lookup = active.call_policy?.idempotency?.result_path
        const canRecover = taskPeers(props.catalog, active, application.value?.api_ids).some(
          (peer) => peer.task?.role === 'lookup' && peer.path === lookup,
        )
        task.value = { unknown: true, key: canRecover ? requestKey : undefined }
      }
      formatted = JSON.stringify(value, null, 2)
    } catch {
      // A proxy error may be plain text. Keep it readable as text.
    }
    result.value = {
      status: response.status,
      requestID,
      payload: formatted,
      headers: [...response.headers.entries()].map(([name, value]) => ({ name, value })),
      ms: Math.round(performance.now() - start),
    }
  } catch (err) {
    if (!stopped.value) error.value = message(err)
  } finally {
    busy.value = false
  }
}
function confirmCancel() {
  if (!props.dataReady || !cancelPath.value) return
  cancelPath.value = ''
  void run(true)
}
</script>

<template>
  <Card :bordered="false">
    <EmptyState v-if="!catalog.length && !displayRoute" />
    <Split
      v-else
      class="debug-grid"
      :default-size="0.46"
      :min="0.3"
      :max="0.7"
    >
      <template #first>
        <Form
          class="debug-request"
          :model="{}"
          layout="vertical"
          @submit="run()"
        >
          <div class="request-bar">
            <h2>{{ t('audit.request') }}</h2>
            <div class="action-row">
              <Button
                type="primary"
                html-type="submit"
                :loading="busy"
                :disabled="
                  !dataReady ||
                  !route ||
                  routeChanged ||
                  !!appError ||
                  connected ||
                  (!!socketPolicy && !socketAllowed)
                "
                >{{ socketPolicy ? t('socket.connect') : t('debugPanel.sendRequest') }}</Button
              ><Button
                v-if="busy || connected"
                @click="connected ? disconnect() : stop()"
                >{{ t('stream.stop') }}</Button
              >
            </div>
          </div>
          <Alert
            v-if="socketPolicy"
            type="warning"
            >{{
              socketAllowed
                ? t('socket.target', {
                    origin: environment,
                    app: application?.name || selectedApp?.name || t('workbench.autoApp'),
                  })
                : t('socket.unavailable')
            }}</Alert
          >
          <FormItem :label="t('common.application')">
            <Select
              :key="applicationSelectKey"
              :model-value="selectedApp?.id ?? ''"
              allow-search
              :disabled="busy"
              :aria-label="t('common.application')"
              :options="[
                { value: '', label: t('workbench.autoApp') },
                ...enabledApps.map((app) => ({ value: app.id, label: app.name })),
              ]"
              @change="selectApplication"
            />
          </FormItem>
          <FormItem
            label="API"
            required
          >
            <Select
              :key="apiSelectKey"
              :model-value="availableAPIs.some((api) => api.id === apiID) ? apiID : undefined"
              @change="selectApi"
              :disabled="busy"
              allow-search
              aria-label="API"
              :placeholder="t('debugPanel.selectAPublishedApi')"
              :options="
                availableAPIs.map((item) => ({
                  value: item.id ?? '',
                  label: [item.method, item.path, item.name].join('  '),
                }))
              "
            />
          </FormItem>
          <div
            v-if="displayRoute"
            class="endpoint-preview"
            :aria-label="t('audit.request')"
          >
            <HttpMethod :method="displayRoute.method" />
            <code>{{ displayRoute.path }}</code
            ><a
              :href="documentation"
              target="_blank"
              rel="noopener"
              >{{ t('portal.apiDocumentation') }}</a
            >
          </div>
          <Alert
            v-if="routeChanged"
            type="warning"
          >
            {{ t('debugDraft.apiChanged') }}
            <Button
              type="text"
              :disabled="busy"
              @click="useLatestApi"
              >{{ t('debugDraft.useLatest') }}</Button
            >
          </Alert>
          <Alert
            v-if="appError && dataReady && !routeChanged"
            type="warning"
          >
            {{ appError }}
            <Button
              v-if="selectedApplication && !selectedApp"
              type="text"
              :disabled="busy"
              @click="selectApplication('')"
            >
              {{ t('workbench.autoApp') }}
            </Button>
          </Alert>
          <Alert v-if="displayRoute?.task">{{ t('task.semantics') }}</Alert>
          <FormItem
            v-if="displayRoute?.call_policy?.idempotency"
            label="Idempotency-Key"
            required
          >
            <SecretInput
              v-model="idempotencyKey"
              name="Idempotency-Key"
              :input-attrs="{
                'aria-label': 'Idempotency-Key',
                maxlength: 128,
                autocomplete: 'off',
                ...invalidAttrs('Idempotency-Key'),
              }"
            />
          </FormItem>
          <section v-if="task">
            <Alert
              v-if="task.unknown"
              type="warning"
            >
              {{
                t(
                  relatedTasks.some((peer) => peer.task?.role === 'lookup')
                    ? 'task.recoveryRequired'
                    : 'task.recoveryUnavailable',
                )
              }}
            </Alert>
            <p v-if="task.id">
              <code>{{ task.id }}</code> · {{ task.state }}
            </p>
            <Button
              v-for="peer in relatedTasks"
              :key="peer.id"
              :disabled="busy"
              @click="chooseTaskOperation(peer)"
              >{{ peer.task?.role }}</Button
            >
          </section>
          <Tabs
            v-if="displayRoute"
            v-model:active-key="requestTab"
            class="request-tabs"
          >
            <TabPane
              key="parameters"
              :title="t('debugPanel.parameters')"
            >
              <FormItem
                v-for="parameter in placeholders"
                :key="parameter"
                :label="t('debugPanel.pathParameter', { name: parameter })"
                required
              >
                <SecretInput
                  v-if="displayRoute?.task?.role === 'lookup' && parameter === 'key'"
                  v-model="parameters[parameter]"
                  :name="t('debugPanel.pathParameter', { name: parameter })"
                  :input-attrs="{
                    'aria-label': t('debugPanel.pathParameter', { name: parameter }),
                    autocomplete: 'off',
                    ...invalidAttrs(t('debugPanel.pathParameter', { name: parameter })),
                  }"
                />
                <Input
                  v-else
                  v-model="parameters[parameter]"
                  :placeholder="t('debugPanel.enterAPathValue')"
                  :input-attrs="{
                    'aria-label': t('debugPanel.pathParameter', { name: parameter }),
                    ...invalidAttrs(t('debugPanel.pathParameter', { name: parameter })),
                  }"
                />
              </FormItem>
              <QueryEditor
                :key="apiID"
                v-model="query"
                :fields="displayRoute?.public_request.query"
              />
              <FormItem
                v-if="displayRoute?.stream_policy?.resume === 'upstream_cursor'"
                :label="t('stream.lastEventID')"
              >
                <SecretInput
                  v-model="cursor"
                  :name="t('stream.lastEventID')"
                  :input-attrs="{
                    'aria-label': t('stream.lastEventID'),
                    maxlength: 256,
                    autocomplete: 'off',
                    ...invalidAttrs(t('stream.lastEventID')),
                  }"
                />
                <Button
                  v-if="latestCursor"
                  :disabled="busy"
                  @click="cursor = latestCursor"
                  >{{ t('stream.useCursor') }}</Button
                >
              </FormItem>
            </TabPane>
            <TabPane
              key="headers"
              :title="t('debugPanel.headers')"
            >
              <Alert
                v-if="unsupportedHeaders.length"
                type="warning"
                >{{
                  t('debugPanel.blockedHeaders', { names: unsupportedHeaders.join(', ') })
                }}.</Alert
              >
              <p
                v-if="!supportedHeaders.length"
                class="request-help"
              >
                {{ t('debugPanel.thisApiHasNoConfigurableRequestHeaders') }}
              </p>
              <div
                v-for="[name, header] in supportedHeaders"
                :key="name"
                class="header-parameter"
              >
                <Checkbox
                  v-if="!header.required"
                  v-model="sendHeaders[name]"
                  >{{ t('debugPanel.include') }} {{ name }}</Checkbox
                >
                <FormItem
                  v-if="header.required || sendHeaders[name]"
                  :label="String(name)"
                  :required="header.required"
                  ><Input
                    v-model="headerValues[name]"
                    :placeholder="t('debugPanel.enterAHeaderValue')"
                    :input-attrs="{ 'aria-label': String(name) }"
                /></FormItem>
              </div>
            </TabPane>
            <TabPane
              key="body"
              :title="t('debugPanel.body')"
            >
              <OpaqueInput
                v-if="displayRoute?.public_request.raw"
                v-model="rawInput"
                :spec="displayRoute.public_request.raw"
                :exact-file="exactUpload"
                :error-id="
                  errorTarget === t('raw.file') || errorTarget === t('raw.body')
                    ? 'debug-error'
                    : undefined
                "
              />
              <FormItem
                v-if="exactUpload"
                label="Content-Digest"
                required
              >
                <Input
                  :placeholder="t('forms.digestExample')"
                  v-model="bodyDigest"
                  :input-attrs="{
                    'aria-label': 'Content-Digest',
                    autocomplete: 'off',
                    ...invalidAttrs('Content-Digest'),
                  }"
                />
              </FormItem>
              <FormItem
                v-else-if="displayRoute?.public_request.body"
                :label="t('requestEditor.jsonBody')"
                :required="displayRoute.public_request.body_required"
              >
                <Textarea
                  v-model="body"
                  :auto-size="{ minRows: 6 }"
                  placeholder="{}"
                  :textarea-attrs="{
                    'aria-label': t('requestEditor.jsonBody'),
                    spellcheck: false,
                    ...invalidAttrs(t('requestEditor.jsonBody')),
                  }"
                />
              </FormItem>
              <p
                v-else
                class="request-help"
              >
                {{ t('debugPanel.thisApiDoesNotAcceptARequestBody') }}
              </p>
            </TabPane>
            <TabPane
              key="authentication"
              :title="t('debugPanel.authentication')"
            >
              <FormItem
                :label="t('debugPanel.bearerToken')"
                required
                :help="t('debugPanel.useTheClientCredentialsGrantToGetA')"
              >
                <SecretInput
                  v-model="token"
                  :name="t('debugPanel.bearerToken')"
                  :input-attrs="{
                    'aria-label': t('debugPanel.bearerToken'),
                    autocomplete: 'off',
                    ...invalidAttrs(t('debugPanel.bearerToken')),
                  }"
                />
              </FormItem>
              <Button
                :disabled="!token"
                @click="token = ''"
                >{{ t('debugPanel.clearToken') }}</Button
              >
            </TabPane> </Tabs
          ><EmptyState
            v-else
            :description="t('debugPanel.selectAPublishedApi')"
            ><a
              href="#catalog"
              target="_blank"
              rel="noopener"
              >{{ t('portal.apiDocumentation') }}</a
            ></EmptyState
          >
          <Alert
            v-if="!dataReady"
            type="warning"
            >{{ t('pageView.writeUnavailable') }}</Alert
          >
        </Form></template
      ><template #second>
        <div class="debug-response">
          <h2>{{ socketPolicy ? 'WebSocket' : t('debugPanel.response') }}</h2>
          <Alert
            v-if="error"
            id="debug-error"
            type="error"
            role="alert"
            >{{ error }}</Alert
          >
          <template v-if="socketPolicy">
            <div role="status">
              {{ t(`socket.${state}`) }} <code v-if="closeCode">{{ closeCode }} {{ reason }}</code>
            </div>
            <code v-if="requestID">{{ requestID }}</code>
            <Textarea
              class="socket-editor"
              v-model="draft"
              :aria-label="t('socket.message')"
              :placeholder="t('socket.message')"
              :disabled="state !== 'ready'"
              :error="invalid"
              :auto-size="{ minRows: 3, maxRows: 8 }"
              @input="invalid = false"
            />
            <Alert
              v-if="invalid"
              type="error"
              role="alert"
              >{{ t('socket.invalid', { bytes: socketPolicy.max_message_bytes }) }}</Alert
            >
            <div class="action-row">
              <Button
                type="primary"
                :disabled="state !== 'ready' || !!buffered || !draft.trim()"
                @click="sendMessage"
                >{{ t('socket.send') }}</Button
              >
              <span v-if="buffered">{{ t('socket.buffered', { bytes: buffered }) }}</span>
            </div>
            <div role="log">
              <div
                v-for="(entry, index) in entries"
                :key="index"
              >
                <span>{{ entry.time }} · {{ t(`socket.${entry.direction}`) }}</span>
                <pre class="code-block">{{ entry.text }}</pre>
              </div>
            </div>
          </template>
          <template v-else-if="result">
            <div class="action-row">
              <StatusText
                role="status"
                :status="
                  result.status >= 400 ? 'danger' : result.status >= 300 ? 'warning' : 'success'
                "
                :text="'HTTP ' + result.status"
              /><span class="muted">{{ result.ms }} ms</span>
            </div>
            <p v-if="result.requestID">
              {{ t('audit.requestId') }} <code>{{ result.requestID }}</code
              ><CopyButton
                :name="t('audit.requestId')"
                :value="result.requestID"
              />
              <a
                :href="'#logs?request_id=' + encodeURIComponent(result.requestID)"
                target="_blank"
                rel="noopener"
                >{{ t('common.requestLogs') }} ↗</a
              >
            </p>
            <template
              v-if="
                displayRoute?.public_response.mode !== 'single' &&
                result.status >= 200 &&
                result.status < 300
              "
            >
              <p role="status">
                {{
                  busy ? t('stream.connected') : stopped ? t('stream.stopped') : t('stream.ended')
                }}
              </p>
              <p>
                {{ t('stream.firstEvent') }}
                {{ firstEvent === undefined ? '-' : firstEvent + ' ms' }}
              </p>
              <small>{{ t('stream.displayLimit') }}</small>
              <pre class="code-block">{{
                events
                  .map(
                    (e) =>
                      e.ms + ' ms  ' + e.event + (e.id ? ' [' + e.id + ']' : '') + '\n' + e.data,
                  )
                  .join('\n\n')
              }}</pre>
            </template>
            <a
              v-if="download"
              :href="download.url"
              :download="download.name"
              >{{ t('raw.download') }} · {{ download.name }} · {{ download.bytes }} B</a
            >
            <Tabs
              v-if="
                displayRoute?.public_response.mode === 'single' ||
                result.status < 200 ||
                result.status >= 300
              "
              default-active-key="body"
            >
              <TabPane
                key="body"
                :title="t('debugPanel.responseBody')"
              >
                <CopyButton
                  v-if="result.payload && !download"
                  :value="result.payload"
                  :name="t('debugPanel.responseBody')"
                />
                <pre class="code-block">{{
                  result.payload || t('debugPanel.emptyResponseBody')
                }}</pre>
              </TabPane>
              <TabPane
                key="headers"
                :title="t('debugPanel.responseHeaders')"
              >
                <Table
                  v-if="result.headers.length"
                  :data="result.headers"
                  :columns="
                    businessColumns([
                      { title: t('requestEditor.header'), dataIndex: 'name' },
                      { title: t('projectionEditor.value'), dataIndex: 'value' },
                    ])
                  "
                  row-key="name"
                  :bordered="false"
                  :pagination="false"
                  size="small"
                />
                <p v-else>{{ t('debugPanel.noResponseHeadersAvailable') }}</p>
              </TabPane>
            </Tabs>
          </template>
          <EmptyState
            v-else-if="!error && !busy"
            :description="t('debugPanel.awaitResponse')"
          />
          <p
            v-else-if="busy && !result"
            class="request-help"
            role="status"
          >
            {{ t('common.loading') }}
          </p>
        </div>
      </template></Split
    >
    <Modal
      v-if="cancelPath"
      :title="t('task.confirmCancel')"
      :submit="t('task.sendCancelRequest')"
      :submit-disabled="!dataReady"
      :busy="false"
      @close="cancelPath = ''"
      @submit="confirmCancel"
    >
      <p>{{ t('task.cancelRequestEffect') }}</p>
      <Alert
        v-if="!dataReady"
        type="warning"
        >{{ t('pageView.writeUnavailable') }}</Alert
      >
      <code>{{ cancelPath }}</code>
    </Modal>
  </Card>
</template>

<style scoped>
.request-tabs {
  margin-bottom: 16px;
}
.request-help {
  color: var(--color-text-2);
}
.header-parameter {
  display: grid;
  gap: 6px;
}
.send-header {
  display: flex;
  align-items: center;
  flex-direction: row;
  gap: 8px;
}
.debug-grid {
  height: max(480px, calc(100dvh - 220px));
}
.debug-request,
.debug-response {
  height: 100%;
  overflow: auto;
  min-width: 0;
  overscroll-behavior: contain;
  scrollbar-gutter: stable;
}
.debug-grid a {
  color: rgb(var(--primary-6));
  white-space: nowrap;
}
.endpoint-preview a {
  margin-inline-start: auto;
}
.request-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  position: sticky;
  top: 0;
  z-index: 3;
  background: var(--color-bg-2);
  padding-block: 8px 16px;
}
.debug-request {
  padding-inline-end: 8px;
}
.debug-response > :deep(.arco-empty) {
  margin-block: auto;
}
.debug-request :deep(.arco-form-item-help) {
  margin-top: 6px;
}
.debug-request :deep(.arco-form-item:has(.secret-input)) {
  margin-bottom: 20px;
}
.debug-response {
  overflow-wrap: anywhere;
}
.debug-request .request-bar h2 {
  margin: 0;
}
.debug-request h2,
.debug-response h2 {
  margin: 0 0 20px;
}
.endpoint-preview {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  padding: 12px;
  margin-bottom: 20px;
  border: 1px solid var(--color-border-2);
  background: var(--color-fill-1);
}
.endpoint-preview code {
  overflow-wrap: anywhere;
}
.debug-response {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  padding: 20px;
  border: 1px solid var(--color-border-2);
  background: var(--color-fill-1);
}
.debug-response h2 {
  margin-bottom: 4px;
}
.debug-response .code-block {
  max-height: 580px;
  overflow: auto;
}
@media (max-width: 820px) {
  .debug-grid {
    display: block;
    height: auto;
  }
  .debug-grid :deep(.arco-split-pane) {
    width: 100% !important;
    height: auto;
  }
  .debug-grid :deep(.arco-resizebox-trigger),
  .debug-grid :deep(.arco-split-trigger) {
    display: none;
  }
  .debug-request,
  .debug-response {
    height: auto;
    overflow: visible;
  }
  .debug-response {
    margin-top: 16px;
    min-height: 240px;
  }
}
</style>
