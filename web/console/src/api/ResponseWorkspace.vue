<script setup lang="ts">
import { IconPlus, IconDelete } from '@arco-design/web-vue/es/icon'
import { ref } from 'vue'
import { Button, Checkbox, Input, InputNumber, Select } from '@arco-design/web-vue'
import { locale, t } from '../../../shared/src/locale'
import type { APIRoute, Schema, Projection } from '../../../shared/src/api'
import Modal from '../../../shared/src/Modal.vue'
import SchemaEditor from './SchemaEditor.vue'
import ProjectionEditor from './ProjectionEditor.vue'
import ResponseSelection from './ResponseSelection.vue'
import StreamEditor from './StreamEditor.vue'
import PredicateEditor from './PredicateEditor.vue'
import RawBodyEditor from './RawBodyEditor.vue'
import WebSocketEditor from './WebSocketEditor.vue'

const props = defineProps<{
  route: APIRoute
  importedResponse?: { schema: Schema; mapping: Projection }
}>()
const text = (zh: string, en: string) => (locale.value === 'zh-CN' ? zh : en)
const statuses = Array.from({ length: 100 }, (_, i) => ({ value: i + 200, label: String(i + 200) }))
const pending = ref<() => void>()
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
    <section
      id="api-outcomes"
      v-if="route.public_response.mode === 'single'"
    >
      <h2>
        {{
          route.inbound_webhook
            ? text('上游确认条件', 'Upstream acknowledgement')
            : text('成功判断', 'Success criteria')
        }}
      </h2>
      <PredicateEditor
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
        <Button
          size="small"
          @click="
            route.outcome.errors.push({ upstream_status: 400, status: 400, code: '', message: '' })
          "
          type="text"
          ><template #icon><IconPlus /></template>{{ t('routeForm.addErrorMapping') }}</Button
        >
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
          <Button
            type="text"
            status="danger"
            :aria-label="t('routeForm.removeErrorMapping')"
            :title="t('routeForm.removeErrorMapping')"
            @click="removeError(index)"
            ><template #icon><IconDelete /></template
          ></Button>
        </div>
        <PredicateEditor
          v-if="route.public_response.format !== 'raw'"
          v-model="rule.business"
          :label="t('routeForm.useABusinessErrorCondition')"
        />
      </div>
    </section>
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
        {{
          text(
            '此操作将移除或替换已配置的响应规则，无法撤销。',
            'This will remove or replace configured response rules and cannot be undone.',
          )
        }}
      </p>
    </Modal>
  </section>
</template>
<style scoped>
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
h2 {
  margin: 0;
  font-size: 16px;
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
.error-rule {
  border-left: 3px solid var(--color-border-2);
  padding: 4px 0 4px 16px;
  gap: 16px;
  container: rule / inline-size;
}
.error-rule:focus-within {
  border-color: rgb(var(--primary-5));
}
.rule-fields {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1.5fr) minmax(0, 2fr) auto;
  gap: 16px;
  align-items: end;
}
.rule-fields label {
  display: grid;
  gap: 6px;
  min-width: 0;
}
@container rule (max-width:760px) {
  .rule-fields {
    grid-template-columns: repeat(2, minmax(0, 1fr)) auto;
    gap: 12px;
  }
  .rule-fields button {
    grid-column: 3;
    grid-row: 1;
  }
  .rule-fields label:nth-child(n + 3) {
    grid-column: 1/-1;
  }
}
</style>
