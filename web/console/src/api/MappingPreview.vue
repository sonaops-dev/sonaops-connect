<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { Button, Spin, Textarea } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import { message, uiMessage, type APIRoute } from '../../../shared/src/api'
import { admin } from '../consoleAPI'
import { fillRequestExample, locations, parseTestInput } from './testSchemaTools'
import { useTestSchemaCatalog } from './testSchemaCatalog'
import {
  httpRequest,
  httpResponse,
  publicResponse,
  type MappedRequest,
  type MappedResponse,
} from './httpPresentation'
import { parseHttpExample } from './httpExample'
import HttpCompare from './HttpCompare.vue'
import TestFixtureEditor from './TestFixtureEditor.vue'

const props = defineProps<{
  route: APIRoute
  apiId?: string
  response: boolean
  visible: boolean
}>()
const emit = defineEmits<{ locate: [target: string] }>()
const raw = ref<string>()
const parsed = computed(() => {
  if (!raw.value) return
  try {
    return parseHttpExample(
      raw.value,
      props.route.method,
      props.route.path,
      Object.keys(props.route.public_request.headers ?? {}),
    )
  } catch {
    return
  }
})
function applyExample() {
  if (!parsed.value) return
  input.value = JSON.stringify(parsed.value.sample, null, 2)
  raw.value = undefined
}

const input = ref<string | null>(null)
const fixture = ref<string | null>(null)
const scenario = ref<'success' | 'error' | 'custom'>('success')
const status = ref(props.route.outcome.success_statuses?.[0] ?? 200)
const fixtureEditor = ref<InstanceType<typeof TestFixtureEditor>>()
const editing = ref(false)
const busy = ref(false)
const failure = shallowRef<{ kind: 'selection' } | { kind: 'request'; cause: unknown }>()
const error = computed(() => {
  const problem = failure.value
  if (!problem) return ''
  return problem.kind === 'selection'
    ? t('mappingPreview.selectApiGroupUpstreamFirst')
    : uiMessage(message(problem.cause))
})
const pinned = ref<string>()
watch(
  () => [props.apiId, props.visible, props.response],
  () => {
    pinned.value = undefined
  },
)
const result = ref<{ left: string; right: string; response: boolean }>()
const request = computed(() => props.route.public_request)
const resolve = useTestSchemaCatalog(
  () => [
    ...locations.flatMap((k) => Object.values(request.value[k] ?? {}).map((p) => p.schema)),
    ...(request.value.body ? [request.value.body] : []),
  ],
  () => undefined,
)
const inputText = computed(() => {
  if (input.value !== null) return input.value
  const spec = request.value
  const fields = Object.fromEntries(
    locations.map((k) => [
      k,
      Object.fromEntries(
        Object.entries(spec[k] ?? {}).map(([name, p]) => [
          name,
          { ...p, schema: resolve(p.schema) },
        ]),
      ),
    ]),
  )
  return JSON.stringify(
    fillRequestExample(
      { ...spec, ...fields, body: spec.body ? resolve(spec.body) : undefined },
      {},
    ),
    null,
    2,
  )
})
watch(
  () => props.route.outcome.success_statuses?.[0],
  (value) => {
    if (scenario.value === 'success') status.value = value ?? 200
  },
)
watch(
  [
    () => props.visible,
    () => props.route,
    () => props.apiId,
    () => props.response,
    inputText,
    () => fixtureEditor.value?.fixtureText,
    status,
  ],
  (_next, _old, onCleanup) => {
    let current = true
    if (!props.visible || result.value?.response !== props.response) result.value = undefined
    failure.value = undefined
    busy.value = false
    if (!props.visible) {
      raw.value = undefined
      return
    }
    if (!props.route.group_id || !props.route.upstream_id) {
      result.value = undefined
      failure.value = { kind: 'selection' }
      return
    }
    busy.value = true
    const timer = window.setTimeout(async () => {
      try {
        const sample = parseTestInput(inputText.value)
        const upstream = props.response
          ? { status: status.value, body: fixtureEditor.value?.validate() }
          : undefined
        const { key, revision, generation, ...definition } = props.route
        const response = await admin.send<{
          upstream_request: MappedRequest
          response?: MappedResponse
        }>('apis/preview', 'POST', {
          route: { ...definition, id: props.apiId || undefined },
          input: sample,
          fixture: upstream,
        })
        if (!current) return
        const left = upstream
          ? httpResponse(upstream.status, upstream.body)
          : httpRequest(props.route.method, props.route.path, sample)
        const right = response.response
          ? publicResponse(
              response.response,
              props.route.response_mode !== 'transform' &&
                props.route.public_response.format === 'json',
            )
          : httpRequest(
              props.route.upstream_method,
              props.route.upstream_path,
              response.upstream_request,
            )
        result.value = { left, right, response: props.response }
      } catch (cause) {
        if (current) {
          result.value = undefined
          failure.value = { kind: 'request', cause }
        }
      } finally {
        if (current) busy.value = false
      }
    }, 350)
    onCleanup(() => {
      current = false
      window.clearTimeout(timer)
    })
  },
  { deep: true, immediate: true },
)
</script>
<template>
  <section class="preview panel padded">
    <div class="heading">
      <h2>{{ t('mappingPreview.httpComparison') }}</h2>
      <span
        v-if="busy && result"
        class="muted"
        role="status"
        >{{ t('mappingPreview.updatingShowingPreviousResult') }}</span
      >
      <Button
        size="small"
        :aria-expanded="editing"
        @click="editing = !editing"
        >{{ editing ? t('mappingPreview.hideSamples') : t('mappingPreview.editSamples') }}</Button
      >
    </div>
    <p class="muted">
      {{ t('mappingPreview.scopeHint') }}
    </p>
    <div
      v-if="editing"
      class="sample"
    >
      <Button
        v-if="raw === undefined"
        class="paste"
        size="small"
        @click="raw = ''"
        >{{ t('http.paste') }}</Button
      >
      <template v-else>
        <span>{{ t('http.sanitized') }}</span>
        <Textarea
          v-model="raw"
          :textarea-attrs="{ 'aria-label': t('http.paste'), rows: 5, spellcheck: false }"
          :placeholder="route.method + ' ' + route.path + ' HTTP/1.1'"
        />
        <span
          v-if="raw && !parsed"
          role="alert"
          >{{ t('http.invalid') }}</span
        >
        <template v-if="parsed">
          <span v-if="parsed.omitted.length"
            >{{ t('http.omitted') }} {{ parsed.omitted.join(', ') }}</span
          >
          <pre class="parsed">{{ JSON.stringify(parsed.sample, null, 2) }}</pre>
        </template>
        <div class="action-row">
          <Button @click="raw = undefined">{{ t('common.cancel') }}</Button>
          <Button
            :disabled="!parsed"
            @click="applyExample"
            >{{ t('http.use') }}</Button
          >
        </div>
      </template>
    </div>
    <div
      class="samples"
      v-show="editing"
    >
      <div class="sample">
        <div class="heading">
          <span>{{ t('testWorkbench.publicInputJson') }}</span
          ><Button
            v-if="input !== null"
            type="text"
            size="small"
            @click="input = null"
            >{{ t('mappingPreview.resetSample') }}</Button
          >
        </div>
        <Textarea
          :model-value="inputText"
          @update:model-value="input = $event"
          :textarea-attrs="{
            'aria-label': t('testWorkbench.publicInputJson'),
            rows: 6,
            spellcheck: false,
          }"
        />
      </div>
      <TestFixtureEditor
        v-if="response"
        ref="fixtureEditor"
        v-model="fixture"
        v-model:status="status"
        v-model:scenario="scenario"
        :route="route"
      />
    </div>
    <p
      v-if="busy && !result"
      class="loading"
      role="status"
    >
      <Spin :size="14" /> {{ t('mappingPreview.evaluatingMapping') }}
    </p>
    <p
      v-else-if="error"
      role="alert"
      class="error-notice"
    >
      {{ error }}
    </p>
    <template v-else-if="result">
      <div class="action-row">
        <Button
          size="small"
          :disabled="busy"
          @click="pinned = pinned === undefined ? result.right : undefined"
          >{{ t(pinned === undefined ? 'drift.pin' : 'drift.unpin') }}</Button
        >
        <span v-if="pinned !== undefined">{{ t('drift.pinHint') }}</span>
      </div>
      <HttpCompare
        :key="pinned === undefined ? 'mapping' : 'baseline'"
        :left="pinned ?? result.left"
        :right="result.right"
        :from="
          pinned !== undefined
            ? t('drift.baseline')
            : response
              ? t('testWorkbench.upstreamFixture')
              : t('routeForm.publicRequest')
        "
        :to="
          pinned !== undefined
            ? t('drift.current')
            : response
              ? t('routeForm.publicResponse')
              : t('routeForm.upstreamRequest')
        "
      />
    </template>
    <div
      v-if="result && !busy && !response && route.bindings.length"
      class="action-row"
    >
      <span class="muted">{{ t('http.locate') }}</span>
      <Button
        v-for="binding in route.bindings"
        :key="binding.target"
        type="text"
        size="small"
        @click="emit('locate', binding.target)"
        >{{ binding.source.kind === 'public' ? binding.source.ref + ' → ' : ''
        }}{{ binding.target }}</Button
      >
    </div>
  </section>
</template>
<style scoped>
.paste {
  justify-self: start;
}
.parsed {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 200px;
  overflow: auto;
}
.action-row .arco-btn {
  height: auto;
  white-space: normal;
  overflow-wrap: anywhere;
}

.preview,
.sample {
  display: grid;
  gap: 12px;
  min-width: 0;
  align-content: start;
  grid-template-columns: minmax(0, 1fr);
}
.heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.loading {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100px;
  gap: 8px;
  color: var(--color-text-2);
}
.samples {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 320px), 1fr));
  gap: 16px;
}
</style>
