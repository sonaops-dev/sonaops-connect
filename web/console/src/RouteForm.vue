<script setup lang="ts">
import HttpMethod from '../../shared/src/HttpMethod.vue'
import { t } from '../../shared/src/locale'
import {
  Button,
  Checkbox,
  Collapse,
  CollapseItem,
  Input,
  InputNumber,
  Select,
  TabPane,
  Tabs,
  Textarea,
} from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import GovernanceEditor from '../../shared/src/GovernanceEditor.vue'
import Modal from '../../shared/src/Modal.vue'
import CallPolicyEditor from './api/CallPolicyEditor.vue'
import OptionalNumber from '../../shared/src/OptionalNumber.vue'
import type {
  APIRoute,
  Projection,
  RequestSpec,
  Schema,
  WebSocketMessage,
} from '../../shared/src/api'
import { inferPathParameters, matchBindings } from './api/editor'
import RequestBindings from './api/RequestBindings.vue'
import RequestEditor from './api/RequestEditor.vue'
import RequestSelection from './api/RequestSelection.vue'
import SchemaEditor from './api/SchemaEditor.vue'
import ProjectionEditor from './api/ProjectionEditor.vue'
import ResponseSelection from './api/ResponseSelection.vue'
import StreamEditor from './api/StreamEditor.vue'
import PredicateEditor from './api/PredicateEditor.vue'
import RawBodyEditor from './api/RawBodyEditor.vue'
import ConsumerVersionEditor from './api/ConsumerVersionEditor.vue'
import WebSocketEditor from './api/WebSocketEditor.vue'
import WebhookIngressEditor from './api/WebhookIngressEditor.vue'

const props = defineProps<{
  route: APIRoute
  groups: { id: string; name: string }[]
  upstreams: {
    id: string
    name: string
    enabled: boolean
    published_config?: { revision?: string } | null
  }[]
  importedResponse?: { schema: Schema; mapping: Projection }
  importedRequest?: { request: RequestSpec; bindings: APIRoute['bindings'] }
  importFixed?: boolean
}>()
watch(
  () => [props.route.path, props.route.upstream_path],
  () => {
    inferPathParameters(props.route)
    matchBindings(props.route)
  },
)
watch(
  () => props.route.upstream_id,
  (id, previous) => {
    if (id && (previous !== undefined || !props.route.upstream_revision))
      props.route.upstream_revision = props.upstreams.find(
        (u) => u.id === id,
      )?.published_config?.revision
  },
  { immediate: true },
)
const upstreamRevisionOptions = computed(() => {
  const current = props.upstreams.find((u) => u.id === props.route.upstream_id)?.published_config
    ?.revision
  const choices: { value: string; label: string }[] = []
  if (props.route.upstream_revision)
    choices.push({
      value: props.route.upstream_revision,
      label: t('workspace.boundRevision') + ' · ' + props.route.upstream_revision,
    })
  if (current && current !== props.route.upstream_revision)
    choices.push({ value: current, label: t('workspace.latestRevision') + ' · ' + current })
  return choices
})
const methods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']
const missingPublicPath = computed(() =>
  Array.from(props.route.path.matchAll(/\{([^}]+)\}/g), (match) => match[1]).filter(
    (name) => !Object.hasOwn(props.route.public_request.path ?? {}, name),
  ),
)
const bodyAllowed = (method: string) => ['POST', 'PUT', 'PATCH', 'DELETE'].includes(method)
const sections = computed(() => [
  { id: 'api-base', title: t('routeForm.endpoint') },
  { id: 'api-request', title: t('workspace.request') },
  { id: 'api-response', title: t('workspace.response') },
  { id: 'api-test', title: t('workspace.test') },
])
const pendingFormat = ref<
  | { kind: 'response'; format: APIRoute['public_response']['format']; effects: string[] }
  | {
      kind: 'request'
      direction: 'public' | 'upstream'
      format: RequestSpec['format']
      fromToggle: boolean
      effects: string[]
    }
>()
const responseSelectKey = ref(0)
function proposeResponseFormat(format: APIRoute['public_response']['format']) {
  responseSelectKey.value++
  if (format === props.route.public_response.format) return
  const effects = [t('formatChange.response')]
  if (props.route.stream_policy || props.route.websocket_policy)
    effects.push(t('formatChange.stream'))
  if (format === 'websocket') {
    effects.push(t('formatChange.websocketRequest'))
    if (
      props.route.call_policy ||
      props.route.task ||
      props.route.inbound_webhook ||
      props.route.transfer_policy
    )
      effects.push(t('formatChange.policies'))
  } else if (
    (format !== 'json' || props.route.public_request.format === 'raw') &&
    props.route.call_policy?.retry
  ) {
    effects.push(t('formatChange.retry'))
  }
  if (
    (format === 'sse' || format === 'ndjson' || format === 'raw') &&
    (props.route.outcome.success ||
      (format === 'raw' && props.route.outcome.errors.some((rule) => rule.business)))
  )
    effects.push(t('formatChange.outcomes'))
  pendingFormat.value = { kind: 'response', format, effects }
}
function proposeRequestFormat(
  direction: 'public' | 'upstream',
  format: RequestSpec['format'],
  fromToggle = false,
) {
  const source = direction === 'public' ? props.route.public_request : props.route.upstream_request
  if (source.format === format && !(fromToggle && !source.body)) return
  const effects: string[] = []
  if (source.body || source.raw) effects.push(t('formatChange.requestBody'))
  if (format === 'raw') {
    effects.push(t('formatChange.otherRequest'))
    if (
      props.route.bindings.some(
        (binding) =>
          binding.target.startsWith('body') ||
          (binding.source.kind === 'public' && binding.source.ref?.startsWith('body')),
      )
    )
      effects.push(t('formatChange.bindings'))
    if (props.route.call_policy?.retry || props.route.call_policy?.idempotency)
      effects.push(t('formatChange.retryIdempotency'))
  } else {
    const target =
      direction === 'public' ? props.route.upstream_request : props.route.public_request
    if (target.format === 'raw') effects.push(t('formatChange.otherRequest'))
  }
  if (effects.length)
    pendingFormat.value = { kind: 'request', direction, format, fromToggle, effects }
  else requestFormat(direction, format, fromToggle)
}
function confirmFormatChange() {
  const change = pendingFormat.value
  if (!change) return
  pendingFormat.value = undefined
  if (change.kind === 'response') responseMode(change.format)
  else requestFormat(change.direction, change.format, change.fromToggle)
}
function responseMode(format: APIRoute['public_response']['format']) {
  if (format === 'websocket') {
    const message = (): WebSocketMessage => ({
      input: { type: 'object', properties: {} },
      output: { type: 'object', properties: {} },
      mapping: { from: '$', properties: {} },
    })
    const route = props.route
    route.method = 'GET'
    route.upstream_method = 'GET'
    route.public_request = { format: 'none' }
    route.upstream_request = { format: 'none' }
    route.bindings = []
    route.public_response = { mode: 'session', format, status: 101 }
    route.outcome = { success_statuses: [101], errors: [] }
    route.websocket_policy = {
      client_to_upstream: message(),
      upstream_to_client: message(),
      max_message_bytes: 65536,
      max_messages: 10000,
      max_bytes: 16777216,
      max_duration_ms: 300000,
      idle_timeout_ms: 30000,
      heartbeat_interval_ms: 10000,
      write_timeout_ms: 5000,
    }
    delete route.inbound_webhook
    delete route.call_policy
    delete route.task
    delete route.transfer_policy
    delete route.stream_policy
    return
  }
  if (props.route.websocket_policy) {
    delete props.route.websocket_policy
    props.route.outcome.success_statuses = [200]
  }
  if ((format !== 'json' || props.route.public_request.format === 'raw') && props.route.call_policy)
    delete props.route.call_policy.retry
  props.route.public_response =
    format === 'sse'
      ? { mode: 'events', format: 'sse', status: 200, events: {} }
      : format === 'raw'
        ? {
            mode: 'single',
            format: 'raw',
            status: 200,
            raw: { media_types: ['application/octet-stream'], max_bytes: 16777216 },
          }
        : format === 'ndjson'
          ? {
              mode: 'records',
              format: 'ndjson',
              status: 200,
              schema: { type: 'object', properties: {} },
              mapping: { properties: {} },
            }
          : { mode: 'single', format: 'json', status: 200 }
  props.route.stream_policy =
    format === 'sse'
      ? {
          kind: 'finite',
          completion_event: 'done',
          error_event: 'stream_error',
          resume: 'none',
          first_event_timeout_ms: 30000,
          idle_timeout_ms: 45000,
          heartbeat_interval_ms: 15000,
          max_duration_ms: 300000,
          max_event_bytes: 262144,
          max_events: 10000,
          max_bytes: 16777216,
        }
      : format === 'ndjson'
        ? {
            kind: 'finite',
            completion:
              props.route.method === 'GET' && props.route.upstream_method === 'GET'
                ? 'eof'
                : 'record',
            resume: 'none',
            first_event_timeout_ms: 0,
            idle_timeout_ms: 45000,
            heartbeat_interval_ms: 0,
            max_duration_ms: 300000,
            max_event_bytes: 262144,
            max_events: 10000,
            max_bytes: 16777216,
          }
        : undefined
  if (format === 'sse' || format === 'ndjson') {
    props.route.outcome.success_statuses = [200]
    delete props.route.outcome.success
  }
  if (format === 'raw') {
    delete props.route.outcome.success
    for (const rule of props.route.outcome.errors) delete rule.business
  }
}
function requestFormat(
  direction: 'public' | 'upstream',
  format: RequestSpec['format'],
  fromToggle = false,
) {
  const source = direction === 'public' ? props.route.public_request : props.route.upstream_request
  const target = direction === 'public' ? props.route.upstream_request : props.route.public_request
  source.format = format
  delete source.raw
  if (format === 'raw') {
    delete source.body
    source.raw = { media_types: ['application/octet-stream'], max_bytes: 16777216 }
    source.body_required = true
  } else if (format === 'json') {
    source.body ||= { type: 'object', properties: {} }
    if (fromToggle) source.body_required = true
  } else {
    delete source.body
    delete source.body_required
  }
  if (format === 'raw') {
    target.format = 'raw'
    target.raw = source.raw
      ? JSON.parse(JSON.stringify(source.raw))
      : { media_types: ['application/octet-stream'], max_bytes: 16777216 }
    target.body_required = source.body_required
    delete target.body
    props.route.bindings = props.route.bindings.filter(
      (binding) =>
        !binding.target.startsWith('body') &&
        !(binding.source.kind === 'public' && binding.source.ref?.startsWith('body')),
    )
    if (props.route.call_policy) {
      delete props.route.call_policy.retry
      delete props.route.call_policy.idempotency
    }
  } else if (target.format === 'raw') {
    target.format = 'none'
    delete target.raw
    delete target.body_required
  }
}
watch(
  () => [props.route.public_request.format, props.route.public_response.format],
  () => {
    if (
      props.route.public_request.format === 'raw' ||
      props.route.public_response.format === 'raw'
    ) {
      props.route.transfer_policy ||= {
        max_duration_ms: 300000,
        idle_timeout_ms: 30000,
        write_timeout_ms: 15000,
      }
    } else delete props.route.transfer_policy
  },
  { immediate: true },
)
const activeSection = defineModel<string>('section', { default: 'api-base' })
const expandedAdvanced = ref<string[]>([])
watch(
  () => props.route,
  () => {
    expandedAdvanced.value = []
  },
)

function toggleResponse(checked: boolean) {
  if (checked) {
    props.route.public_response.schema = { type: 'object', properties: {} }
    props.route.public_response.mapping = { properties: {} }
  } else {
    delete props.route.public_response.schema
    delete props.route.public_response.mapping
  }
}

function applySelectedResponse(fields: { schema: Schema; mapping: Projection } | undefined) {
  props.route.public_response.schema = fields?.schema
  props.route.public_response.mapping = fields?.mapping
}

function syncResponseMapping() {
  const schema = props.route.public_response.schema
  if (!schema) return
  function build(node: Schema, previous?: Projection): Projection {
    const fields = { from: previous?.from, when: previous?.when, expression: previous?.expression }
    const kind = Array.isArray(node.type) ? node.type[0] : node.type
    if (kind === 'object') {
      const mappings = Object.fromEntries(
        Object.entries(node.properties ?? {}).map(([name, property]) => [
          name,
          build(property, previous?.properties?.[name]),
        ]),
      )
      return { ...fields, properties: mappings }
    }
    if (kind === 'array' && node.items)
      return { ...fields, items: build(node.items, previous?.items) }
    return { ...fields, conversion: previous?.conversion }
  }
  props.route.public_response.mapping = build(schema, props.route.public_response.mapping)
}

function setSuccessStatuses(_value: string, event: Event) {
  const field = event.target as HTMLInputElement
  const values = field.value
    .split(/[\s,]+/)
    .filter(Boolean)
    .map(Number)
  const valid =
    values.length > 0 &&
    values.every((value) => Number.isInteger(value) && value >= 200 && value < 300)
  field.setCustomValidity(valid ? '' : t('routeForm.enterOneOrMore2xxStatuses'))
  if (valid) props.route.outcome.success_statuses = [...new Set(values)]
}
</script>

<template>
  <nav
    class="api-sections"
    :aria-label="t('routeForm.apiEditorSections')"
  >
    <Tabs v-model:active-key="activeSection">
      <TabPane
        v-for="section in sections"
        :key="section.id"
        :title="section.title"
      />
    </Tabs>
  </nav>

  <section
    v-show="activeSection === 'api-base'"
    id="api-base"
    class="panel padded editor-section"
  >
    <aside class="route-preview">
      <strong>{{ t('apiUx.publicAccess') }}</strong>
      <div>
        <HttpMethod :method="route.method" /> <code>{{ route.path }}</code>
      </div>
      <span class="muted">↓</span>
      <strong>{{ t('apiUx.upstreamRequest') }}</strong>
      <span>{{
        upstreams.find((item) => item.id === route.upstream_id)?.name ||
        t('routeForm.selectUpstream')
      }}</span>
      <div>
        <HttpMethod :method="route.upstream_method" /> <code>{{ route.upstream_path }}</code>
      </div>
    </aside>
    <fieldset v-if="route.task">
      <legend>{{ t('task.lifecycle') }}</legend>
      <p>{{ t('task.boundary') }}</p>
      <label
        >{{ t('task.key')
        }}<Input
          :placeholder="t('forms.keyExample')"
          v-model="route.task.family"
          :input-attrs="{ 'aria-label': t('task.key') }"
      /></label>
      <label
        >{{ t('task.publicBase')
        }}<Input
          :placeholder="t('forms.pathExample')"
          v-model="route.task.base_path"
          :input-attrs="{ 'aria-label': t('task.publicBase') }"
      /></label>
      <p>{{ t('task.operation') }}: {{ route.task.role }}</p>
    </fieldset>
    <div class="form-grid">
      <h3 class="full">{{ t('apiUx.basicInfo') }}</h3>
      <label
        >{{ t('routeForm.apiName')
        }}<Input
          v-model.trim="route.name"
          :placeholder="t('routeForm.nameExample')"
          :input-attrs="{ 'aria-label': t('routeForm.apiName'), required: true }"
          :max-length="120"
      /></label>
      <slot name="identity" />
      <div class="select-field">
        <span>{{ t('routeForm.apiGroup') }}</span
        ><Select
          v-model="route.group_id"
          :disabled="importFixed"
          :aria-label="t('routeForm.apiGroup')"
          :placeholder="t('routeForm.selectGroup')"
          :options="groups.map((row) => ({ label: row.name, value: row.id }))"
        />
      </div>
      <h3 class="full">{{ t('apiUx.publicAccess') }}</h3>
      <div class="endpoint-fields full">
        <div class="select-field route-method">
          <span>{{ t('routeForm.publicMethod') }}</span
          ><Select
            v-model="route.method"
            :disabled="importFixed"
            :aria-label="t('routeForm.publicMethod')"
            :options="methods"
          />
        </div>
        <label
          >{{ t('routeForm.publicPath')
          }}<Input
            v-model.trim="route.path"
            :input-attrs="{ 'aria-label': t('routeForm.publicPath'), required: true }"
            placeholder="/api/v1/…"
        /></label>
      </div>
      <h3 class="full">{{ t('apiUx.upstreamRequest') }}</h3>
      <div class="select-field">
        <span>{{ t('routeForm.upstream') }}</span
        ><Select
          v-model="route.upstream_id"
          :disabled="importFixed"
          :aria-label="t('routeForm.upstream')"
          :placeholder="t('routeForm.selectUpstream')"
          :options="
            upstreams.map((row) => ({ label: row.name, value: row.id, disabled: !row.enabled }))
          "
        />
      </div>
      <div class="select-field">
        <span>{{ t('workspace.upstreamRevision') }}</span
        ><Select
          v-model="route.upstream_revision"
          :disabled="importFixed || !route.upstream_id"
          :aria-label="t('workspace.upstreamRevision')"
          :options="upstreamRevisionOptions"
        />
      </div>
      <div class="endpoint-fields full">
        <div class="select-field route-method">
          <span>{{ t('routeForm.upstreamMethod') }}</span
          ><Select
            v-model="route.upstream_method"
            :disabled="importFixed"
            :aria-label="t('routeForm.upstreamMethod')"
            :options="methods"
          />
        </div>
        <label
          >{{ t('routeForm.upstreamPath')
          }}<Input
            v-model.trim="route.upstream_path"
            :readonly="importFixed"
            :input-attrs="{ 'aria-label': t('routeForm.upstreamPath'), required: true }"
            placeholder="/…"
        /></label>
      </div>
      <h3 class="full">{{ t('apiUx.responseAndDescription') }}</h3>
      <div class="select-field">
        <span>{{ t('workspace.responseMode') }}</span
        ><Select
          :key="responseSelectKey"
          :model-value="route.public_response.format"
          :aria-label="t('workspace.responseMode')"
          :options="[
            { value: 'json', label: 'JSON' },
            { value: 'raw', label: t('raw.pass') },
            { value: 'sse', label: 'SSE' },
            { value: 'ndjson', label: 'NDJSON' },
            { value: 'websocket', label: 'WebSocket' },
          ]"
          :disabled="!!route.inbound_webhook"
          @change="
            (format) => proposeResponseFormat(format as APIRoute['public_response']['format'])
          "
        />
      </div>
      <label class="full"
        >{{ t('routeForm.apiDescription')
        }}<Textarea
          v-model.trim="route.description"
          :placeholder="t('routeForm.descriptionExample')"
          :textarea-attrs="{ 'aria-label': t('routeForm.apiDescription') }"
          :auto-size="{ minRows: 2 }"
          :max-length="4000"
      /></label>
    </div>
    <ConsumerVersionEditor v-model="route.consumer_version" />
    <WebhookIngressEditor
      v-if="!route.websocket_policy"
      :route="route"
    />
    <Collapse
      v-model:active-key="expandedAdvanced"
      class="advanced-settings"
      ><CollapseItem
        key="advanced"
        :header="t('routeForm.advancedSettings')"
      >
        <div class="form-grid">
          <label
            >{{ t('routeForm.requestTimeoutMs')
            }}<OptionalNumber
              v-model="route.timeout_ms"
              :min="100"
              :max="10000"
          /></label>
          <label
            >{{ t('routeForm.rateLimitPerApplicationRequestsMin')
            }}<OptionalNumber
              v-model="route.rate_per_minute"
              :min="1"
              :max="60000"
          /></label>
        </div>
        <GovernanceEditor v-model="route.governance" />
        <div
          v-if="route.transfer_policy"
          class="form-grid"
        >
          <label
            >{{ t('raw.duration')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              v-model="route.transfer_policy.max_duration_ms"
              :precision="0"
              :min="100"
              :max="3600000"
              :input-attrs="{ required: true }"
          /></label>
          <label
            >{{ t('raw.idle')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              v-model="route.transfer_policy.idle_timeout_ms"
              :precision="0"
              :min="100"
              :max="300000"
              :input-attrs="{ required: true }"
          /></label>
          <label
            >{{ t('raw.write')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              v-model="route.transfer_policy.write_timeout_ms"
              :precision="0"
              :min="100"
              :max="30000"
              :input-attrs="{ required: true }"
          /></label>
        </div>
        <CallPolicyEditor
          v-model="route.call_policy"
          :streaming="route.public_response.mode !== 'single'"
        /> </CollapseItem
    ></Collapse>
  </section>

  <section
    v-show="activeSection === 'api-request'"
    id="api-request-public"
    class="panel padded editor-section"
  >
    <h2>{{ t('routeForm.publicRequest') }}</h2>
    <RequestSelection
      v-if="importedRequest"
      :route="route"
      :candidate="importedRequest"
    />
    <RequestEditor
      :spec="route.public_request"
      :title="t('routeForm.publicRequest')"
      :body-allowed="bodyAllowed(route.method)"
      public-input
      @format="(value, fromToggle) => proposeRequestFormat('public', value, fromToggle)"
    />
    <p
      v-if="missingPublicPath.length"
      role="status"
    >
      {{ t('routeForm.selectOrDeclareThesePublicPathParametersOr') }}
      <code>{{ missingPublicPath.join(', ') }}</code
      >.
    </p>
  </section>

  <section
    v-show="activeSection === 'api-request'"
    id="api-request-upstream"
    class="panel padded editor-section"
  >
    <h2>{{ t('routeForm.upstreamRequest') }}</h2>
    <RequestEditor
      :spec="route.upstream_request"
      :title="t('routeForm.upstreamRequest')"
      :body-allowed="bodyAllowed(route.upstream_method)"
      @format="(value, fromToggle) => proposeRequestFormat('upstream', value, fromToggle)"
    />
  </section>

  <RequestBindings
    v-show="activeSection === 'api-request'"
    :route="route"
  />

  <section
    v-show="activeSection === 'api-response'"
    id="api-response"
    class="panel padded editor-section"
  >
    <h2>{{ t('routeForm.publicResponse') }}</h2>
    <RawBodyEditor
      v-if="route.public_response.format === 'raw' && route.public_response.raw"
      :spec="route.public_response.raw"
      response
    />
    <WebSocketEditor
      v-else-if="route.websocket_policy"
      :policy="route.websocket_policy"
    />
    <p v-else-if="route.inbound_webhook">{{ t('workspace.webhook.response') }}</p>
    <StreamEditor
      v-else-if="route.public_response.mode !== 'single'"
      :route="route"
    />
    <template v-else>
      <ResponseSelection
        v-if="importedResponse"
        :candidate="importedResponse"
        @select="applySelectedResponse"
      />
      <div class="form-grid">
        <label
          >{{ t('routeForm.publicSuccessStatus')
          }}<InputNumber
            :placeholder="t('forms.enterNumber')"
            v-model="route.public_response.status"
            :precision="0"
            :min="200"
            :max="299"
            :input-attrs="{ required: true }"
        /></label>
        <Checkbox
          :model-value="!!route.public_response.schema"
          @update:model-value="toggleResponse($event === true)"
        >
          {{ t('routeForm.defineResponseData') }}
        </Checkbox>
      </div>
      <div
        v-if="route.public_response.schema && route.public_response.mapping"
        class="response-editors"
      >
        <SchemaEditor
          :schema="route.public_response.schema"
          :label="t('routeForm.dataSchema')"
        />
        <ProjectionEditor
          :projection="route.public_response.mapping"
          :label="t('routeForm.dataMapping')"
        />
      </div>
      <Button
        v-if="route.public_response.schema"
        size="small"
        @click="syncResponseMapping"
        >{{ t('routeForm.matchMappingToSchema') }}</Button
      >
    </template>
  </section>

  <section
    v-show="activeSection === 'api-response' && route.public_response.mode === 'single'"
    id="api-outcomes"
    class="panel padded editor-section"
  >
    <h2>{{ t('routeForm.upstreamOutcomes') }}</h2>
    <label
      >{{ t('routeForm.upstreamSuccessStatuses')
      }}<Input
        :value="route.outcome.success_statuses.join(', ')"
        placeholder="200, 201"
        @change="setSuccessStatuses"
        :input-attrs="{ required: true }"
    /></label>
    <PredicateEditor
      v-if="route.public_response.format !== 'raw'"
      v-model="route.outcome.success"
      :label="t('routeForm.useABusinessSuccessCondition')"
    />
    <fieldset
      v-for="(rule, index) in route.outcome.errors"
      :key="index"
      class="editor-section"
    >
      <legend>{{ t('routeForm.errorMapping') }} {{ index + 1 }}</legend>
      <div class="form-grid">
        <label
          >{{ t('routeForm.upstreamStatus')
          }}<InputNumber
            :placeholder="t('forms.httpExample')"
            v-model="rule.upstream_status"
            :precision="0"
            :min="100"
            :max="599"
            :input-attrs="{ required: true }"
        /></label>
        <label
          >{{ t('routeForm.publicStatus')
          }}<InputNumber
            :placeholder="t('forms.httpExample')"
            v-model="rule.status"
            :precision="0"
            :min="400"
            :max="599"
            :input-attrs="{ required: true }"
        /></label>
        <label
          >{{ t('routeForm.errorCode')
          }}<Input
            v-model.trim="rule.code"
            placeholder="ORDER_NOT_FOUND"
            :input-attrs="{ required: true, pattern: '[A-Z][A-Z0-9_]{1,63}' }"
        /></label>
        <label
          >{{ t('routeForm.message')
          }}<Input
            v-model.trim="rule.message"
            :placeholder="t('routeForm.errorMessageExample')"
            :input-attrs="{ required: true, maxlength: '200' }"
        /></label>
      </div>
      <PredicateEditor
        v-if="route.public_response.format !== 'raw'"
        v-model="rule.business"
        :label="t('routeForm.useABusinessErrorCondition')"
      />
      <Button
        type="text"
        status="danger"
        @click="route.outcome.errors.splice(index, 1)"
        >{{ t('routeForm.removeErrorMapping') }}</Button
      >
    </fieldset>
    <Button
      size="small"
      @click="
        route.outcome.errors.push({ upstream_status: 400, status: 400, code: '', message: '' })
      "
      >{{ t('routeForm.addErrorMapping') }}</Button
    >
  </section>
  <section
    v-show="activeSection === 'api-test'"
    id="api-test"
    class="panel padded editor-section"
  >
    <slot name="test" />
  </section>
  <Modal
    v-if="pendingFormat"
    :title="t('formatChange.title')"
    :busy="false"
    :submit="t('formatChange.confirm')"
    @close="pendingFormat = undefined"
    @submit="confirmFormatChange"
  >
    <p>{{ t('formatChange.description') }}</p>
    <ul>
      <li
        v-for="effect in pendingFormat.effects"
        :key="effect"
      >
        {{ effect }}
      </li>
    </ul>
  </Modal>
</template>

<style scoped>
.route-preview {
  display: grid;
  gap: 10px;
  padding: 20px;
  background: var(--color-fill-1);
  overflow-wrap: anywhere;
  align-self: start;
}
@container workspace (min-width: 1000px) {
  #api-base {
    grid-template-columns: minmax(0, 2fr) minmax(300px, 1fr);
    column-gap: 32px;
  }
  #api-base > :not(.route-preview) {
    grid-column: 1;
  }
  #api-base:has(> fieldset) .route-preview {
    grid-row: 1 / span 2;
  }
  .route-preview {
    grid-column: 2;
    grid-row: 1;
    position: sticky;
    top: 60px;
  }
}
#api-base .route-method {
  max-width: 144px;
}
.endpoint-fields {
  display: grid;
  grid-template-columns: 128px minmax(0, 1fr);
  gap: 16px;
}
#api-base > .form-grid {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
@container workspace (max-width: 400px) {
  .endpoint-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
@container workspace (max-width: 640px) {
  #api-base > .form-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
.select-field {
  display: grid;
  gap: 6px;
}
.api-sections {
  position: sticky;
  top: 0;
  z-index: 3;
  display: flex;
  flex-wrap: wrap;
  gap: 8px 18px;
  padding: 0 16px;
  background: var(--color-bg-2);
}
.api-sections :deep(.arco-tabs) {
  width: 100%;
}
.api-sections :deep(.arco-tabs-nav) {
  margin: 0;
}
.editor-section {
  display: grid;
  gap: 20px;
  scroll-margin-top: 64px;
}
.editor-section > .arco-btn {
  justify-self: start;
}
.response-editors {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
  gap: 12px;
}
@media (max-width: 980px) {
  .response-editors {
    grid-template-columns: 1fr;
  }
}
.editor-section :deep(.api-checkbox) {
  display: flex;
  align-items: center;
  flex-direction: row;
  align-self: center;
  gap: 6px;
}
.editor-section :deep(.named-row) {
  display: flex;
  align-items: end;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
