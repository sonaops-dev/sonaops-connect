<script setup lang="ts">
import HttpMethod from '../../shared/src/HttpMethod.vue'
import { t } from '../../shared/src/locale'
import {
  Button,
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
import { inferPathParameters, affectedPaths, removePaths } from './api/editor'
import ResponseWorkspace from './api/ResponseWorkspace.vue'
import RequestBindings from './api/RequestBindings.vue'
import RequestEditor from './api/RequestEditor.vue'
import RequestSelection from './api/RequestSelection.vue'
import ConsumerVersionEditor from './api/ConsumerVersionEditor.vue'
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
  invalidSections?: string[]
  importFixed?: boolean
}>()
watch(
  () => [
    props.route.path,
    props.route.upstream_path,
    props.route.public_request,
    props.route.upstream_request,
  ],
  () => {
    inferPathParameters(props.route)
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
const obsolete = computed(() => affectedPaths(props.route))
const confirmingPaths = ref(false)
function clearPaths() {
  removePaths(props.route, obsolete.value)
  confirmingPaths.value = false
}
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
  { id: 'api-upstream', title: t('workspace.forward') },
  { id: 'api-response', title: t('workspace.response') },
  { id: 'api-test', title: t('workspace.test') },
])
const pendingFormat = ref<
  | { kind: 'method'; direction: 'public' | 'upstream'; effects: string[] }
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
function changeMethod(direction: 'public' | 'upstream', method: string) {
  const route = props.route
  const spec = direction === 'public' ? route.public_request : route.upstream_request
  if (!bodyAllowed(method) && spec.format !== 'none') {
    const effects = [t('formatChange.requestBody')]
    if (spec.format === 'raw') effects.push(t('formatChange.otherRequest'))
    pendingFormat.value = { kind: 'method', direction, effects }
    return
  }
  route[direction === 'public' ? 'method' : 'upstream_method'] = method
}
function confirmFormatChange() {
  const change = pendingFormat.value
  if (!change) return
  pendingFormat.value = undefined
  if (change.kind === 'response') responseMode(change.format)
  else if (change.kind === 'method') {
    requestFormat(change.direction, 'none')
    changeMethod(change.direction, 'GET')
  } else requestFormat(change.direction, change.format, change.fromToggle)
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
watch(activeSection, () => {
  document.querySelector('#api-editor-form')?.closest('.page-view__body')?.scrollTo(0, 0)
})
const expandedAdvanced = ref<string[]>([])
watch(
  () => props.route,
  () => {
    expandedAdvanced.value = []
  },
)
</script>

<template>
  <nav
    class="api-sections"
    :aria-label="t('routeForm.apiEditorSections')"
  >
    <div class="route-line">
      <HttpMethod :method="route.method" /><code :title="route.path">{{ route.path }}</code
      ><span aria-hidden="true">→</span><HttpMethod :method="route.upstream_method" /><code
        :title="route.upstream_path"
        >{{ route.upstream_path || t('routeForm.selectUpstream') }}</code
      >
    </div>
    <Tabs v-model:active-key="activeSection">
      <TabPane
        v-for="section in sections"
        :key="section.id"
        :title="
          [section.title, invalidSections?.filter((id) => id === section.id).length || '']
            .join(' ')
            .trim()
        "
      />
    </Tabs>
  </nav>
  <div
    class="path-warning"
    v-if="obsolete.names.length"
    role="alert"
  >
    {{ t('workspace.obsolete') }} <code>{{ obsolete.names.join(', ') }}</code>
    <Button @click="confirmingPaths = true">{{ t('workspace.clean') }}</Button>
  </div>
  <Modal
    v-if="confirmingPaths"
    :title="t('workspace.clean')"
    :busy="false"
    :submit="t('workspace.clean')"
    @close="confirmingPaths = false"
    @submit="clearPaths"
  >
    <p>{{ t('workspace.loss') }}</p>
    <code>{{ obsolete.names.join(', ') }}</code>
    <ul>
      <li
        v-for="binding in obsolete.bindings"
        :key="binding.target"
      >
        {{ binding.target }}
      </li>
    </ul>
  </Modal>

  <section
    v-show="activeSection === 'api-base'"
    id="api-base"
    class="panel padded editor-section"
  >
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
      <WebhookIngressEditor
        class="full"
        v-if="!route.websocket_policy"
        :route="route"
      />
      <div class="endpoint-fields full">
        <div class="select-field route-method">
          <span>{{ t('routeForm.publicMethod') }}</span
          ><Select
            :model-value="route.method"
            @change="changeMethod('public', String($event))"
            :disabled="importFixed || !!route.inbound_webhook || !!route.websocket_policy"
            :aria-label="t('routeForm.publicMethod')"
            :options="methods"
          />
        </div>
        <label
          >{{ t('routeForm.publicPath')
          }}<Input
            v-model.trim="route.path"
            :input-attrs="{
              'aria-label': t('routeForm.publicPath'),
              required: true,
              pattern: route.inbound_webhook ? '/api/webhooks/[^{}]+' : undefined,
              title: route.inbound_webhook ? t('workspace.literal') : undefined,
            }"
            placeholder="/api/v1/…"
        /></label>
      </div>
      <h3 class="full">{{ t('apiUx.responseAndDescription') }}</h3>
      <p
        v-if="route.inbound_webhook"
        class="full"
      >
        {{ t('workspace.literal') }}
      </p>
      <div
        v-else
        class="select-field"
      >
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
          v-if="!route.inbound_webhook && !route.websocket_policy"
          v-model="route.call_policy"
          :streaming="route.public_response.mode !== 'single'"
        /> </CollapseItem
    ></Collapse>
  </section>

  <section
    v-show="activeSection === 'api-request'"
    id="api-request"
    class="panel padded editor-section"
  >
    <RequestSelection
      v-if="importedRequest"
      :route="route"
      :candidate="importedRequest"
    />
    <RequestEditor
      :spec="route.public_request"
      :webhook="!!route.inbound_webhook"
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
    v-show="activeSection === 'api-upstream'"
    id="api-upstream"
    class="panel padded editor-section"
  >
    <div class="form-grid upstream-fields">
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
            :model-value="route.upstream_method"
            @change="changeMethod('upstream', String($event))"
            :disabled="importFixed || !!route.inbound_webhook || !!route.websocket_policy"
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
    </div>
    <RequestEditor
      :spec="route.upstream_request"
      :webhook="!!route.inbound_webhook"
      :title="t('routeForm.upstreamRequest')"
      :body-allowed="bodyAllowed(route.upstream_method)"
      @format="(value, fromToggle) => proposeRequestFormat('upstream', value, fromToggle)"
    />
    <RequestBindings :route="route" />
  </section>

  <ResponseWorkspace
    v-show="activeSection === 'api-response'"
    :route="route"
    :imported-response="importedResponse"
  />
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
#api-base .route-method {
  max-width: 144px;
}
.endpoint-fields {
  display: grid;
  grid-template-columns: 128px minmax(0, 1fr);
  gap: 16px;
}
:is(#api-base > .form-grid, .upstream-fields) {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
@container workspace (max-width: 400px) {
  .endpoint-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
@container workspace (max-width: 640px) {
  :is(#api-base > .form-grid, .upstream-fields) {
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
  gap: 0;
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
  gap: 16px;
  grid-template-columns: minmax(0, 1fr);
  scroll-margin-top: 64px;
}
.editor-section > .arco-btn {
  justify-self: start;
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
#api-base > *,
.upstream-fields {
  width: 100%;
  max-width: 960px;
  min-width: 0;
}
.select-field {
  min-width: 0;
}
.api-sections :deep(.arco-tabs-content) {
  display: none;
}
.route-line,
.path-warning {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  padding-block: 10px;
  color: var(--color-text-2);
}
.route-line code {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.path-warning {
  padding: 12px;
  background: var(--color-warning-light-1);
  flex-wrap: wrap;
  overflow-wrap: anywhere;
}
@container workspace (max-width:640px) {
  .route-line > :nth-child(n + 3) {
    display: none;
  }
}
</style>
