<script setup lang="ts">
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Button, Checkbox, Input, Select, Textarea } from '@arco-design/web-vue'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute, TestEvidence as EvidenceRecord } from '../../../shared/src/api'
import { useAction } from '../../../shared/src/pageData'
import { readEvents } from '../../../shared/src/sse'
import TestEvidence from './TestEvidence.vue'
import { admin } from '../consoleAPI'
import OpaqueInput from '../../../shared/src/OpaqueInput.vue'
import { opaqueDraft, opaqueSample } from '../../../shared/src/opaque'

const access = useConsoleAccess()
const props = defineProps<{ route: APIRoute; embedded?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const mode = ref<'simulate' | 'live'>(
  access.can('apis:simulate', 'api', props.route.id) ? 'simulate' : 'live',
)
const upstreamTarget = ref<'published' | 'draft'>('published')
const input = ref('{}')
const idempotencyKey = ref('')
const fixture = ref('')
const rawInput = ref(opaqueDraft(props.route.public_request.raw))
const rawFixture = ref(opaqueDraft(props.route.public_response.raw))
const fixtureStatus = ref(200)
const liveConfirmation = ref(false)
const submitted = ref<unknown>()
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
  response?: unknown
  validation?: { code: string; message: string; field?: string }
}>()
const selected = ref('public-response')
const events = ref<{ event: string; data: string; id: string; ms: number }[]>([])
const firstEvent = ref<number>()
let controller: AbortController | undefined
onBeforeUnmount(() => controller?.abort())
const { busy, error, run } = useAction()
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
  if (mode.value === 'live' && !liveConfirmation.value) return
  result.value = undefined
  submitted.value = undefined
  simulatedResponse.value = undefined
  selected.value = 'public-response'
  return run(async () => {
    const publicInput = parse(input.value, t('testWorkbench.publicInput'))
    if (!publicInput || typeof publicInput !== 'object' || Array.isArray(publicInput))
      throw new Error(t('testWorkbench.publicInputMustBeAJsonObject'))
    const publicFields = ['path', 'query', 'headers', 'body', 'raw']
    if (Object.keys(publicInput).some((field) => !publicFields.includes(field)))
      throw new Error(t('testWorkbench.publicInputAcceptsOnlyPathQueryHeadersAnd'))
    if (props.route.public_request.raw && (rawInput.value.file || rawInput.value.text))
      (publicInput as Record<string, unknown>).raw = await opaqueSample(
        rawInput.value,
        props.route.public_request.raw,
      )
    const fixtureValue =
      mode.value === 'simulate' && props.route.public_response.raw
        ? await opaqueSample(rawFixture.value, props.route.public_response.raw)
        : mode.value === 'simulate' && fixture.value.trim()
          ? parse(fixture.value, t('testWorkbench.upstreamFixture'))
          : undefined
    if (
      mode.value === 'simulate' &&
      props.route.public_response.mode === 'events' &&
      !Array.isArray(fixtureValue)
    )
      throw new Error(t('stream.fixtureArray'))
    const test = {
      upstream_target: upstreamTarget.value,
      idempotency_key: idempotencyKey.value.trim() || undefined,
      ...(mode.value === 'live'
        ? { confirm_live: true }
        : {
            upstream_status: fixtureStatus.value,
            ...(props.route.public_response.raw
              ? { upstream_raw: fixtureValue }
              : props.route.public_response.mode === 'events'
                ? { upstream_events: fixtureValue }
                : { upstream_body: fixtureValue }),
          }),
    }
    submitted.value = publicInput
    if (mode.value === 'simulate')
      simulatedResponse.value = { status: fixtureStatus.value, body: fixtureValue }
    if (mode.value === 'live' && props.route.public_response.mode === 'events') {
      controller = new AbortController()
      events.value = []
      firstEvent.value = undefined
      const start = performance.now()
      const response = await fetch('/manage/admin/apis/' + props.route.id + '/test/stream', {
        method: 'POST',
        credentials: 'same-origin',
        redirect: 'error',
        cache: 'no-store',
        headers: { Accept: 'text/event-stream', 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...publicInput, ...test, mode: 'live' }),
        signal: controller.signal,
      })
      if (!response.ok) {
        const error = await response.json()
        throw new Error(error.message || 'Request failed')
      }
      if (!response.body || !response.headers.get('Content-Type')?.startsWith('text/event-stream'))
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
      await readEvents(
        response.body,
        (event) => {
          const ms = Math.round(performance.now() - start)
          firstEvent.value ??= ms
          events.value.push({ ...event, ms })
          if (events.value.length > 200) events.value.shift()
        },
        controller.signal,
      )
      liveConfirmation.value = false
      return
    }
    result.value = await admin.send('apis/' + props.route.id + '/test', 'POST', {
      ...publicInput,
      ...test,
      mode: mode.value,
    })
    liveConfirmation.value = false
  })
}
</script>

<template>
  <PageView
    :title="t('testWorkbench.testRoute', { name: route.name })"
    :description="route.method + ' ' + route.path"
  >
    <template
      v-if="!embedded"
      #actions
      ><Button @click="emit('close')">{{ t('importCandidates.backToApis') }}</Button></template
    >
    <section class="panel padded">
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
            }}<input
              v-model.number="fixtureStatus"
              type="number"
              min="200"
              max="599"
              required
          /></label>
        </div>
        <label
          >{{ t('testWorkbench.idempotencyKey')
          }}<Input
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
          sample
        />
        <fieldset v-if="mode === 'simulate' && route.public_response.raw">
          <legend>{{ t('raw.upstreamFixture') }}</legend>
          <OpaqueInput
            v-model="rawFixture"
            :spec="route.public_response.raw"
            sample
          />
        </fieldset>
        <label v-else-if="mode === 'simulate'">
          {{
            route.public_response.mode === 'events'
              ? t('stream.fixtureEvents')
              : t('testWorkbench.upstreamFixtureJson')
          }}
          <Textarea
            v-model="fixture"
            placeholder='{"id":"123"}'
            :textarea-attrs="{
              'aria-label':
                route.public_response.mode === 'events'
                  ? t('stream.fixtureEvents')
                  : t('testWorkbench.upstreamFixtureJson'),
              rows: 5,
              spellcheck: false,
            }"
          />
        </label>
        <Checkbox
          v-if="mode === 'live'"
          v-model="liveConfirmation"
          >{{ t('testWorkbench.confirmLiveRequest', { method: route.upstream_method }) }}</Checkbox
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
            :disabled="mode === 'live' && !liveConfirmation"
            >{{
              mode === 'live'
                ? t('testWorkbench.sendLiveRequest')
                : t('testWorkbench.runSimulation')
            }}</Button
          ><Button
            v-if="busy"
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
      <p v-if="result.target">
        <strong>{{
          result.target.kind === 'draft'
            ? t('testWorkbench.draftTarget')
            : t('testWorkbench.publishedTarget')
        }}</strong>
        <code>{{ result.target.revision || result.target.digest }}</code>
      </p>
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
      <template v-if="route.public_response.mode === 'events' && mode === 'live'">
        <p>
          {{ t('stream.firstEvent') }} {{ firstEvent === undefined ? '—' : firstEvent + ' ms' }}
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
  </PageView>
</template>

<style scoped>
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
