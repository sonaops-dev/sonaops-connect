<script setup lang="ts">
import { useConsoleAccess } from '../access'
import { locale, t } from '../../../shared/src/locale'
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { InputNumber, Button, Checkbox, Input, Select, Textarea } from '@arco-design/web-vue'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute, TestEvidence as EvidenceRecord } from '../../../shared/src/api'
import { useAction } from '../../../shared/src/pageData'
import { readEvents } from '../../../shared/src/sse'
import { readRecords } from '../../../shared/src/ndjson'
import TestEvidence from './TestEvidence.vue'
import { admin } from '../consoleAPI'
import OpaqueInput from '../../../shared/src/OpaqueInput.vue'
import { opaqueDraft, opaqueSample } from '../../../shared/src/opaque'

const access = useConsoleAccess()
const props = defineProps<{
  route: APIRoute
  embedded?: boolean
  blocked?: boolean
  loadStatus?: import('../../../shared/src/pageData').LoadStatus
  loadError?: string
  reloadBusy?: boolean
  reload?: () => void
}>()
const emit = defineEmits<{ close: [] }>()
const mode = ref<'simulate' | 'live'>(
  access.can('apis:simulate', 'api', props.route.id) ? 'simulate' : 'live',
)
const upstreamTarget = ref<'published' | 'draft'>('published')
const input = ref('{}')
const idempotencyKey = ref('')
const cursor = ref('')
const bodyDigest = ref('')
const fixture = ref('')
const rawInput = ref(opaqueDraft(props.route.public_request.raw))
const exactUpload = computed(() => props.route.task?.file_input === 'raw_sha256_atomic')
const records = computed(() => props.route.public_response.mode === 'records')
const streaming = computed(() => props.route.public_response.mode !== 'single')
const fixtureLabel = computed(() =>
  t(
    records.value
      ? 'stream.fixtureRecords'
      : streaming.value
        ? 'stream.fixtureEvents'
        : 'testWorkbench.upstreamFixtureJson',
  ),
)
const rawFixture = ref(opaqueDraft(props.route.public_response.raw))
const fixtureStatus = ref(200)
const liveConfirmation = ref(false)
const submitted = ref<unknown>()
const testedRevision = ref<string>()
const testedStream = ref(false)
const testedMode = ref<'simulate' | 'live'>('simulate')
const simulatedResponse = ref<{ status: number; body?: unknown }>()
const result = ref<{
  mode: string
  evidence?: EvidenceRecord | null
  target?: {
    kind: 'published' | 'draft'
    upstream_id: string
    revision?: string
    digest: string
    draft_generation?: number
  }
  request_id: string
  upstream_request?: unknown
  upstream_response?: unknown
  response?: { status: number; code: string; message: string; data: unknown }
  validation?: { code: string; message: string; field?: string }
}>()
const selected = ref('public-response')
const events = ref<{ event: string; data: string; id: string; ms: number }[]>([])
const firstEvent = ref<number>()
const controller = shallowRef<AbortController>()
onBeforeUnmount(() => controller.value?.abort())
const { busy, error, run } = useAction()
function hasWork() {
  return (
    input.value.trim() !== '{}' ||
    !!fixture.value ||
    !!idempotencyKey.value ||
    !!cursor.value ||
    !!bodyDigest.value ||
    !!rawInput.value.file ||
    !!rawInput.value.text ||
    !!rawFixture.value.file ||
    !!rawFixture.value.text ||
    fixtureStatus.value !== 200 ||
    !!result.value ||
    !!events.value.length
  )
}
function isBusy() {
  return busy.value
}
defineExpose({ hasWork, isBusy })
watch(upstreamTarget, () => {
  result.value = undefined
  events.value = []
  liveConfirmation.value = false
})
const tabs = computed(() => [
  { id: 'public-input', label: t('testWorkbench.publicInput'), value: submitted.value },
  {
    id: 'upstream-request',
    label: t('routeForm.upstreamRequest'),
    value: result.value?.upstream_request,
  },
  {
    id: 'upstream-response',
    label: t('testWorkbench.upstreamResponse'),
    value: result.value?.upstream_response ?? simulatedResponse.value,
  },
  { id: 'public-response', label: t('routeForm.publicResponse'), value: result.value?.response },
])
const activeView = computed(() => tabs.value.find((tab) => tab.id === selected.value))

function parse(raw: string, label: string) {
  try {
    return JSON.parse(raw) as unknown
  } catch {
    throw new Error(t('testWorkbench.invalidJson', { label }))
  }
}

function test() {
  if (busy.value || props.blocked) return
  if (mode.value === 'live' && !liveConfirmation.value) return
  testedRevision.value = props.route.revision
  testedStream.value = streaming.value
  testedMode.value = mode.value
  result.value = undefined
  submitted.value = undefined
  simulatedResponse.value = undefined
  selected.value = 'public-response'
  return run(async () => {
    const parsed = parse(input.value, t('testWorkbench.publicInput'))
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed))
      throw new Error(t('testWorkbench.publicInputMustBeAJsonObject'))
    const publicInput = parsed as Record<string, unknown>
    const publicFields = ['path', 'query', 'headers', 'body', 'raw']
    if (Object.keys(publicInput).some((field) => !publicFields.includes(field)))
      throw new Error(t('testWorkbench.publicInputAcceptsOnlyPathQueryHeadersAnd'))
    if (props.route.public_request.raw && (rawInput.value.file || rawInput.value.text))
      publicInput.raw = await opaqueSample(
        rawInput.value,
        props.route.public_request.raw,
        exactUpload.value,
      )
    const fixtureValue =
      mode.value === 'simulate' && props.route.public_response.raw
        ? await opaqueSample(rawFixture.value, props.route.public_response.raw)
        : mode.value === 'simulate' && fixture.value.trim()
          ? parse(fixture.value, t('testWorkbench.upstreamFixture'))
          : undefined
    if (mode.value === 'simulate' && streaming.value && !Array.isArray(fixtureValue))
      throw new Error(t(records.value ? 'stream.fixtureRecords' : 'stream.fixtureArray'))
    const test = {
      upstream_target: upstreamTarget.value,
      idempotency_key: idempotencyKey.value.trim() || undefined,
      ...(mode.value === 'live'
        ? { confirm_live: true }
        : {
            upstream_status: fixtureStatus.value,
            ...(props.route.public_response.raw
              ? { upstream_raw: fixtureValue }
              : streaming.value
                ? records.value
                  ? { upstream_records: fixtureValue }
                  : { upstream_events: fixtureValue }
                : { upstream_body: fixtureValue }),
          }),
    }
    const requestHeaders = { ...(publicInput.headers as Record<string, unknown> | undefined) }
    const showHeaders = Object.fromEntries(
      Object.entries(requestHeaders).filter(
        ([name]) => !['last-event-id', 'content-digest'].includes(name.toLowerCase()),
      ),
    )
    if (props.route.stream_policy?.resume === 'upstream_cursor' && cursor.value) {
      if (!/^[!-~]{1,256}$/.test(cursor.value) || cursor.value.includes(','))
        throw new Error(t('stream.invalidCursor'))
      requestHeaders['Last-Event-ID'] = [cursor.value]
    }
    if (exactUpload.value && bodyDigest.value.trim()) {
      const digest = bodyDigest.value.trim()
      if (!/^sha-256=:[A-Za-z0-9+/]{43}=:$/.test(digest)) throw new Error(t('task.digestRequired'))
      requestHeaders['Content-Digest'] = [digest]
    }
    if (Object.keys(requestHeaders).length) publicInput.headers = requestHeaders
    submitted.value = { ...publicInput, headers: showHeaders }
    if (mode.value === 'simulate')
      simulatedResponse.value = { status: fixtureStatus.value, body: fixtureValue }
    if (mode.value === 'live' && streaming.value) {
      controller.value = new AbortController()
      const signal = controller.value.signal
      events.value = []
      firstEvent.value = undefined
      const start = performance.now()
      const media = records.value ? 'application/x-ndjson' : 'text/event-stream'
      const response = await fetch('/manage/admin/apis/' + props.route.id + '/test/stream', {
        method: 'POST',
        credentials: 'same-origin',
        redirect: 'error',
        cache: 'no-store',
        headers: { Accept: media, 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...publicInput, ...test, mode: 'live' }),
        signal,
      })
      if (!response.ok) {
        const error = await response.json()
        throw new Error(error.message || 'Request failed')
      }
      if (!response.body || !response.headers.get('Content-Type')?.startsWith(media))
        throw new Error(t('stream.invalidResponse'))
      result.value = {
        mode: 'live',
        request_id: response.headers.get('X-Request-ID') ?? '',
        target: {
          kind: response.headers.get('X-Sonaops-Test-Upstream-Target') as 'published' | 'draft',
          upstream_id: props.route.upstream_id,
          revision: response.headers.get('X-Sonaops-Test-Upstream-Revision') || undefined,
          digest: response.headers.get('X-Sonaops-Test-Upstream-Digest') || '',
          draft_generation:
            Number(response.headers.get('X-Sonaops-Test-Upstream-Draft-Generation')) || undefined,
        },
      }
      const add = (event: { event: string; data: string; id: string }) => {
        const ms = Math.round(performance.now() - start)
        firstEvent.value ??= ms
        events.value.push({ ...event, ms })
        if (events.value.length > 200) events.value.shift()
      }
      if (records.value)
        await readRecords(
          response.body,
          (record) => add({ event: '', data: JSON.stringify(record), id: '' }),
          signal,
        )
      else await readEvents(response.body, add, signal)
      liveConfirmation.value = false
      return
    }
    result.value = await admin.send('apis/' + props.route.id + '/test', 'POST', {
      ...publicInput,
      ...test,
      mode: mode.value,
    })
    liveConfirmation.value = false
  }).finally(() => {
    controller.value = undefined
  })
}
</script>

<template>
  <PageView
    :title="t('testWorkbench.testRoute', { name: route.name })"
    :description="route.method + ' ' + route.path"
    :load-status="loadStatus"
    :load-error="loadError"
    :reload-busy="reloadBusy"
    :reload="reload"
  >
    <template
      v-if="!embedded"
      #actions
      ><Button @click="emit('close')">{{ t('importCandidates.backToApis') }}</Button></template
    >
    <div class="test-layout">
      <section class="panel padded">
        <h2>{{ locale === 'zh-CN' ? '测试请求' : 'Test request' }}</h2>
        <p
          v-if="blocked"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <component
          :is="embedded ? 'div' : 'form'"
          class="dialog-form"
          @submit.prevent="test"
        >
          <div class="form-grid">
            <div style="display: grid; gap: 6px; font-size: 13px">
              <span>{{ t('testWorkbench.testMode') }}</span
              ><Select
                v-model="mode"
                :disabled="busy"
                :aria-label="t('testWorkbench.testMode')"
                :options="[
                  {
                    label: t('testWorkbench.simulateWithAJsonFixture'),
                    value: 'simulate',
                    disabled: !access.can('apis:simulate', 'api', route.id),
                  },
                  {
                    label: t('testWorkbench.invokeTheRegisteredUpstream'),
                    value: 'live',
                    disabled: !access.can('apis:test', 'api', route.id),
                  },
                ]"
              />
            </div>
            <div class="select-field">
              <span>{{ t('testWorkbench.target') }}</span
              ><Select
                v-model="upstreamTarget"
                :disabled="busy"
                :aria-label="t('testWorkbench.target')"
                :options="[
                  { value: 'published', label: t('testWorkbench.publishedTarget') },
                  {
                    value: 'draft',
                    label: t('testWorkbench.draftTarget'),
                    disabled: !access.can('upstreams:test', 'upstream', route.upstream_id),
                  },
                ]"
              />
            </div>
            <label v-if="mode === 'simulate'"
              >{{ t('testWorkbench.upstreamFixtureStatus')
              }}<InputNumber
                :placeholder="t('forms.enterNumber')"
                v-model="fixtureStatus"
                :precision="0"
                :min="200"
                :max="599"
                :input-attrs="{ required: true }"
            /></label>
          </div>
          <small v-if="mode === 'simulate'">{{
            locale === 'zh-CN'
              ? '使用下方模拟响应，不访问真实上游。'
              : 'Uses the fixture below without contacting the upstream.'
          }}</small>
          <label
            >{{ t('testWorkbench.idempotencyKey')
            }}<Input
              :placeholder="t('forms.enterValue', { field: t('testWorkbench.idempotencyKey') })"
              v-model="idempotencyKey"
              :aria-label="t('testWorkbench.idempotencyKey')"
              :max-length="128"
          /></label>
          <label>
            {{ t('testWorkbench.publicInputJson') }}
            <Textarea
              v-model="input"
              placeholder='{"path":{},"query":{},"headers":{}}'
              :textarea-attrs="{
                'aria-label': t('testWorkbench.publicInputJson'),
                rows: 5,
                required: true,
                spellcheck: false,
              }"
            />
            <small>{{ t('testWorkbench.usePathQueryHeadersAndBodyKeysQuery') }}</small>
          </label>
          <OpaqueInput
            v-if="route.public_request.raw"
            v-model="rawInput"
            :spec="route.public_request.raw"
            :exact-file="exactUpload"
            sample
          />
          <label v-if="route.stream_policy?.resume === 'upstream_cursor'">
            {{ t('stream.lastEventID') }}
            <Input
              :placeholder="t('forms.enterValue', { field: t('stream.lastEventID') })"
              v-model="cursor"
              type="password"
              :input-attrs="{
                'aria-label': t('stream.lastEventID'),
                autocomplete: 'off',
                maxlength: 256,
              }"
            />
          </label>
          <label v-if="exactUpload">
            Content-Digest
            <Input
              :placeholder="t('forms.digestExample')"
              v-model="bodyDigest"
              :input-attrs="{ 'aria-label': 'Content-Digest' }"
            />
          </label>
          <fieldset v-if="mode === 'simulate' && route.public_response.raw">
            <legend>{{ t('raw.upstreamFixture') }}</legend>
            <OpaqueInput
              v-model="rawFixture"
              :spec="route.public_response.raw"
              sample
            />
          </fieldset>
          <label v-else-if="mode === 'simulate'">
            {{ fixtureLabel }}
            <Textarea
              v-model="fixture"
              placeholder='{"id":"123"}'
              :textarea-attrs="{
                'aria-label': fixtureLabel,
                rows: 5,
                spellcheck: false,
              }"
            />
          </label>
          <Checkbox
            v-if="mode === 'live'"
            v-model="liveConfirmation"
            >{{
              t('testWorkbench.confirmLiveRequest', { method: route.upstream_method })
            }}</Checkbox
          >
          <p
            v-if="error"
            class="error-notice"
            role="alert"
          >
            {{ error }}
          </p>
          <div>
            <Button
              type="primary"
              :html-type="embedded ? 'button' : 'submit'"
              :loading="busy"
              @click="embedded && test()"
              :disabled="blocked || (mode === 'live' && !liveConfirmation)"
              >{{
                mode === 'live'
                  ? t('testWorkbench.sendLiveRequest')
                  : t('testWorkbench.runSimulation')
              }}</Button
            ><Button
              v-if="busy && controller"
              @click="controller?.abort()"
              >{{ t('stream.stop') }}</Button
            >
          </div>
        </component>
      </section>
      <section
        v-if="result"
        class="panel padded"
      >
        <div class="action-row">
          <h2>{{ t('testWorkbench.testResult') }}</h2>
          <code>{{ result.request_id }}</code>
        </div>
        <div
          class="action-row"
          v-if="result.response"
        >
          <span
            >HTTP <strong>{{ result.response.status }}</strong></span
          >
          <span
            >{{ locale === 'zh-CN' ? '公开结果码' : 'Public result code' }}
            <code>{{ result.response.code }}</code></span
          >
        </div>
        <p
          v-if="testedRevision !== route.revision"
          class="error-notice"
          role="status"
        >
          {{ t('testWorkbench.resultPreviousRevision') }}
        </p>
        <details v-if="result.target">
          <summary>
            <strong>{{
              result.target.kind === 'draft'
                ? t('testWorkbench.draftTarget')
                : t('testWorkbench.publishedTarget')
            }}</strong>
          </summary>
          <code>{{ result.target.revision || result.target.digest }}</code>
        </details>
        <p v-if="result.target?.kind === 'draft'">{{ t('testWorkbench.draftEvidence') }}</p>
        <TestEvidence
          :evidence="result.evidence"
          :revision="route.revision"
          :upstream-revision="route.upstream_revision"
        />
        <p
          v-if="result.validation"
          class="error-notice"
          role="alert"
        >
          {{ result.validation.code }} · {{ result.validation.message }}
          <code v-if="result.validation.field">{{ result.validation.field }}</code>
        </p>
        <template v-if="testedStream && testedMode === 'live'">
          <p>
            {{ t('stream.firstEvent') }} {{ firstEvent === undefined ? '-' : firstEvent + ' ms' }}
          </p>
          <small>{{ t('stream.displayLimit') }}</small>
          <pre class="code-block">{{
            events.map((e) => e.ms + ' ms ' + e.event + '\n' + e.data).join('\n\n')
          }}</pre>
        </template>
        <div
          class="action-row result-views"
          role="group"
          :aria-label="t('testWorkbench.testResultViews')"
        >
          <Button
            v-for="tab in tabs"
            :key="tab.id"
            :aria-pressed="selected === tab.id"
            :type="selected === tab.id ? 'primary' : 'outline'"
            @click="selected = tab.id"
          >
            {{ tab.label }}
          </Button>
        </div>
        <template v-if="activeView">
          <pre
            v-if="activeView.value !== undefined"
            class="code-block"
            >{{ JSON.stringify(activeView.value, null, 2) }}</pre
          >
          <p v-else>
            {{ t('testWorkbench.noResultForView', { view: activeView.label.toLowerCase() }) }}
          </p>
        </template>
      </section>
    </div></PageView
  >
</template>

<style scoped>
.test-layout {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(450px, 100%), 1fr));
  gap: 16px;
  align-items: start;
  overflow-wrap: anywhere;
}
.test-layout section {
  min-width: 0;
}
.test-layout .form-grid {
  grid-template-columns: repeat(auto-fit, minmax(min(200px, 100%), 1fr));
}
.test-layout h2 {
  font-size: 16px;
  margin: 0 0 12px;
}
.test-layout .dialog-form {
  max-width: 920px;
}
.test-layout :deep(textarea) {
  font-family: ui-monospace, monospace;
}
.select-field {
  display: grid;
  gap: 6px;
}
.live-confirm {
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 8px;
}
.result-views {
  margin-block: 12px;
}
</style>
