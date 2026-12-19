<script setup lang="ts">
import { IconPlus, IconDelete, IconDown } from '@arco-design/web-vue/es/icon'
import { ref } from 'vue'
import { Button, Checkbox, Input, InputNumber, Select } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import type { APIRoute, Schema, Projection } from '../../../shared/src/api'
import Modal from '../../../shared/src/Modal.vue'
import SchemaEditor from './SchemaEditor.vue'
import ProjectionEditor from './ProjectionEditor.vue'
import ResponseSelection from './ResponseSelection.vue'
import BodyModePicker from './BodyModePicker.vue'
import StreamEditor from './StreamEditor.vue'
import PredicateEditor from './PredicateEditor.vue'
import RawBodyEditor from './RawBodyEditor.vue'
import WebSocketEditor from './WebSocketEditor.vue'

const props = defineProps<{
  route: APIRoute
  importedResponse?: { schema: Schema; mapping: Projection }
}>()
const statuses = Array.from({ length: 100 }, (_, i) => ({ value: i + 200, label: String(i + 200) }))
const businessErrors = Array.from({ length: 200 }, (_, i) => ({
  value: 400 + i,
  label: String(400 + i),
}))
function setStatuses(values: number[]) {
  props.route.outcome.success_statuses = values
  props.route.public_response.status = values[0] ?? 0
}
const standardErrors = [
  [400, 'BAD_REQUEST', 'responseEditor.preset.invalidRequest'],
  [404, 'NOT_FOUND', 'responseEditor.preset.notFound'],
  [429, 'RATE_LIMITED', 'responseEditor.preset.rateLimited'],
  [500, 'UPSTREAM_ERROR', 'responseEditor.preset.upstreamError'],
] as const
function addError(status: number) {
  const item = standardErrors.find((e) => e[0] === status)
  if (!item || props.route.outcome.errors.some((e) => e.upstream_status === status)) return
  props.route.outcome.errors.push({
    upstream_status: status,
    status: status === 500 ? 502 : status,
    code: item[1],
    message: t(item[2]),
  })
}
const pending = ref<() => void>()
const editing = ref<number>()
const mappingView = ref(false)
const ids = new WeakMap<object, number>()
let counter = 0
function id(rule: object) {
  if (!ids.has(rule)) ids.set(rule, ++counter)
  return ids.get(rule)
}
function removeError(index: number) {
  const errors = props.route.outcome.errors
  const rule = errors[index]
  const remove = () => {
    const i = errors.indexOf(rule)
    if (i >= 0) errors.splice(i, 1)
  }
  if (
    rule.code ||
    rule.message ||
    rule.business ||
    rule.status !== 400 ||
    rule.upstream_status !== 400
  )
    pending.value = remove
  else remove()
}
function toggleResponse(checked: boolean) {
  if (checked) {
    props.route.public_response.schema = { type: 'object', properties: {} }
    props.route.public_response.mapping = { properties: {} }
  } else {
    pending.value = () => {
      mappingView.value = false
      delete props.route.public_response.schema
      delete props.route.public_response.mapping
    }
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
  const previous = props.route.public_response.mapping
  const next = build(schema, previous)
  const apply = () => {
    props.route.public_response.mapping = next
    mappingView.value = true
  }
  if (
    previous &&
    JSON.stringify(previous) !== JSON.stringify(next) &&
    (previous.from ||
      previous.expression ||
      previous.when ||
      previous.items ||
      previous.conversion ||
      Object.keys(previous.properties ?? {}).length)
  )
    pending.value = apply
  else apply()
}
function confirmChange() {
  pending.value?.()
  pending.value = undefined
}
</script>
<template>
  <section
    id="api-response"
    class="panel padded response-workspace"
  >
    <BodyModePicker
      v-if="
        route.public_response.format === 'json' &&
        route.public_request.format !== 'raw' &&
        !route.inbound_webhook &&
        !route.task
      "
      :route="route"
      direction="response"
    />
    <section
      v-if="route.public_response.format === 'json' && route.response_mode !== 'transform'"
      class="direct-response"
    >
      <label
        >{{ t('routeForm.upstreamSuccessStatuses') }}
        <Select
          multiple
          allow-search
          :limit="16"
          :options="statuses.filter((s) => s.value !== 206)"
          :model-value="route.outcome.success_statuses"
          @change="(values) => setStatuses(values as number[])"
        />
      </label>
      <p
        v-if="!route.outcome.success_statuses.length"
        role="alert"
      >
        {{ t('routeForm.enterOneOrMore2xxStatuses') }}
      </p>
      <label
        >{{ t('bodyMode.errors') }}
        <Select
          multiple
          allow-search
          :limit="64"
          :options="businessErrors"
          v-model="route.outcome.error_statuses"
        />
      </label>
      <small>{{ t('bodyMode.errorHint') }}</small>
      <SchemaEditor
        v-if="route.public_response.schema"
        :schema="route.public_response.schema"
        :label="t('bodyMode.schema')"
      />
    </section>
    <template v-else>
      <section
        id="api-outcomes"
        v-if="route.public_response.mode === 'single'"
      >
        <h2>
          {{
            route.inbound_webhook
              ? t('responseEditor.upstreamAcknowledgement')
              : t('responseEditor.successCriteria')
          }}
        </h2>
        <PredicateEditor
          success
          :status-only="route.public_response.format === 'raw'"
          v-model="route.outcome.success"
          :label="t('routeForm.useABusinessSuccessCondition')"
        >
          <div class="statuses">
            <span>{{ t('routeForm.upstreamSuccessStatuses') }}</span>
            <Select
              multiple
              allow-search
              :aria-label="t('routeForm.upstreamSuccessStatuses')"
              :options="statuses"
              v-model="route.outcome.success_statuses"
            />
            <small
              role="alert"
              v-if="!route.outcome.success_statuses.length"
              >{{ t('routeForm.enterOneOrMore2xxStatuses') }}</small
            >
          </div>
        </PredicateEditor>
      </section>
      <section>
        <h2 v-if="!route.websocket_policy">{{ t('routeForm.publicResponse') }}</h2>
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
          <div class="public-status">
            <label
              ><span>{{ t('routeForm.publicSuccessStatus') }}<i aria-hidden="true"> *</i></span
              ><InputNumber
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
            class="action-row"
          >
            <Button
              :type="mappingView ? 'text' : 'primary'"
              :aria-pressed="!mappingView"
              @click="mappingView = false"
              >{{ t('routeForm.dataSchema') }}</Button
            >
            <Button
              :type="mappingView ? 'primary' : 'text'"
              :aria-pressed="mappingView"
              @click="mappingView = true"
              >{{ t('routeForm.dataMapping') }}</Button
            >
            <Button
              v-if="route.public_response.schema"
              size="small"
              @click="syncResponseMapping"
              >{{ t('routeForm.matchMappingToSchema') }}</Button
            >
          </div>
          <div
            v-if="route.public_response.schema && route.public_response.mapping"
            class="response-editors"
          >
            <div
              v-show="!mappingView"
              @reveal-field="mappingView = false"
            >
              <SchemaEditor
                :schema="route.public_response.schema"
                :label="t('routeForm.dataSchema')"
              />
            </div>
            <div
              v-show="mappingView"
              @reveal-field="mappingView = true"
            >
              <ProjectionEditor
                :schema="route.public_response.schema"
                :projection="route.public_response.mapping"
                :label="t('routeForm.dataMapping')"
              />
            </div>
          </div>
        </template>
      </section>

      <section v-if="route.public_response.mode === 'single'">
        <div class="action-row errors-heading">
          <h2>{{ t('routeForm.errorMapping') }} ({{ route.outcome.errors.length }})</h2>
          <Select
            size="small"
            style="width: min(220px, 100%)"
            :aria-label="t('responseEditor.addCommonError')"
            :placeholder="t('responseEditor.addCommonError')"
            :model-value="''"
            :options="
              standardErrors.map(([status, , labelKey]) => ({
                value: status,
                label: (status === 500 ? '500 → 502' : status) + ' · ' + t(labelKey),
                disabled: route.outcome.errors.some((rule) => rule.upstream_status === status),
              }))
            "
            @change="addError(Number($event))"
          />
          <Button
            size="small"
            @click="
              route.outcome.errors.push({
                upstream_status: 400,
                status: 400,
                code: '',
                message: '',
              })
            "
            type="text"
            ><template #icon><IconPlus /></template>{{ t('routeForm.addErrorMapping') }}</Button
          >
        </div>
        <div
          v-if="route.outcome.errors.length"
          class="error-list"
          :class="{ raw: route.public_response.format === 'raw' }"
        >
          <div
            class="rule-fields headings column-heading"
            aria-hidden="true"
          >
            <span
              v-for="name in [
                'routeForm.upstreamStatus',
                'routeForm.publicStatus',
                'routeForm.errorCode',
                'routeForm.message',
              ] as const"
              :key="name"
              >{{ t(name) }}<i> *</i></span
            >
            <span v-if="route.public_response.format !== 'raw'">{{
              t('responseEditor.matchCondition')
            }}</span>
          </div>
          <div
            role="group"
            :aria-label="t('routeForm.errorMapping') + (index + 1)"
            v-for="(rule, index) in route.outcome.errors"
            :key="id(rule)"
            class="error-rule"
          >
            <div class="rule-fields">
              <label
                ><span>{{ t('routeForm.upstreamStatus') }}<i aria-hidden="true"> *</i></span
                ><InputNumber
                  hide-button
                  :placeholder="t('forms.httpExample')"
                  v-model="rule.upstream_status"
                  :precision="0"
                  :min="100"
                  :max="599"
                  :input-attrs="{ required: true }"
              /></label>
              <label
                ><span>{{ t('routeForm.publicStatus') }}<i aria-hidden="true"> *</i></span
                ><InputNumber
                  hide-button
                  :placeholder="t('forms.httpExample')"
                  v-model="rule.status"
                  :precision="0"
                  :min="400"
                  :max="599"
                  :input-attrs="{ required: true }"
              /></label>
              <label
                ><span>{{ t('routeForm.errorCode') }}<i aria-hidden="true"> *</i></span
                ><Input
                  v-model.trim="rule.code"
                  placeholder="ORDER_NOT_FOUND"
                  :input-attrs="{ required: true, pattern: '[A-Z][A-Z0-9_]{1,63}' }"
              /></label>
              <label
                ><span>{{ t('routeForm.message') }}<i aria-hidden="true"> *</i></span
                ><Input
                  v-model.trim="rule.message"
                  :placeholder="t('routeForm.errorMessageExample')"
                  :input-attrs="{ required: true, maxlength: '200' }"
              /></label>
              <button
                v-if="route.public_response.format !== 'raw'"
                type="button"
                class="condition-toggle"
                :aria-expanded="editing === id(rule)"
                @click="editing = editing === id(rule) ? undefined : id(rule)"
              >
                <span>{{
                  !rule.business
                    ? t('responseEditor.statusOnly')
                    : rule.business.expression
                      ? 'CEL'
                      : (rule.business.path || t('responseEditor.selectField')) +
                        ' = ' +
                        JSON.stringify(rule.business.equals)
                }}</span
                ><IconDown />
              </button>
              <Button
                class="remove-rule"
                type="text"
                :aria-label="t('routeForm.removeErrorMapping')"
                :title="t('routeForm.removeErrorMapping')"
                @click="removeError(index)"
                ><template #icon><IconDelete /></template
              ></Button>
            </div>
            <div
              v-if="route.public_response.format !== 'raw'"
              class="condition-panel"
              v-show="editing === id(rule)"
              @reveal-field.capture="editing = id(rule)"
              @invalid.capture="editing = id(rule)"
            >
              <PredicateEditor
                v-model="rule.business"
                :label="t('routeForm.useABusinessErrorCondition')"
              />
            </div>
          </div>
        </div>
      </section>
    </template>
    <Modal
      v-if="pending"
      :busy="false"
      danger
      :title="t('projectionEditor.discardTitle')"
      :submit="t('projectionEditor.discardConfirm')"
      @close="pending = undefined"
      @submit="confirmChange"
    >
      <p>
        {{ t('responseEditor.replaceRulesWarning') }}
      </p>
    </Modal>
  </section>
</template>
<style scoped>
.direct-response,
.direct-response label {
  display: grid;
  gap: 8px;
  min-width: 0;
}
.response-workspace {
  display: grid;
  gap: 20px;
}
section,
.statuses,
.error-rule {
  display: grid;
  gap: 12px;
  min-width: 0;
}
.response-workspace > section + section {
  border-top: 1px solid var(--line);
  padding-top: 18px;
}
.statuses {
  width: min(100%, 300px);
  color: var(--color-text-2);
  gap: 6px;
}
i {
  color: rgb(var(--danger-6));
  font-style: normal;
}
.public-status {
  display: flex;
  gap: 16px;
  flex-wrap: wrap;
  align-items: end;
}
.public-status > label:first-child {
  width: min(100%, 300px);
  display: grid;
  gap: 6px;
}
.public-status > .arco-checkbox {
  min-height: 32px;
}

.errors-heading h2 {
  margin-right: auto;
}
.error-list {
  container: rules / inline-size;
  min-width: 0;
  --columns: 120px 120px minmax(0, 1fr) minmax(0, 1.4fr) minmax(0, 1fr) 32px;
}
.error-list.raw {
  --columns: 120px 120px minmax(0, 1fr) minmax(0, 1.4fr) 32px;
}
.error-rule {
  border-bottom: 1px solid var(--line);
  padding: 10px 12px;
}
.rule-fields {
  display: grid;
  grid-template-columns: var(--columns);
  gap: 12px;
  align-items: center;
}
.headings {
  background: var(--color-fill-1);
  padding: 10px 12px;
}
.rule-fields label {
  display: grid;
  min-width: 0;
  gap: 6px;
}
.rule-fields label > span:first-child {
  position: absolute;
  clip-path: inset(50%);
  width: 1px;
  height: 1px;
  overflow: hidden;
}
.condition-toggle {
  background: transparent;
  border: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  cursor: pointer;
  color: var(--color-text-2);
  font: inherit;
  height: 32px;
  min-width: 0;
}
.condition-toggle span {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.condition-toggle svg {
  flex: none;
  font-size: 12px;
}
.condition-toggle:hover,
.condition-toggle[aria-expanded='true'] {
  color: rgb(var(--primary-6));
}
.condition-toggle[aria-expanded='true'] svg {
  transform: rotate(180deg);
}
.rule-fields .remove-rule {
  color: var(--color-text-2);
  padding: 0;
}
.rule-fields .remove-rule:hover {
  color: rgb(var(--danger-6));
  background: var(--color-danger-light-1);
}
.condition-panel {
  min-width: 0;
  padding: 8px 0;
}
@container rules (max-width:800px) {
  .headings {
    display: none;
  }
  .rule-fields {
    grid-template-columns: repeat(2, minmax(0, 1fr)) 32px;
    align-items: end;
  }
  .rule-fields label > span:first-child {
    position: static;
    width: auto;
    height: auto;
    clip-path: none;
  }
  .rule-fields label:nth-child(n + 3) {
    grid-column: 1/-1;
  }
  .remove-rule {
    grid-column: 3;
    grid-row: 1;
  }
  .condition-toggle {
    grid-column: 1/-1;
  }
}
</style>
