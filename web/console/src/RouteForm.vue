<script setup lang="ts">
import { Button, Collapse, CollapseItem, Input, Select, TabPane, Tabs, Textarea } from '@arco-design/web-vue'
import { computed } from 'vue'
import OptionalNumber from '../../shared/src/OptionalNumber.vue'
import type { APIRoute, Projection, RequestSpec, Schema } from '../../shared/src/api'
import { missingUpstreamTargets, requestPaths } from './api/editor'
import RequestEditor from './api/RequestEditor.vue'
import RequestSelection from './api/RequestSelection.vue'
import SchemaEditor from './api/SchemaEditor.vue'
import SourceEditor from './api/SourceEditor.vue'
import ProjectionEditor from './api/ProjectionEditor.vue'
import ResponseSelection from './api/ResponseSelection.vue'
import PredicateEditor from './api/PredicateEditor.vue'

const props = defineProps<{
  route: APIRoute
  groups: { id: string; name: string }[]
  upstreams: { id: string; name: string; enabled: boolean }[]
  importedResponse?: { schema: Schema; mapping: Projection }
  importedRequest?: { request: RequestSpec; bindings: APIRoute['bindings'] }
}>()
const methods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']
const publicPaths = computed(() => requestPaths(props.route.public_request))
const upstreamPaths = computed(() => requestPaths(props.route.upstream_request))
const missingPublicPath = computed(() => Array.from(props.route.path.matchAll(/\{([^}]+)\}/g), (match) => match[1])
  .filter((name) => !Object.hasOwn(props.route.public_request.path ?? {}, name)))
const missingBindings = computed(() => missingUpstreamTargets(
  props.route.upstream_request,
  new Set(props.route.bindings.map((binding) => binding.target)),
))
const bodyAllowed = (method: string) => ['POST', 'PUT', 'PATCH', 'DELETE'].includes(method)
const sections = [
  { id: 'api-base', title: 'Endpoint' },
  { id: 'api-request-public', title: 'Public request' },
  { id: 'api-request-upstream', title: 'Upstream request' },
  { id: 'api-bindings', title: 'Bindings' },
  { id: 'api-response', title: 'Public response' },
  { id: 'api-outcomes', title: 'Outcomes' },
]
const activeSection = defineModel<string>('section', { default: 'api-base' })
const expandedAdvanced = defineModel<string[]>('expandedAdvanced', { default: () => [] })

function toggleResponse(event: Event) {
  if ((event.target as HTMLInputElement).checked) {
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
    const fields = { from: previous?.from, when: previous?.when }
    const kind = Array.isArray(node.type) ? node.type[0] : node.type
    if (kind === 'object') {
      const mappings = Object.fromEntries(Object.entries(node.properties ?? {}).map(([name, property]) =>
        [name, build(property, previous?.properties?.[name])],
      ))
      return { ...fields, properties: mappings }
    }
    if (kind === 'array' && node.items) return { ...fields, items: build(node.items, previous?.items) }
    return { ...fields, conversion: previous?.conversion }
  }
  props.route.public_response.mapping = build(schema, props.route.public_response.mapping)
}

function setSuccessStatuses(event: Event) {
  const field = event.target as HTMLInputElement
  const values = field.value.split(/[\s,]+/).filter(Boolean).map(Number)
  const valid = values.length > 0 && values.every((value) => Number.isInteger(value) && value >= 200 && value < 300)
  field.setCustomValidity(valid ? '' : 'Enter one or more 2xx statuses.')
  if (valid) props.route.outcome.success_statuses = [...new Set(values)]
}
</script>

<template>
  <nav class="api-sections" aria-label="API editor sections">
    <Tabs v-model:active-key="activeSection">
      <TabPane v-for="section in sections" :key="section.id" :title="section.title" />
    </Tabs>
  </nav>

  <section v-show="activeSection === 'api-base'" id="api-base" class="panel padded editor-section">
    <h2>Endpoint</h2>
    <div class="form-grid">
      <label>API Name<Input v-model.trim="route.name" :input-attrs="{ 'aria-label': 'API Name', required: true }" :max-length="120" /></label>
      <div style="display: grid; gap: 6px; font-size: 13px"><span>API group</span><Select v-model="route.group_id" aria-label="API group" placeholder="Select group" :options="groups.map(row => ({ label: row.name, value: row.id }))" /></div>
      <div style="display: grid; gap: 6px; font-size: 13px"><span>Public method</span><Select v-model="route.method" aria-label="Public method" :options="methods" /></div>
      <label>Public path<Input v-model.trim="route.path" :input-attrs="{ 'aria-label': 'Public path', required: true }" placeholder="/api/v1/…" /></label>
      <div style="display: grid; gap: 6px; font-size: 13px"><span>Upstream</span><Select v-model="route.upstream_id" aria-label="Upstream" placeholder="Select upstream" :options="upstreams.map(row => ({ label: row.name, value: row.id, disabled: !row.enabled }))" /></div>
      <div style="display: grid; gap: 6px; font-size: 13px"><span>Upstream method</span><Select v-model="route.upstream_method" aria-label="Upstream method" :options="methods" /></div>
      <label class="full">Upstream path<Input v-model.trim="route.upstream_path" :input-attrs="{ 'aria-label': 'Upstream path', required: true }" placeholder="/…" /></label>
      <label class="full">API description<Textarea v-model.trim="route.description" aria-label="API description" :auto-size="{ minRows: 2 }" :max-length="4000" /></label>
    </div>
    <Collapse v-model:active-key="expandedAdvanced" class="advanced-settings"><CollapseItem key="advanced" header="Advanced settings">
      <div class="form-grid">
        <label>Request timeout (ms)<OptionalNumber v-model="route.timeout_ms" :min="100" :max="10000" /></label>
        <label>Rate limit per application (requests/min)<OptionalNumber v-model="route.rate_per_minute" :min="1" :max="60000" /></label>
      </div>
    </CollapseItem></Collapse>
  </section>

  <section v-show="activeSection === 'api-request-public'" id="api-request-public" class="panel padded editor-section">
    <h2>Public request</h2>
    <RequestSelection v-if="importedRequest" :route="route" :candidate="importedRequest" />
    <RequestEditor :spec="route.public_request" title="Public request" :body-allowed="bodyAllowed(route.method)" public-input />
    <p v-if="missingPublicPath.length" role="status">
      Select or declare these public path parameters, or edit the path template
      <code>{{ missingPublicPath.join(', ') }}</code>.
    </p>
  </section>

  <section v-show="activeSection === 'api-request-upstream'" id="api-request-upstream" class="panel padded editor-section">
    <h2>Upstream request</h2>
    <RequestEditor :spec="route.upstream_request" title="Upstream request" :body-allowed="bodyAllowed(route.upstream_method)" />
  </section>

  <section v-show="activeSection === 'api-bindings'" id="api-bindings" class="panel padded editor-section">
    <h2>Request bindings</h2>
    <p>Target declared fields with path.id, query.id, header.X-Api-Param-Name, or body.field.</p>
    <div v-if="missingBindings.length" role="status" class="editor-section">
      <p>Add bindings for required upstream fields.</p>
      <div v-for="field in missingBindings" :key="field" class="action-row">
        <code>{{ field }}</code>
        <Button v-if="upstreamPaths.includes(field)" type="text" @click="route.bindings.push({ target: field, source: { kind: 'public' } })">Bind {{ field }}</Button>
      </div>
    </div>
    <datalist id="api-upstream-fields"><option v-for="path in upstreamPaths" :key="path" :value="path" /></datalist>
    <datalist id="api-public-fields"><option v-for="path in publicPaths" :key="path" :value="path" /></datalist>
    <fieldset v-for="(binding, index) in route.bindings" :key="index" class="editor-section">
      <legend>Binding {{ index + 1 }}</legend>
      <div class="binding-columns">
        <label>Upstream target<Input v-model.trim="binding.target" :input-attrs="{ list: 'api-upstream-fields', 'aria-label': 'Binding target', required: true }" placeholder="body.field" /></label>
        <SourceEditor :source="binding.source" field-list="api-public-fields" />
      </div>
      <Button type="text" status="danger" @click="route.bindings.splice(index, 1)">Remove binding</Button>
    </fieldset>
    <Button size="small" @click="route.bindings.push({ target: '', source: { kind: 'public' } })">Add binding</Button>
  </section>

  <section v-show="activeSection === 'api-response'" id="api-response" class="panel padded editor-section">
    <h2>Public response</h2>
    <ResponseSelection v-if="importedResponse" :candidate="importedResponse" @select="applySelectedResponse" />
    <div class="form-grid">
      <label>Public success status<input v-model.number="route.public_response.status" type="number" min="200" max="299" required /></label>
      <label class="api-checkbox"><input type="checkbox" :checked="!!route.public_response.schema" @change="toggleResponse" /> Define response data</label>
    </div>
    <div v-if="route.public_response.schema && route.public_response.mapping" class="response-editors">
      <SchemaEditor :schema="route.public_response.schema" label="Data schema" />
      <ProjectionEditor :projection="route.public_response.mapping" label="Data mapping" />
    </div>
    <Button v-if="route.public_response.schema" size="small" @click="syncResponseMapping">Match mapping to schema</Button>
  </section>

  <section v-show="activeSection === 'api-outcomes'" id="api-outcomes" class="panel padded editor-section">
    <h2>Upstream outcomes</h2>
    <label>Upstream success statuses<input :value="route.outcome.success_statuses.join(', ')" required @change="setSuccessStatuses" /></label>
    <PredicateEditor v-model="route.outcome.success" label="Use a business success condition" />
    <fieldset v-for="(rule, index) in route.outcome.errors" :key="index" class="editor-section">
      <legend>Error mapping {{ index + 1 }}</legend>
      <div class="form-grid">
        <label>Upstream status<input v-model.number="rule.upstream_status" type="number" min="100" max="599" required /></label>
        <label>Public status<input v-model.number="rule.status" type="number" min="400" max="599" required /></label>
        <label>Error code<input v-model.trim="rule.code" required pattern="[A-Z][A-Z0-9_]{1,63}" /></label>
        <label>Message<input v-model.trim="rule.message" required maxlength="200" /></label>
      </div>
      <PredicateEditor v-model="rule.business" label="Use a business error condition" />
      <Button type="text" status="danger" @click="route.outcome.errors.splice(index, 1)">Remove error mapping</Button>
    </fieldset>
    <Button size="small" @click="route.outcome.errors.push({ upstream_status: 400, status: 400, code: '', message: '' })">Add error mapping</Button>
  </section>
</template>

<style scoped>
.api-sections {
  position: sticky;
  top: 0;
  z-index: 2;
  display: flex;
  flex-wrap: wrap;
  gap: 8px 18px;
  padding: 12px 18px;
  background: var(--color-bg-2);
  border: 1px solid var(--line);
  border-radius: 10px;
}
.api-sections :deep(.arco-tabs) { width: 100%; }
.api-sections :deep(.arco-tabs-nav) { margin: 0; }
.editor-section {
  display: grid;
  gap: 12px;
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
.binding-columns {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) minmax(0, 2fr);
  gap: 16px;
  align-items: start;
}
@media (max-width: 980px) {
  .response-editors {
    grid-template-columns: 1fr;
  }
  .binding-columns { grid-template-columns: 1fr; }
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
