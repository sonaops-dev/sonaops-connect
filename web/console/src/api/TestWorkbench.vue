<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { Badge, Button, Checkbox, Input, Radio, RadioGroup } from '@arco-design/web-vue'
import { IconArrowLeft } from '@arco-design/web-vue/es/icon'
import { useConsoleAccess } from '../access'
import { t, locale } from '../../../shared/src/locale'
import HttpCompare from './HttpCompare.vue'
import {
  httpRequest,
  httpResponse,
  publicResponse,
  type MappedRequest,
  type MappedResponse,
} from './httpPresentation'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute, RawSample, TestEvidence as EvidenceRecord } from '../../../shared/src/api'
import { uiMessage } from '../../../shared/src/api'
import { useAction } from '../../../shared/src/pageData'
import { readEvents } from '../../../shared/src/sse'
import { readRecords } from '../../../shared/src/ndjson'
import { opaqueDraft, opaqueSample } from '../../../shared/src/opaque'
import OpaqueInput from '../../../shared/src/OpaqueInput.vue'
import TestEvidence from './TestEvidence.vue'
import TestRequestEditor from './TestRequestEditor.vue'
import TestFixtureEditor from './TestFixtureEditor.vue'
import { admin, type WorkbenchUpstream } from '../consoleAPI'
import { upstreamAddress, upstreamAuthOptions } from '../upstreamPresentation'

type Mode = 'simulate' | 'live'
type Target = 'applied' | 'pending'
type ServerExecution = 'prepared' | 'responded' | 'rejected'
type Execution = ServerExecution | 'failed' | 'streaming' | 'ended' | 'cancelled'
type TestTarget = {
  kind: Target
  upstream_id: string
  revision?: string
  digest: string
  draft_generation?: number
}
type TestResult = {
  mode: Mode
  evidence?: EvidenceRecord | null
  target?: TestTarget
  request_id: string
  upstream_request?: MappedRequest
  upstream_response?: unknown
  response?: MappedResponse
  validation?: { code: string; message: string; field?: string }
}

const access = useConsoleAccess()
const props = defineProps<{
  route: APIRoute
  upstream?: WorkbenchUpstream
  embedded?: boolean
  blocked?: boolean
  prepare?: () => Promise<boolean>
  saving?: boolean
  locked?: boolean
  lastEvidence?: EvidenceRecord | null
  loadStatus?: import('../../../shared/src/pageData').LoadStatus
  loadError?: string
  reloadBusy?: boolean
  reload?: () => void
}>()
const emit = defineEmits<{ close: []; evidence: [record: EvidenceRecord] }>()
const canSimulate = computed(() => access.can('apis:simulate', 'api', props.route.id))
const canInvoke = computed(() => access.can('apis:test', 'api', props.route.id))
const mode = ref<Mode>(canSimulate.value ? 'simulate' : 'live')
const modeAllowed = computed(() =>
  mode.value === 'simulate' ? canSimulate.value : canInvoke.value,
)
const usePending = ref(false)
const canTestPending = computed(
  () =>
    !!props.upstream?.pending && access.can('upstreams:test', 'upstream', props.route.upstream_id),
)
const liveTarget = computed<Target>(() =>
  usePending.value && canTestPending.value ? 'pending' : 'applied',
)
const liveConfiguration = computed(() =>
  liveTarget.value === 'pending' ? props.upstream?.pending : props.upstream?.applied,
)
const liveTargetUnavailable = computed(() => {
  if (mode.value !== 'live' || !props.upstream) return ''
  if (!props.upstream.enabled) return 'testWorkbench.upstreamDisabled'
  if (liveTarget.value === 'applied' && !props.upstream.applied)
    return 'testWorkbench.noAppliedTarget'
  return ''
})
const liveAuth = computed(
  () =>
    upstreamAuthOptions().find(
      (option) => option.value === liveConfiguration.value?.authentication.type,
    )?.label,
)
const liveConfirmation = ref(false)
const input = ref<string | null>(null)
const fixture = ref<string | null>(null)
const customStatusEdited = ref(false)
const fixtureScenario = ref<'success' | 'error' | 'custom'>('success')
const sse = computed(() => props.route.public_response.mode === 'events')
const initialFixtureStatus = computed(() => {
  const status = props.route.outcome.success_statuses?.[0] ?? 200
  return sse.value || status < 200 ? 200 : status
})
const fixtureStatus = ref(initialFixtureStatus.value)
const requestEditor = ref<InstanceType<typeof TestRequestEditor>>()
const fixtureEditor = ref<InstanceType<typeof TestFixtureEditor>>()
const idempotencyKey = ref('')
const cursor = ref('')
const bodyDigest = ref('')
const rawInput = ref(opaqueDraft(props.route.public_request.raw))
const rawFixture = ref(opaqueDraft(props.route.public_response.raw))
const exactUpload = computed(() => props.route.task?.file_input === 'raw_sha256_atomic')
const allowsCursor = computed(() => props.route.stream_policy?.resume === 'upstream_cursor')
const needsIdempotency = computed(() => !!props.route.call_policy?.idempotency)
const records = computed(() => props.route.public_response.mode === 'records')
const streaming = computed(() => records.value || sse.value)

const result = ref<TestResult>()
const submitted = ref<Record<string, unknown>>()
const simulatedResponse = ref<{ status: number; body: unknown }>()
const execution = ref<Execution>()
const elapsed = ref<number>()
const streamHTTPStatus = ref<number>()
const events = ref<{ event: string; data: string; ms: number }[]>([])
const firstEvent = ref<number>()
const controller = shallowRef<AbortController>()
const { busy, error, run } = useAction()
const disabled = computed(() => !!props.blocked || !!props.saving || !!props.locked || busy.value)
const canRun = computed(
  () =>
    !disabled.value &&
    modeAllowed.value &&
    (!!props.prepare ||
      (!liveTargetUnavailable.value && (mode.value !== 'live' || liveConfirmation.value))),
)
const executionPresentation = {
  prepared: { label: 'testWorkbench.executionPrepared', badge: 'normal' },
  responded: { label: 'testWorkbench.executionResponded', badge: 'normal' },
  rejected: { label: 'testWorkbench.executionRejected', badge: 'warning' },
  failed: { label: 'testWorkbench.executionFailed', badge: 'danger' },
  streaming: { label: 'testWorkbench.executionStreaming', badge: 'processing' },
  ended: { label: 'testWorkbench.executionEnded', badge: 'normal' },
  cancelled: { label: 'testWorkbench.executionCancelled', badge: 'normal' },
} as const
const streamPresentation = computed(() => streamHTTPStatus.value !== undefined)
const responseStatus = computed(() => result.value?.response?.status ?? streamHTTPStatus.value)
const compareResponse = computed(
  () =>
    !!(
      simulatedResponse.value &&
      result.value?.response &&
      props.route.public_response.format === 'json'
    ),
)
const diagnostics = computed(() => simulatedResponse.value ?? result.value?.upstream_response)
const routeIdentity = computed(() =>
  JSON.stringify([
    props.route.id,
    props.route.revision,
    props.route.generation,
    props.route.method,
    props.route.path,
    props.route.upstream_id,
    props.route.upstream_method,
    props.route.upstream_path,
    props.route.public_request,
    props.route.upstream_request,
    props.route.bindings,
    props.route.public_response,
    props.route.outcome,
    props.route.call_policy,
    props.route.governance,
    props.route.timeout_ms,
    props.route.rate_per_minute,
  ]),
)
const targetIdentity = computed(() =>
  JSON.stringify([
    mode.value === 'live' ? props.upstream?.enabled : undefined,
    props.upstream?.applied?.revision,
    liveTarget.value === 'pending' ? props.upstream?.pendingGeneration : undefined,
    liveConfiguration.value && [
      upstreamAddress(liveConfiguration.value),
      liveConfiguration.value.authentication,
      liveConfiguration.value.client_tls,
      liveConfiguration.value.caller_identity,
    ],
  ]),
)
let contextVersion = 0

function resetResult() {
  result.value = undefined
  submitted.value = undefined
  simulatedResponse.value = undefined
  execution.value = undefined
  elapsed.value = undefined
  streamHTTPStatus.value = undefined
  events.value = []
  firstEvent.value = undefined
  error.value = ''
}

function invalidateRequest() {
  contextVersion++
  controller.value?.abort()
  liveConfirmation.value = false
  resetResult()
}

watch(
  [mode, () => props.route.id, () => props.route.upstream_id],
  () => {
    usePending.value = false
  },
  { flush: 'sync' },
)
watch([sse, initialFixtureStatus], ([isSSE, status], [, previous]) => {
  if (isSSE || fixtureStatus.value === previous) fixtureStatus.value = status
  if (isSSE) fixtureScenario.value = 'success'
})
watch(
  canTestPending,
  (allowed) => {
    if (!allowed) usePending.value = false
  },
  { flush: 'sync' },
)
watch(
  [
    mode,
    liveTarget,
    modeAllowed,
    routeIdentity,
    targetIdentity,
    () => props.blocked,
    () => !!props.prepare,
    () => requestEditor.value?.requestText,
    idempotencyKey,
    cursor,
    bodyDigest,
    rawInput,
    () => (mode.value === 'simulate' ? fixtureEditor.value?.fixtureText : undefined),
    () => (mode.value === 'simulate' ? fixtureScenario.value : undefined),
    () => (mode.value === 'simulate' ? fixtureStatus.value : undefined),
    () => (mode.value === 'simulate' ? rawFixture.value : undefined),
  ],
  invalidateRequest,
  { deep: true, flush: 'sync' },
)
onBeforeUnmount(() => {
  contextVersion++
  controller.value?.abort()
})

function hasWork() {
  return (
    input.value !== null ||
    fixture.value !== null ||
    !!idempotencyKey.value ||
    !!cursor.value ||
    !!bodyDigest.value ||
    !!rawInput.value.file ||
    !!rawInput.value.text ||
    !!rawFixture.value.file ||
    !!rawFixture.value.text ||
    (customStatusEdited.value && fixtureScenario.value === 'custom')
  )
}
defineExpose({ hasWork, isBusy: () => busy.value })

function rawSummary(sample: RawSample | undefined) {
  if (!sample) return undefined
  return {
    content_type: sample.content_type,
    bytes:
      3 * (sample.base64.length / 4) -
      (sample.base64.endsWith('==') ? 2 : sample.base64.endsWith('=') ? 1 : 0),
  }
}

function submittedRequest(publicInput: Record<string, unknown>, sample?: RawSample) {
  const privateHeaders = new Set([
    'authorization',
    'proxy-authorization',
    'cookie',
    'set-cookie',
    'x-api-key',
    'last-event-id',
    'content-digest',
    'idempotency-key',
  ])
  const credentialHeader = liveConfiguration.value?.authentication.header
  if (credentialHeader) privateHeaders.add(credentialHeader.toLowerCase())
  const { raw, headers, ...values } = publicInput
  return {
    ...values,
    ...(headers
      ? {
          headers: Object.fromEntries(
            Object.entries(headers).map(([name, value]) => [
              name,
              privateHeaders.has(name.toLowerCase()) ? '[redacted]' : value,
            ]),
          ),
        }
      : {}),
    ...(raw ? { raw: rawSummary(sample) ?? { present: true } } : {}),
  }
}

function setSpecialHeaders(publicInput: Record<string, unknown>) {
  const headers = { ...(publicInput.headers as Record<string, unknown> | undefined) }
  if (allowsCursor.value && cursor.value) {
    if (!/^[!-~]{1,256}$/.test(cursor.value) || cursor.value.includes(','))
      throw new Error(t('stream.invalidCursor'))
    headers['Last-Event-ID'] = [cursor.value]
  }
  if (exactUpload.value && bodyDigest.value.trim()) {
    const digest = bodyDigest.value.trim()
    if (!/^sha-256=:[A-Za-z0-9+/]{43}=:$/.test(digest)) throw new Error(t('task.digestRequired'))
    headers['Content-Digest'] = [digest]
  }
  if (Object.keys(headers).length) publicInput.headers = headers
}

async function sendStream(
  apiID: string,
  payload: Record<string, unknown>,
  active: number,
  start: number,
  signal: AbortSignal,
) {
  const media = records.value ? 'application/x-ndjson' : 'text/event-stream'
  const isRecords = records.value
  const response = await fetch('/manage/admin/apis/' + apiID + '/test/stream', {
    method: 'POST',
    credentials: 'same-origin',
    redirect: 'error',
    cache: 'no-store',
    headers: { Accept: media, 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
    signal,
  })
  if (!response.ok) {
    const problem = await response.json().catch(() => null)
    throw new Error(problem?.message || 'common.requestFailed')
  }
  if (!response.body || !response.headers.get('Content-Type')?.startsWith(media))
    throw new Error(t('stream.invalidResponse'))
  if (active !== contextVersion) {
    await response.body.cancel().catch(() => undefined)
    return
  }
  const kind = response.headers.get('X-Sonaops-Test-Upstream-Target')
  result.value = {
    mode: 'live',
    request_id: response.headers.get('X-Request-ID') ?? '',
    target:
      kind === 'pending' || kind === 'applied'
        ? {
            kind,
            upstream_id: props.route.upstream_id,
            revision: response.headers.get('X-Sonaops-Test-Upstream-Revision') || undefined,
            digest: response.headers.get('X-Sonaops-Test-Upstream-Digest') || '',
            draft_generation:
              Number(response.headers.get('X-Sonaops-Test-Upstream-Draft-Generation')) || undefined,
          }
        : undefined,
  }
  streamHTTPStatus.value = response.status
  execution.value = 'streaming'
  const add = (event: { event: string; data: string }) => {
    if (active !== contextVersion) return
    const ms = Math.round(performance.now() - start)
    firstEvent.value ??= ms
    events.value.push({ event: event.event, data: event.data, ms })
    if (events.value.length > 200) events.value.shift()
  }
  if (isRecords)
    await readRecords(
      response.body,
      (record) => add({ event: '', data: JSON.stringify(record) }),
      signal,
    )
  else await readEvents(response.body, add, signal)
  if (active === contextVersion) execution.value = signal.aborted ? 'cancelled' : 'ended'
}

async function test() {
  if (!canRun.value) return
  if (props.prepare) {
    const requested = mode.value
    if (!(await props.prepare())) return
    await nextTick()
    // A live call always requires a separate confirmation of the saved target.
    if (requested !== 'simulate' || mode.value !== requested || !canRun.value) return
  }
  return runTest()
}
function runTest() {
  const editor = requestEditor.value
  const fixtureForm = fixtureEditor.value
  const requestedMode = mode.value
  const apiID = props.route.id
  if (
    props.prepare ||
    !canRun.value ||
    !apiID ||
    !editor ||
    (requestedMode === 'simulate' && !fixtureForm)
  )
    return
  const active = ++contextVersion
  const target = liveTarget.value
  const signalOwner =
    requestedMode === 'live' && streaming.value ? new AbortController() : undefined
  liveConfirmation.value = false
  resetResult()
  return run(async () => {
    let start: number | undefined
    let serverDuration: number | undefined
    try {
      const publicInput = editor.validate()
      const fixtureValue = requestedMode === 'simulate' ? fixtureForm?.validate() : undefined
      let requestSample: RawSample | undefined
      if (props.route.public_request.raw && (rawInput.value.file || rawInput.value.text)) {
        requestSample = await opaqueSample(
          rawInput.value,
          props.route.public_request.raw,
          exactUpload.value,
        )
        if (requestSample) publicInput.raw = requestSample
      }

      const fixtureSample =
        requestedMode === 'simulate' && props.route.public_response.raw
          ? await opaqueSample(rawFixture.value, props.route.public_response.raw)
          : undefined
      if (active !== contextVersion) return

      setSpecialHeaders(publicInput)
      const payload = {
        ...publicInput,
        mode: requestedMode,
        ...(needsIdempotency.value && idempotencyKey.value.trim()
          ? { idempotency_key: idempotencyKey.value.trim() }
          : {}),
        ...(requestedMode === 'live'
          ? { upstream_target: target, confirm_live: true }
          : {
              upstream_status: fixtureStatus.value,
              ...(props.route.public_response.raw
                ? { upstream_raw: fixtureSample }
                : records.value && fixtureStatus.value === 200
                  ? { upstream_records: fixtureValue }
                  : sse.value
                    ? { upstream_events: fixtureValue }
                    : { upstream_body: fixtureValue }),
            }),
      }
      submitted.value = submittedRequest(publicInput, requestSample)
      if (requestedMode === 'simulate')
        simulatedResponse.value = {
          status: fixtureStatus.value,
          body: fixtureSample ? rawSummary(fixtureSample) : fixtureValue,
        }
      start = performance.now()
      if (signalOwner) {
        controller.value = signalOwner
        await sendStream(apiID, payload, active, start, signalOwner.signal)
      } else {
        const response = await admin.send<
          TestResult & { execution: ServerExecution; duration_ms: number }
        >('apis/' + apiID + '/test', 'POST', payload)
        if (active !== contextVersion) return
        result.value = response
        if (response.evidence) emit('evidence', response.evidence)
        execution.value = response.execution
        serverDuration = response.duration_ms
      }
    } catch (cause) {
      if (active !== contextVersion) return
      if (signalOwner?.signal.aborted) {
        execution.value = 'cancelled'
        return
      }
      execution.value = start === undefined ? 'rejected' : 'failed'
      throw cause
    } finally {
      if (active === contextVersion && start !== undefined) {
        elapsed.value = serverDuration ?? Math.round(performance.now() - start)
      }
      if (controller.value === signalOwner) controller.value = undefined
    }
  })
}
</script>

<template>
  <component
    :is="embedded ? 'div' : PageView"
    v-bind="
      embedded
        ? {}
        : {
            layout: 'editor',
            title: route.name,
            description: route.method + ' ' + route.path,
            loadStatus,
            loadError,
            reloadBusy,
            reload,
          }
    "
  >
    <template
      v-if="!embedded"
      #before-title
    >
      <Button
        type="text"
        shape="square"
        :title="t('importCandidates.backToApis')"
        :aria-label="t('importCandidates.backToApis')"
        :disabled="busy"
        @click="emit('close')"
      >
        <template #icon><IconArrowLeft /></template>
      </Button>
    </template>
    <div class="workbench-heading">
      <RadioGroup
        v-model="mode"
        type="button"
        :aria-label="t('testWorkbench.testMode')"
        :disabled="disabled"
      >
        <Radio
          value="simulate"
          :disabled="!canSimulate"
          >{{ t('testWorkbench.simulation') }}</Radio
        >
        <Radio
          value="live"
          :disabled="!canInvoke"
          >{{ t('testWorkbench.liveTest') }}</Radio
        >
      </RadioGroup>
      <div class="action-row">
        <slot name="release" />
        <Button
          v-if="busy && controller"
          @click="controller.abort()"
          >{{ t('stream.stop') }}</Button
        >
        <Button
          v-else
          type="primary"
          :loading="busy || saving"
          :disabled="!canRun"
          html-type="button"
          @click="test"
        >
          {{
            t(
              prepare
                ? mode === 'simulate'
                  ? 'apiTesting.saveSimulate'
                  : 'apiTesting.saveLive'
                : mode === 'live'
                  ? 'testWorkbench.sendLiveRequest'
                  : 'testWorkbench.runSimulation',
            )
          }}
        </Button>
      </div>
    </div>
    <slot name="status" />
    <div class="test-layout">
      <section class="panel padded request-panel">
        <h2>{{ t('testWorkbench.request') }}</h2>
        <p
          v-if="blocked && !embedded"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <p
          v-else-if="!modeAllowed"
          role="status"
        >
          {{ t('workspace.noTestPermission') }}
        </p>
        <form
          class="dialog-form workbench-form"
          @submit.prevent="mode === 'simulate' && test()"
        >
          <p
            v-if="mode === 'simulate'"
            class="muted mode-note"
          >
            {{ t('testWorkbench.simulationNote') }}
          </p>
          <section
            v-else
            class="live-target"
          >
            <div class="action-row">
              <h3>{{ t('testWorkbench.target') }}</h3>
              <Badge
                :status="liveTarget === 'pending' ? 'warning' : 'normal'"
                :text="
                  t(
                    liveTarget === 'pending'
                      ? 'testWorkbench.pendingTarget'
                      : 'testWorkbench.appliedTarget',
                  )
                "
              />
            </div>
            <dl class="workbench-facts">
              <div v-if="upstream">
                <dt>{{ t('routeForm.upstream') }}</dt>
                <dd>{{ upstream.name }}</dd>
              </div>
              <div>
                <dt>{{ t('routeForm.upstreamMethod') }}</dt>
                <dd>
                  <code>{{ route.upstream_method }} {{ route.upstream_path }}</code>
                </dd>
              </div>
              <div v-if="liveConfiguration">
                <dt>{{ t('upstreamForm.serviceAddress') }}</dt>
                <dd>
                  <code>{{ upstreamAddress(liveConfiguration) }}</code>
                </dd>
              </div>
              <div v-if="liveAuth">
                <dt>{{ t('backendAuth.title') }}</dt>
                <dd>{{ liveAuth }}<span v-if="liveConfiguration?.client_tls"> · mTLS</span></dd>
              </div>
            </dl>
            <p
              v-if="liveTargetUnavailable"
              class="error-notice"
              role="status"
            >
              {{ t(liveTargetUnavailable) }}
            </p>
            <p
              v-else-if="!upstream"
              class="muted"
            >
              {{ t('testWorkbench.targetDetailsUnavailable') }}
            </p>
            <details
              v-if="canTestPending"
              class="test-disclosure"
            >
              <summary>{{ t('testWorkbench.advancedTarget') }}</summary>
              <Checkbox
                v-model="usePending"
                :disabled="disabled || !upstream?.enabled"
              >
                {{ t('testWorkbench.usePendingTarget') }}
              </Checkbox>
            </details>
            <Checkbox
              v-if="!prepare"
              v-model="liveConfirmation"
              :disabled="disabled || !!liveTargetUnavailable || !modeAllowed"
            >
              {{ t('testWorkbench.confirmLiveRequest', { method: route.upstream_method }) }}
            </Checkbox>
          </section>

          <TestRequestEditor
            ref="requestEditor"
            v-model="input"
            :request="route.public_request"
            :disabled="disabled"
          />

          <label v-if="needsIdempotency">
            {{ t('testWorkbench.idempotencyKey') }}
            <Input
              v-model="idempotencyKey"
              :input-attrs="{
                'aria-label': t('testWorkbench.idempotencyKey'),
                required: true,
                autocomplete: 'off',
              }"
              :placeholder="t('forms.enterValue', { field: t('testWorkbench.idempotencyKey') })"
              :max-length="128"
              :disabled="disabled"
            />
          </label>

          <fieldset
            v-if="route.public_request.raw"
            :disabled="disabled"
            class="workbench-opaque"
          >
            <legend>{{ t('testWorkbench.publicBody') }}</legend>
            <OpaqueInput
              v-model="rawInput"
              :spec="route.public_request.raw"
              :exact-file="exactUpload"
              sample
            />
          </fieldset>
          <label v-if="allowsCursor">
            {{ t('stream.lastEventID') }}
            <Input
              v-model="cursor"
              :placeholder="t('forms.enterValue', { field: t('stream.lastEventID') })"
              type="password"
              :input-attrs="{
                'aria-label': t('stream.lastEventID'),
                autocomplete: 'off',
                maxlength: 256,
              }"
              :disabled="disabled"
            />
          </label>
          <label v-if="exactUpload">
            Content-Digest
            <Input
              v-model="bodyDigest"
              :placeholder="t('forms.digestExample')"
              :input-attrs="{ 'aria-label': 'Content-Digest' }"
              :disabled="disabled"
            />
          </label>
          <TestFixtureEditor
            v-if="mode === 'simulate'"
            ref="fixtureEditor"
            v-model="fixture"
            v-model:scenario="fixtureScenario"
            v-model:status="fixtureStatus"
            @custom-status="customStatusEdited = $event"
            :route="route"
            :disabled="disabled"
          >
            <fieldset
              v-if="route.public_response.raw"
              :disabled="disabled"
              class="workbench-opaque"
            >
              <legend>{{ t('raw.upstreamFixture') }}</legend>
              <OpaqueInput
                v-model="rawFixture"
                :spec="route.public_response.raw"
                sample
              />
            </fieldset>
          </TestFixtureEditor>
        </form>
      </section>

      <section
        class="panel padded result-panel"
        :aria-label="t('testWorkbench.testResult')"
      >
        <h2>{{ t('testWorkbench.testResult') }}</h2>
        <p
          v-if="error"
          class="error-notice"
          role="alert"
        >
          {{ uiMessage(error) }}
        </p>
        <p
          v-if="!execution"
          class="muted"
        >
          {{ t('testWorkbench.resultEmpty') }}
        </p>
        <details
          v-if="!execution && lastEvidence && !prepare"
          class="test-disclosure"
        >
          <summary>{{ t('apiTesting.technical') }}</summary>
          <TestEvidence
            :evidence="lastEvidence"
            technical
          />
        </details>
        <template v-if="execution">
          <dl class="workbench-facts response-facts">
            <div>
              <dt>{{ t('testWorkbench.execution') }}</dt>
              <dd>
                <Badge
                  :status="executionPresentation[execution].badge"
                  :text="t(executionPresentation[execution].label)"
                />
              </dd>
            </div>
            <div v-if="responseStatus !== undefined">
              <dt>{{ t('testWorkbench.httpStatus') }}</dt>
              <dd>
                {{ responseStatus }}
              </dd>
            </div>
            <div v-if="result?.response?.code">
              <dt>{{ t('testWorkbench.publicCode') }}</dt>
              <dd>
                <code>{{ result.response.code }}</code>
              </dd>
            </div>
            <div v-if="elapsed !== undefined">
              <dt>{{ t('testWorkbench.duration') }}</dt>
              <dd>{{ elapsed }} ms</dd>
            </div>
            <div v-if="firstEvent !== undefined">
              <dt>{{ t('stream.firstEvent') }}</dt>
              <dd>{{ firstEvent }} ms</dd>
            </div>
          </dl>

          <HttpCompare
            v-if="compareResponse && result?.response && simulatedResponse"
            :from="t('testWorkbench.upstreamFixture')"
            :to="t('routeForm.publicResponse')"
            :left="httpResponse(simulatedResponse.status, simulatedResponse.body)"
            :right="publicResponse(result.response)"
          />
          <section
            v-else-if="result?.response || streamPresentation"
            class="public-result"
          >
            <h3>{{ t('routeForm.publicResponse') }}</h3>
            <template v-if="streamPresentation">
              <small class="muted">{{ t('stream.displayLimit') }}</small>
              <pre
                v-if="events.length"
                class="code-block"
                >{{
                  events
                    .map((event) =>
                      [event.ms + ' ms', event.event, '\n' + event.data].filter(Boolean).join(' '),
                    )
                    .join('\n\n')
                }}</pre
              >
              <p
                v-else
                class="muted"
              >
                {{ t('testWorkbench.noStreamResults') }}
              </p>
            </template>
            <template v-else-if="result?.response">
              <p
                v-if="result.response.message"
                class="muted"
              >
                {{ result.response.message }}
              </p>
              <pre class="code-block">{{ JSON.stringify(result.response.data, null, 2) }}</pre>
            </template>
          </section>
          <p
            v-if="result?.validation"
            class="error-notice"
            role="status"
          >
            {{ result.validation.message }}
          </p>

          <details
            v-if="submitted"
            class="test-disclosure"
            :open="!!result?.upstream_request && !result.response"
          >
            <summary>{{ locale === 'zh-CN' ? '请求报文对照' : 'Compare requests' }}</summary>
            <HttpCompare
              v-if="result?.upstream_request"
              :left="httpRequest(route.method, route.path, submitted)"
              :right="
                httpRequest(route.upstream_method, route.upstream_path, result.upstream_request)
              "
              :from="t('routeForm.publicRequest')"
              :to="t('routeForm.upstreamRequest')"
            />
            <pre
              v-else
              class="code-block"
              >{{ httpRequest(route.method, route.path, submitted) }}</pre
            >
          </details>
          <details
            v-if="diagnostics && !compareResponse"
            class="test-disclosure"
          >
            <summary>
              {{
                t(
                  simulatedResponse
                    ? 'testWorkbench.upstreamFixture'
                    : 'testWorkbench.upstreamResponse',
                )
              }}
            </summary>
            <pre class="code-block">{{ JSON.stringify(diagnostics, null, 2) }}</pre>
          </details>
          <details
            v-if="
              result?.target ||
              result?.request_id ||
              result?.validation ||
              result?.response?.headers ||
              result?.evidence
            "
            class="test-disclosure"
          >
            <summary>{{ t('apiTesting.diagnostics') }}</summary>
            <dl class="diagnostic-facts">
              <div v-if="result.request_id">
                <dt>{{ t('testWorkbench.requestId') }}</dt>
                <dd>
                  <code>{{ result.request_id }}</code>
                </dd>
              </div>
              <div v-if="result.target">
                <dt>{{ t('testWorkbench.target') }}</dt>
                <dd>
                  {{
                    t(
                      result.target.kind === 'pending'
                        ? 'testWorkbench.pendingTarget'
                        : 'testWorkbench.appliedTarget',
                    )
                  }}
                  <code v-if="result.target.revision || result.target.digest">{{
                    result.target.revision || result.target.digest
                  }}</code>
                </dd>
              </div>
              <div v-if="result.validation">
                <dt>{{ t('testWorkbench.validationCode') }}</dt>
                <dd>
                  <code>{{ result.validation.code }}</code>
                  <code v-if="result.validation.field">{{ result.validation.field }}</code>
                </dd>
              </div>
            </dl>
            <pre
              v-if="result.response?.headers"
              class="code-block"
              >{{ JSON.stringify(result.response.headers, null, 2) }}</pre
            >
            <TestEvidence
              v-if="result.evidence"
              :evidence="result.evidence"
              technical
            />
          </details>
        </template>
      </section>
    </div>
  </component>
</template>

<style scoped>
.workbench-heading {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px 20px;
  padding: 12px 16px;
  flex-wrap: wrap;
  position: sticky;
  top: 0;
  z-index: 2;
  background: var(--color-bg-2);
  border-bottom: 1px solid var(--color-border-2);
}
@media (max-height: 640px) {
  .workbench-heading {
    position: static;
  }
}
@container workspace (max-width:600px) {
  .workbench-heading {
    position: static;
    padding: 12px;
  }
}

.test-layout {
  display: grid;
  margin-top: 16px;
  grid-template-columns: minmax(390px, 36%) minmax(0, 1fr);
  gap: 16px;
  align-items: start;
  overflow-wrap: anywhere;
}
.test-layout > .panel {
  margin: 0;
}
.test-layout section {
  min-width: 0;
}
.test-layout h2,
.test-layout h3 {
  margin: 0;
  font-size: 16px;
  font-weight: 500;
}
.request-panel > h2 {
  margin-bottom: 12px;
}
.workbench-form,
.result-panel,
.public-result,
.live-target {
  display: grid;
  gap: 16px;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
}
.mode-note,
.live-target p,
.result-panel p {
  margin: 0;
}
.live-target {
  padding: 12px;
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
}
.workbench-facts,
.diagnostic-facts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 130px), 1fr));
  gap: 8px 14px;
  margin: 0;
}
.workbench-facts dt,
.diagnostic-facts dt {
  color: var(--color-text-2);
  font-size: 12px;
}
.workbench-facts dd,
.diagnostic-facts dd {
  margin: 4px 0 0;
}
.response-facts {
  padding-bottom: 12px;
  border-bottom: 1px solid var(--line);
}
.test-disclosure {
  border-top: 1px solid var(--line);
  padding-top: 8px;
}
.test-disclosure summary {
  cursor: pointer;
  margin-bottom: 6px;
}
.test-disclosure code + code,
.test-disclosure dd code {
  display: block;
}
.workbench-opaque {
  border: 1px solid var(--line);
  padding: 10px;
  margin: 0;
  min-width: 0;
}
.result-panel .code-block {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-block-size: none;
  overflow: visible;
  margin: 0;
}
@container workspace (max-width:980px) {
  .test-layout {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
