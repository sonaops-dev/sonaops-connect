<script setup lang="ts">
import { t } from '../../shared/src/locale'
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Form,
  FormItem,
  Input,
  InputPassword,
  Select,
  TabPane,
  Table,
  Tabs,
  Tag,
  Textarea,
} from '@arco-design/web-vue'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { readEvents } from '../../shared/src/sse'
import EmptyState from '../../shared/src/EmptyState.vue'
import { message } from '../../shared/src/api'
import type { PublicAPI } from '../../shared/src/api'
import OpaqueInput from '../../shared/src/OpaqueInput.vue'
import { opaqueDraft, opaqueBody, boundedDownload, downloadName } from '../../shared/src/opaque'

const props = defineProps<{ catalog: PublicAPI[]; selected: string }>()
const apiID = ref(props.selected)
const route = computed(() => props.catalog.find((row) => row.id === apiID.value))
const parameters = ref<Record<string, string>>({})
const query = ref('')
const headerValues = ref<Record<string, string>>({})
const sendHeaders = ref<Record<string, boolean>>({})
const body = ref('')
const rawInput = ref(opaqueDraft(route.value?.public_request.raw))
const download = ref<{ url: string; name: string; bytes: number }>()
function clearDownload() {
  if (download.value) URL.revokeObjectURL(download.value.url)
  download.value = undefined
}
const token = ref('')
const idempotencyKey = ref('')
const taskID = ref('')
const taskState = ref('')
const taskFamily = ref('')
async function chooseTaskOperation(peer: PublicAPI) {
  const id = taskID.value
  const key = idempotencyKey.value
  apiID.value = peer.id || ''
  await nextTick()
  parameters.value = peer.task?.role === 'lookup' ? { key } : { id }
}

const busy = ref(false)
let controller: AbortController | undefined
const events = ref<{ event: string; data: string; id: string; ms: number }[]>([])
const firstEvent = ref<number>()
const stopped = ref(false)
function stop() {
  stopped.value = true
  controller?.abort()
}
onBeforeUnmount(() => {
  stop()
  clearDownload()
})
const error = ref('')
const result = ref<{
  status: number
  requestID: string
  ms: number
  payload: string
  headers: { name: string; value: string }[]
}>()
const supportedHeaders = computed(() =>
  Object.entries(route.value?.public_request.headers ?? {}).filter(([name]) =>
    /^X-Api-Param-/i.test(name),
  ),
)
const unsupportedHeaders = computed(() =>
  Object.keys(route.value?.public_request.headers ?? {}).filter(
    (name) => !/^X-Api-Param-/i.test(name),
  ),
)
const placeholders = computed(() =>
  Array.from(route.value?.path.matchAll(/\{([-_A-Za-z0-9]+)\}/g) ?? [], (entry) => entry[1]),
)
watch(apiID, () => {
  stop()
  events.value = []
  parameters.value = {}
  query.value = ''
  headerValues.value = {}
  sendHeaders.value = {}
  body.value = ''
  rawInput.value = opaqueDraft(route.value?.public_request.raw)
  clearDownload()
  result.value = undefined
  error.value = ''
})
watch(
  () => props.selected,
  (value) => {
    apiID.value = value
  },
)
async function run() {
  const active = route.value
  if (!active || busy.value) return
  error.value = ''
  clearDownload()
  result.value = undefined
  events.value = []
  firstEvent.value = undefined
  stopped.value = false
  if (!token.value.trim()) {
    error.value = t('debugPanel.enterABearerToken')
    return
  }
  if (
    active.public_request.body_required &&
    active.public_request.raw &&
    !rawInput.value.file &&
    !rawInput.value.text.trim()
  ) {
    error.value = t('raw.required')
    return
  }
  if (active.public_request.body_required && !active.public_request.raw && !body.value.trim()) {
    error.value = t('debugPanel.enterAJsonBody')
    return
  }
  busy.value = true
  try {
    const path = active.path.replace(/\{([-_A-Za-z0-9]+)\}/g, (_match, key: string) => {
      const value = parameters.value[key]
      if (!value || value === '.' || value === '..' || /[/\\\x00\r\n]/.test(value))
        throw new Error(t('debugPanel.invalidPathParameter', { name: key }))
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
    const streaming = active.public_response.mode === 'events'
    const headers = new Headers({
      Accept: streaming
        ? 'text/event-stream'
        : active.public_response.raw?.media_types.join(', ') || 'application/json',
      Authorization: 'Bearer ' + token.value.trim(),
    })
    if (active.call_policy?.idempotency) {
      if (!idempotencyKey.value.trim()) throw new Error(t('task.keyRequired'))
      headers.set('Idempotency-Key', idempotencyKey.value.trim())
    }
    for (const [name, parameter] of Object.entries(active.public_request.headers ?? {})) {
      if (!/^X-Api-Param-/i.test(name)) continue
      if (parameter.required || sendHeaders.value[name])
        headers.set(name, headerValues.value[name] ?? '')
    }
    let data: BodyInit | undefined
    if (active.public_request.body && body.value.trim()) {
      try {
        JSON.parse(body.value)
        data = body.value
      } catch {
        throw new Error(t('debugPanel.requestBodyMustContainValidJson'))
      }
      headers.set('Content-Type', 'application/json')
    }
    if (active.public_request.raw) {
      const raw = opaqueBody(rawInput.value, active.public_request.raw)
      data = raw.body
      if (raw.contentType) headers.set('Content-Type', raw.contentType)
    }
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
    if (streaming && response.ok) {
      if (
        response.headers.get('Content-Type')?.split(';')[0].trim() !== 'text/event-stream' ||
        !response.body
      )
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
      await readEvents(
        response.body,
        (event) => {
          const ms = Math.round(performance.now() - start)
          if (event.event === active.stream_policy?.completion_event) completed = true
          if (event.event === active.stream_policy?.error_event) streamError = true
          firstEvent.value ??= ms
          events.value.push({ ...event, ms })
          if (events.value.length > 200) events.value.shift()
          if (result.value) result.value.ms = ms
        },
        controller.signal,
      )
      if (
        !stopped.value &&
        (streamError || (active.stream_policy?.kind === 'finite' && !completed))
      )
        throw new Error(t('stream.incomplete'))
      return
    }
    if (response.ok && active.public_response.raw) {
      const blob = await boundedDownload(response)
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
    let formatted = payload
    let requestID = response.headers.get('X-Request-Id') ?? ''
    try {
      const value = JSON.parse(payload)
      requestID ||= value?.request_id || ''
      if (active.task && value?.code === 'OK' && typeof value.data?.task_id === 'string') {
        taskID.value = value.data.task_id
        taskState.value = value.data.state
        taskFamily.value = active.task.family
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
</script>

<template>
  <Card :bordered="false">
    <EmptyState
      v-if="!catalog.length"
      :title="t('debugPanel.noApisToDebug')"
      :detail="t('debugPanel.publishedApisAppearHereUseAnAuthorizedApplication')"
    />
    <div
      v-else
      class="debug-grid"
    >
      <Form
        :model="{}"
        layout="vertical"
        @submit="run"
      >
        <h2>{{ t('audit.request') }}</h2>
        <FormItem
          label="API"
          required
        >
          <Select
            v-model="apiID"
            :disabled="busy"
            aria-label="API"
            :placeholder="t('debugPanel.selectAPublishedApi')"
            :options="
              catalog.map((item) => ({
                value: item.id ?? '',
                label: item.method + ' ' + item.path,
              }))
            "
          />
        </FormItem>
        <Alert v-if="route?.task">{{ t('task.semantics') }}</Alert>
        <FormItem
          v-if="route?.call_policy?.idempotency"
          label="Idempotency-Key"
          required
        >
          <Input
            v-model="idempotencyKey"
            :input-attrs="{ 'aria-label': 'Idempotency-Key', maxlength: 128 }"
          />
        </FormItem>
        <section v-if="route?.task && taskID && taskFamily === route.task.family">
          <p>
            <code>{{ taskID }}</code> · {{ taskState }}
          </p>
          <Button
            v-for="peer in catalog.filter(
              (a) => a.task?.family === taskFamily && a.task?.role !== 'submit',
            )"
            :key="peer.id"
            :disabled="busy"
            @click="chooseTaskOperation(peer)"
            >{{ peer.task?.role }}</Button
          >
        </section>
        <Tabs
          default-active-key="parameters"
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
              <Input
                v-model="parameters[parameter]"
                :placeholder="t('debugPanel.enterAPathValue')"
                :input-attrs="{ 'aria-label': t('debugPanel.pathParameter', { name: parameter }) }"
              />
            </FormItem>
            <FormItem :label="t('debugPanel.queryParameters')"
              ><Input
                v-model="query"
                placeholder="key=value&limit=10"
                :input-attrs="{ 'aria-label': t('debugPanel.queryParameters') }"
            /></FormItem>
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
              v-if="route?.public_request.raw"
              v-model="rawInput"
              :spec="route.public_request.raw"
            />
            <FormItem
              v-else-if="route?.public_request.body"
              :label="t('requestEditor.jsonBody')"
              :required="route.public_request.body_required"
            >
              <Textarea
                v-model="body"
                :auto-size="{ minRows: 6 }"
                placeholder="{}"
                :textarea-attrs="{ 'aria-label': t('requestEditor.jsonBody'), spellcheck: false }"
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
              <InputPassword
                v-model="token"
                :input-attrs="{ 'aria-label': t('debugPanel.bearerToken'), autocomplete: 'off' }"
              />
            </FormItem>
            <Button
              :disabled="!token"
              @click="token = ''"
              >{{ t('debugPanel.clearToken') }}</Button
            >
          </TabPane>
        </Tabs>
        <div class="action-row">
          <Button
            type="primary"
            html-type="submit"
            :loading="busy"
            :disabled="!route"
            >{{ t('debugPanel.sendRequest') }}</Button
          ><Button
            v-if="busy"
            @click="stop"
            >{{ t('stream.stop') }}</Button
          >
        </div>
      </Form>
      <div
        class="debug-response"
        aria-live="polite"
      >
        <h2>{{ t('debugPanel.response') }}</h2>
        <Alert
          v-if="error"
          type="error"
          role="alert"
          >{{ error }}</Alert
        >
        <template v-if="result">
          <div class="action-row">
            <Tag :color="result.status < 400 ? 'green' : 'red'">HTTP {{ result.status }}</Tag
            ><span class="muted">{{ result.ms }} ms</span>
          </div>
          <p v-if="result.requestID">
            {{ t('audit.requestId') }} <code>{{ result.requestID }}</code>
          </p>
          <template v-if="route?.public_response.mode === 'events'">
            <p>
              {{ busy ? t('stream.connected') : stopped ? t('stream.stopped') : t('stream.ended') }}
              · {{ t('stream.firstEvent') }}
              {{ firstEvent === undefined ? '—' : firstEvent + ' ms' }}
            </p>
            <small>{{ t('stream.displayLimit') }}</small>
            <pre class="code-block">{{
              events
                .map(
                  (e) => e.ms + ' ms  ' + e.event + (e.id ? ' [' + e.id + ']' : '') + '\n' + e.data,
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
            v-if="route?.public_response.mode !== 'events'"
            default-active-key="body"
          >
            <TabPane
              key="body"
              :title="t('debugPanel.responseBody')"
            >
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
                :columns="[
                  { title: t('requestEditor.header'), dataIndex: 'name' },
                  { title: t('projectionEditor.value'), dataIndex: 'value' },
                ]"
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
          v-else
          :title="t('debugPanel.noResponseYet')"
          :detail="t('debugPanel.sendARequestToSeeItsHttpStatus')"
        />
      </div>
    </div>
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
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 24px;
}
.debug-response {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}
.debug-response .code-block {
  max-height: 580px;
}
@media (max-width: 820px) {
  .debug-grid {
    grid-template-columns: 1fr;
  }
}
</style>
