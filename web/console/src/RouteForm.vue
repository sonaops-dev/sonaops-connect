<script setup lang="ts">
import DisplayMetadataField from '../../shared/src/DisplayMetadataField.vue'
import { displayNameLimit, displayDescriptionLimit } from '../../shared/src/displayText'
import HttpMethod from '../../shared/src/HttpMethod.vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import { t } from '../../shared/src/locale'
import BodyModePicker from './api/BodyModePicker.vue'
import { directRequest } from './api/bodyModes'
import MappingPreview from './api/MappingPreview.vue'
import { useConsoleAccess } from './access'
import {
  Button,
  Input,
  Radio,
  RadioGroup,
  Select,
  TabPane,
  Tabs,
  Textarea,
} from '@arco-design/web-vue'
import { computed, nextTick, ref, watch } from 'vue'
import RuntimeLimits from './api/RuntimeLimits.vue'
import Modal from '../../shared/src/Modal.vue'
import CallPolicyEditor from './api/CallPolicyEditor.vue'
import LimitField from '../../shared/src/LimitField.vue'
import type { APIRoute, Projection, RequestSpec, Schema } from '../../shared/src/api'
import { responseMode, requestFormat } from './api/formats'
import { inferPathParameters, affectedPaths, removePaths } from './api/editor'
import { businessPath, businessPathPattern, publicRoutePrefix } from './api/publicRoutePath'
import ResponseWorkspace from './api/ResponseWorkspace.vue'
import RequestBindings from './api/RequestBindings.vue'
import RequestEditor from './api/RequestEditor.vue'
import RequestSelection from './api/RequestSelection.vue'

import type { GroupChoice, ServiceChoice } from './consoleAPI'
import { productLabel, servicesForGroup } from './products'

const props = defineProps<{
  route: APIRoute
  apiId?: string
  blocked?: boolean
  groups: GroupChoice[]
  services: ServiceChoice[]
  importedResponse?: { schema: Schema; mapping: Projection }
  importedRequest?: { request: RequestSpec; bindings: APIRoute['bindings'] }
  invalidSections?: string[]
  importFixed?: boolean
}>()
const publicPrefix = computed(() => publicRoutePrefix(props.route.path))
const publicBusinessPath = computed({
  get: () => businessPath(props.route.path),
  set: (path: string) => {
    props.route.path = publicPrefix.value + path.trim()
  },
})
const taskBasePath = computed({
  get: () => businessPath(props.route.task?.base_path ?? ''),
  set: (path: string) => {
    const task = props.route.task
    if (!task) return
    const previous = task.base_path
    const base = publicRoutePrefix(previous) + path.trim()
    task.base_path = base
    props.route.path = base + props.route.path.slice(previous.length)
    const recovery = props.route.call_policy?.idempotency
    if (recovery?.result_path?.startsWith(previous + '/')) {
      recovery.result_path = base + recovery.result_path.slice(previous.length)
    }
  },
})
const availableServices = computed(() =>
  servicesForGroup(props.groups, props.route.group_id, props.services),
)
const selectedService = computed(() =>
  props.services.find((service) => service.id === props.route.service_id),
)
const serviceOptions = computed(() => {
  const services = availableServices.value
  const current = selectedService.value
  return current && !services.some((service) => service.id === current.id)
    ? [...services, { ...current, enabled: false }]
    : services
})
function changeGroup(id: string) {
  if (id === props.route.group_id) return
  props.route.group_id = id
  if (!availableServices.value.some((service) => service.id === props.route.service_id))
    props.route.service_id = ''
}
watch(
  () => [
    props.route.path,
    props.route.service_path,
    props.route.public_request,
    props.route.service_request,
  ],
  () => {
    inferPathParameters(props.route)
  },
)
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
  { id: 'api-request', title: t('workspace.forward') },
  { id: 'api-response', title: t('workspace.response') },
  { id: 'api-policy', title: t('workspace.policy') },
  { id: 'api-test', title: t('workspace.test') },
])
const sectionOptions = computed(() =>
  sections.value.map(({ id, title }) => {
    const errors = props.invalidSections?.filter((section) => section === id).length
    return { value: id, label: errors ? title + ' (' + errors + ')' : title }
  }),
)
const pendingFormat = ref<
  | { kind: 'method'; direction: 'public' | 'service'; effects: string[] }
  | { kind: 'response'; format: APIRoute['public_response']['format']; effects: string[] }
  | {
      kind: 'request'
      direction: 'public' | 'service'
      format: RequestSpec['format']
      fromToggle: boolean
      effects: string[]
    }
>()
const responseModes = ['json', 'raw', 'sse', 'ndjson', 'websocket'] as const
const responseHint = {
  json: 'workspace.hintJson',
  raw: 'workspace.hintRaw',
  sse: 'workspace.hintSse',
  ndjson: 'workspace.hintNdjson',
  websocket: 'workspace.hintWs',
} as const
function proposeResponseFormat(format: APIRoute['public_response']['format']) {
  if (format === props.route.public_response.format) return
  const effects = [t('formatChange.response')]
  if (
    format !== 'json' &&
    directRequest(props.route) &&
    props.route.public_request.format === 'json'
  )
    effects.push(t('bodyMode.switchRequest'))
  if (props.route.stream_policy || props.route.websocket_policy)
    effects.push(t('formatChange.stream'))
  if (format === 'websocket') {
    effects.push(t('formatChange.websocketRequest'))
    if (props.route.call_policy || props.route.task || props.route.transfer_policy)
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
  direction: 'public' | 'service',
  format: RequestSpec['format'],
  fromToggle = false,
) {
  const source = direction === 'public' ? props.route.public_request : props.route.service_request
  if (source.format === format && !(fromToggle && !source.body)) return
  const effects: string[] = []
  if (source.body || source.raw) effects.push(t('formatChange.requestBody'))
  if (format === 'raw') {
    effects.push(t('formatChange.otherRequest'))
    if (props.route.public_response.format === 'json' && props.route.response_mode !== 'transform')
      effects.push(t('bodyMode.switchResponse'))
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
    const target = direction === 'public' ? props.route.service_request : props.route.public_request
    if (target.format === 'raw') effects.push(t('formatChange.otherRequest'))
  }
  if (format === 'json' && directRequest(props.route) && props.route.call_policy?.idempotency)
    effects.push(t('formatChange.retryIdempotency'))
  if (effects.length)
    pendingFormat.value = { kind: 'request', direction, format, fromToggle, effects }
  else requestFormat(props.route, direction, format, fromToggle)
}
function changeMethod(direction: 'public' | 'service', method: string) {
  const route = props.route
  const spec = direction === 'public' ? route.public_request : route.service_request
  if (!bodyAllowed(method) && spec.format !== 'none') {
    const effects = [t('formatChange.requestBody')]
    if (spec.format === 'raw') effects.push(t('formatChange.otherRequest'))
    pendingFormat.value = { kind: 'method', direction, effects }
    return
  }
  route[direction === 'public' ? 'method' : 'service_method'] = method
}
function confirmFormatChange() {
  const change = pendingFormat.value
  if (!change) return
  pendingFormat.value = undefined
  if (change.kind === 'response') responseMode(props.route, change.format)
  else if (change.kind === 'method') {
    requestFormat(props.route, change.direction, 'none')
    changeMethod(change.direction, 'GET')
  } else requestFormat(props.route, change.direction, change.format, change.fromToggle)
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
const access = useConsoleAccess()
const bindingEditor = ref<InstanceType<typeof RequestBindings>>()
const previewOpen = ref(true)
const previewMounted = ref(false)
const previewAvailable = computed(
  () =>
    ['api-request', 'api-response'].includes(activeSection.value) &&
    props.route.public_response.format === 'json' &&
    props.route.public_request.format !== 'raw' &&
    access.can('apis:simulate') &&
    access.can('apis:write') &&
    (!props.apiId ||
      (access.can('apis:simulate', 'api', props.apiId) &&
        access.can('apis:write', 'api', props.apiId))),
)
watch(
  previewAvailable,
  (available) => {
    if (available) previewMounted.value = true
  },
  { immediate: true },
)
const nav = ref<HTMLElement>()
const sectionTabs = ref<HTMLElement>()
const tabOffset = ref(0)
// Keep the active section visible as routes, previews and the sidebar change the available width.
watch(sectionTabs, (element, _, cleanup) => {
  if (!element) return
  const observer = new ResizeObserver(([entry]) => {
    tabOffset.value = Math.round(entry.contentRect.width * 0.2)
  })
  observer.observe(element)
  cleanup(() => observer.disconnect())
})
const positions = new Map<string, number>()
function scrollArea() {
  const body = nav.value?.closest<HTMLElement>('.page-view__body')
  if (body && ['auto', 'scroll'].includes(getComputedStyle(body).overflowY)) return body
  return nav.value?.closest<HTMLElement>('.workspace-page') ?? document.scrollingElement
}
function togglePreview() {
  previewOpen.value = !previewOpen.value
  if (previewOpen.value) scrollArea()?.scrollTo(0, 0)
}
watch(activeSection, async (current, previous) => {
  const area = scrollArea()
  if (!area) return
  positions.set(previous, area.scrollTop)
  await nextTick()
  if (activeSection.value === current) area.scrollTo(0, positions.get(current) ?? 0)
})
</script>

<template>
  <nav
    ref="nav"
    class="api-sections"
    :class="{ 'test-nav': activeSection === 'api-test' }"
    :aria-label="t('routeForm.apiEditorSections')"
  >
    <div
      v-if="
        activeSection !== 'api-base' &&
        !previewAvailable &&
        (publicBusinessPath || route.service_id)
      "
      class="route-line"
    >
      <HttpMethod :method="route.method" /><code :title="route.path">{{ route.path }}</code
      ><span aria-hidden="true">→</span><HttpMethod :method="route.service_method" /><code
        :title="route.service_path"
        >{{ route.service_path || t('routeForm.selectService') }}</code
      >
    </div>
    <Button
      v-if="previewAvailable"
      size="small"
      :aria-expanded="previewOpen"
      @click="togglePreview"
    >
      {{ t(previewOpen ? 'httpCompare.close' : 'httpCompare.open') }}
    </Button>
    <div
      ref="sectionTabs"
      class="section-tabs"
    >
      <Tabs
        v-model:active-key="activeSection"
        hide-content
        :scroll-position="tabOffset"
      >
        <TabPane
          v-for="section in sectionOptions"
          :key="section.value"
          :title="section.label"
        />
      </Tabs>
    </div>
  </nav>
  <MappingPreview
    v-if="previewMounted"
    @locate="bindingEditor?.locate($event)"
    v-show="previewAvailable && previewOpen"
    :visible="previewAvailable && previewOpen"
    :api-id="apiId"
    :route="route"
    :response="activeSection === 'api-response'"
  />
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
    class="editor-section"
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
          v-model="taskBasePath"
          placeholder="jobs/export"
          :input-attrs="{
            'aria-label': t('task.publicBase'),
            required: true,
            pattern: businessPathPattern,
          }"
        >
          <template #prefix
            ><code>{{ publicRoutePrefix(route.task.base_path) }}</code></template
          >
        </Input>
      </label>
      <p>{{ t('task.operation') }}: {{ route.task.role }}</p>
    </fieldset>
    <div class="basics-layout">
      <div class="basics-column">
        <div class="form-grid identity-fields">
          <h3 class="full">{{ t('workspace.identity') }}</h3>
          <DisplayMetadataField
            required
            class="full"
            v-model="route.name"
            field="name"
            :label="t('routeForm.apiName')"
            :placeholder="t('routeForm.nameExample')"
            :limit="displayNameLimit"
          />
          <slot name="identity" />
          <div class="select-field">
            <span>{{ t('routeForm.apiGroup') }}</span
            ><Select
              :model-value="route.group_id"
              @change="changeGroup(String($event ?? ''))"
              allow-search
              :disabled="importFixed"
              :aria-label="t('routeForm.apiGroup')"
              :placeholder="t('routeForm.selectGroup')"
              :options="groups.map((row) => ({ label: productLabel(row), value: row.id }))"
            />
          </div>
          <DisplayMetadataField
            multiline
            class="full"
            :model-value="route.description ?? ''"
            @update:model-value="route.description = $event"
            field="description"
            :label="t('routeForm.apiDescription')"
            :placeholder="t('routeForm.descriptionExample')"
            :limit="displayDescriptionLimit"
          />
        </div>
      </div>
      <div class="routing-fields">
        <div class="basics-column">
          <div class="form-grid access-fields">
            <h3 class="full">{{ t('apiUx.publicAccess') }}</h3>
            <div class="endpoint-fields full">
              <div class="select-field route-method">
                <span>{{ t('routeForm.publicMethod') }}</span
                ><Select
                  :model-value="route.method"
                  @change="changeMethod('public', String($event))"
                  :disabled="importFixed || !!route.websocket_policy || !!route.task"
                  :aria-label="t('routeForm.publicMethod')"
                  :options="methods"
                />
              </div>
              <label v-if="!route.task">
                {{ t('routeForm.businessPath') }}
                <Input
                  v-model="publicBusinessPath"
                  :input-attrs="{
                    'aria-label': t('routeForm.businessPath'),
                    required: true,
                    pattern: businessPathPattern,
                  }"
                  placeholder="demo/inventory"
                >
                  <template #prefix
                    ><code>{{ publicPrefix }}</code></template
                  >
                </Input>
              </label>
            </div>
            <div class="select-field full public-path-preview">
              <span>{{ t('routeForm.publicPathPreview') }}</span>
              <div class="public-path-value">
                <code>{{ route.path }}</code>
                <CopyButton
                  v-if="publicBusinessPath"
                  :value="route.path"
                  :name="t('routeForm.publicPathPreview')"
                />
              </div>
            </div>
            <div class="select-field full">
              <span>{{ t('workspace.responseMode') }}</span>
              <RadioGroup
                type="button"
                class="mode-options"
                :aria-label="t('workspace.responseMode')"
                :model-value="route.public_response.format"
                @change="(value) => proposeResponseFormat(value as (typeof responseModes)[number])"
              >
                <Radio
                  v-for="format in responseModes"
                  :key="format"
                  :value="format"
                >
                  {{
                    format === 'raw'
                      ? t('raw.pass')
                      : format === 'websocket'
                        ? 'WebSocket'
                        : format.toUpperCase()
                  }}
                </Radio>
              </RadioGroup>
              <small
                v-if="
                  route.public_response.format !== 'json' || route.response_mode === 'transform'
                "
                class="mode-hint"
                >{{ t(responseHint[route.public_response.format]) }}</small
              >
            </div>
            <div
              class="full"
              v-if="!route.task && !route.websocket_policy"
            >
              <BodyModePicker
                v-if="route.public_request.format !== 'raw'"
                :route="route"
                direction="request"
              />
              <BodyModePicker
                v-if="
                  route.public_response.format === 'json' && route.public_request.format !== 'raw'
                "
                :route="route"
                direction="response"
              />
            </div>
          </div>
        </div>
        <div class="basics-column">
          <div class="form-grid service-fields">
            <h3 class="full">{{ t('apiUx.serviceRequest') }}</h3>
            <div class="select-field">
              <span>{{ t('routeForm.service') }}</span
              ><Select
                v-model="route.service_id"
                allow-search
                :disabled="importFixed"
                :aria-label="t('routeForm.service')"
                :placeholder="t('routeForm.selectService')"
                :options="
                  serviceOptions.map((row) => ({
                    label: row.name,
                    value: row.id,
                    disabled: !row.enabled,
                  }))
                "
              />
            </div>
            <div class="endpoint-fields full">
              <div class="select-field route-method">
                <span>{{ t('routeForm.serviceMethod') }}</span
                ><Select
                  :model-value="route.service_method"
                  @change="changeMethod('service', String($event))"
                  :disabled="importFixed || !!route.websocket_policy"
                  :aria-label="t('routeForm.serviceMethod')"
                  :options="methods"
                />
              </div>
              <label
                >{{ t('routeForm.servicePath')
                }}<Input
                  v-model.trim="route.service_path"
                  :readonly="importFixed"
                  :input-attrs="{ 'aria-label': t('routeForm.servicePath'), required: true }"
                  placeholder="/…"
              /></label>
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>
  <section
    v-show="activeSection === 'api-policy'"
    id="api-policy"
    class="panel padded editor-section"
  >
    <div class="policy-body">
      <RuntimeLimits
        :route="route"
        :visible="activeSection === 'api-policy'"
      />
      <section v-if="route.transfer_policy">
        <h3>{{ t('workspace.transferLimits') }}</h3>
        <div class="form-grid">
          <LimitField
            kind="time"
            :label="t('workspace.transferDuration')"
            v-model="route.transfer_policy.max_duration_ms"
            :min="100"
            :max="3600000"
          />
          <LimitField
            kind="time"
            :label="t('workspace.transferIdle')"
            v-model="route.transfer_policy.idle_timeout_ms"
            :min="100"
            :max="300000"
          />
          <LimitField
            kind="time"
            :label="t('workspace.transferWrite')"
            v-model="route.transfer_policy.write_timeout_ms"
            :min="100"
            :max="30000"
          />
        </div>
      </section>
      <CallPolicyEditor
        v-if="!route.websocket_policy"
        v-model="route.call_policy"
        :direct="directRequest(route) && route.public_request.format === 'json'"
        :streaming="route.public_response.mode !== 'single'"
      />
    </div>
  </section>

  <section
    v-show="activeSection === 'api-request'"
    id="api-request"
    class="panel padded editor-section"
  >
    <BodyModePicker
      v-if="!route.task && !route.websocket_policy && route.public_request.format !== 'raw'"
      :route="route"
      direction="request"
    />
    <RequestSelection
      v-if="importedRequest && route.request_mode === 'transform'"
      :route="route"
      :candidate="importedRequest"
    />
    <RequestEditor
      :spec="route.public_request"
      :untyped="route.request_mode === 'passthrough'"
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
    <RequestEditor
      v-if="!directRequest(route)"
      :spec="route.service_request"
      :title="t('routeForm.serviceRequest')"
      :body-allowed="bodyAllowed(route.service_method)"
      @format="(value, fromToggle) => proposeRequestFormat('service', value, fromToggle)"
    />
    <RequestBindings
      v-if="!directRequest(route)"
      ref="bindingEditor"
      :route="route"
    />
  </section>

  <ResponseWorkspace
    v-show="activeSection === 'api-response'"
    :route="route"
    :imported-response="importedResponse"
  />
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
.endpoint-fields {
  display: grid;
  grid-template-columns: 132px minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}
.select-field {
  display: grid;
  gap: 8px;
  min-width: 0;
  color: var(--color-text-2);
}
.public-path-preview {
  gap: 4px;
}
.public-path-value {
  display: flex;
  align-items: center;
  gap: 8px;
}
.public-path-value code {
  min-width: 0;
  overflow-wrap: anywhere;
  color: var(--color-text-1);
}
.api-sections {
  position: sticky;
  top: 0;
  z-index: 3;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 16px;
  padding: 0 20px;
  background: var(--color-bg-2);
}
.api-sections.test-nav {
  position: static;
}
.section-tabs {
  flex: 1 1 230px;
  min-width: 0;
  order: -1;
}
@container workspace (max-width: 760px) {
  .api-sections {
    padding-inline: 8px;
  }
  .section-tabs {
    flex-basis: 100%;
  }
  .api-sections > .arco-btn {
    margin-bottom: 8px;
  }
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
.service-fields {
  width: 100%;
  min-width: 0;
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
.route-line {
  max-width: 45%;
  font-size: 13px;
}
@container workspace (max-width: 959px) {
  .route-line {
    max-width: 100%;
    width: 100%;
    padding: 4px 0 10px;
  }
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

#api-base {
  padding: 20px;
}
#api-base > fieldset {
  border: 0;
  margin: 0;
  padding: 0;
}
.basics-layout,
.routing-fields,
.basics-column {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-content: start;
  gap: 20px;
}
.basics-column {
  container: settings / inline-size;
}
.routing-fields > .basics-column + .basics-column {
  padding-top: 20px;
  border-top: 1px solid var(--color-border-2);
}
@container workspace (min-width: 960px) {
  .basics-layout {
    grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
  }
  .routing-fields {
    padding-inline-start: 20px;
    border-inline-start: 1px solid var(--color-border-2);
  }
}
@container workspace (max-width: 959px) {
  .routing-fields {
    padding-top: 20px;
    border-top: 1px solid var(--color-border-2);
  }
}
.basics-column h3 {
  display: flex;
  align-items: center;
  gap: 8px;
}
.basics-column :deep(.form-grid > *) {
  min-width: 0;
}
.service-fields {
  grid-template-columns: minmax(0, 1fr);
}
@container settings (min-width: 792px) {
  .service-fields {
    grid-template-columns: minmax(0, 1fr) minmax(0, 2fr);
  }
  .service-fields > .endpoint-fields {
    grid-column: auto;
  }
}
@container settings (max-width: 539px) {
  .basics-column :deep(.form-grid) {
    grid-template-columns: minmax(0, 1fr);
  }
}
@container settings (max-width: 399px) {
  .endpoint-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
@container workspace (max-width: 640px) {
  #api-base {
    padding: 16px;
  }
}
#api-policy {
  max-width: 1100px;
}
.policy-body {
  display: grid;
  gap: 24px;
  min-width: 0;
}
.policy-body > :deep(section) {
  display: grid;
  gap: 16px;
  min-width: 0;
}
.policy-body > :deep(section + section) {
  border-top: 1px solid var(--line);
  padding-top: 24px;
}
.policy-body :deep(.form-grid) {
  align-items: start;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 288px), 1fr));
  gap: 16px 24px;
}
@media (max-height: 640px) {
  .api-sections {
    position: static;
  }
}
.basics-column :deep(.option-fields) {
  padding-top: 16px;
  border-top: 1px solid var(--line);
}
.basics-column :deep(label.option-toggle) {
  justify-content: space-between;
  display: flex;
  flex-direction: row;
  gap: 8px;
  align-items: center;
  color: var(--color-text-2);
  font-weight: 400;
}

.mode-options {
  display: inline-flex;
  flex-wrap: wrap;
  justify-self: start;
  max-width: 100%;
}
.mode-hint {
  color: var(--color-text-2);
  font-size: 13px;
  line-height: 20px;
}
</style>
