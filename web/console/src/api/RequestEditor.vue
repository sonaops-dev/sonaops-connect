<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { Button, Checkbox, Input, Select, Table } from '@arco-design/web-vue'
import { computed, useId, nextTick, ref, toRaw } from 'vue'
import type { Parameter, RequestSpec, SchemaType } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import JSONValue from './JSONValue.vue'
import SchemaEditor from './SchemaEditor.vue'
import RawBodyEditor from './RawBodyEditor.vue'
import Modal from '../../../shared/src/Modal.vue'
import TableScrollRegion from '../../../shared/src/TableScrollRegion.vue'

const parameterGroup = useId()
const props = defineProps<{
  spec: RequestSpec
  title: string
  bodyAllowed: boolean
  publicInput?: boolean
}>()
const emit = defineEmits<{ format: [value: RequestSpec['format'], fromToggle?: boolean] }>()
const scalars: SchemaType[] = ['string', 'integer', 'number', 'boolean']
const queryTypes: SchemaType[] = [...scalars, 'array']
const sections = [
  {
    key: 'path',
    legend: 'requestEditor.pathLegend',
    name: 'requestEditor.pathName',
    schema: 'requestEditor.pathSchema',
    add: 'requestEditor.addPath',
  },
  {
    key: 'query',
    legend: 'requestEditor.queryLegend',
    name: 'requestEditor.queryName',
    schema: 'requestEditor.querySchema',
    add: 'requestEditor.addQuery',
  },
  {
    key: 'headers',
    legend: 'requestEditor.headerLegend',
    name: 'requestEditor.headerName',
    schema: 'requestEditor.headerSchema',
    add: 'requestEditor.addHeader',
  },
] as const
type Location = (typeof sections)[number]['key']
const parameterColumns = computed(() => [
  { title: t('common.name'), slotName: 'name', width: 180 },
  { title: t('common.required'), slotName: 'required', width: 110 },
  { title: t('requestEditor.schemaAndDefault'), slotName: 'schema', width: 420 },
  { title: t('common.actions'), slotName: 'actions', width: 120 },
])
const parameterKeys = new WeakMap<Parameter, number>()
const newParameters = new WeakMap<Parameter, { name: string; initial: string }>()
const root = ref<HTMLElement>()
const pending = ref<
  { kind: 'remove' | 'require'; location: Location; name: string } | { kind: 'requireBody' }
>()
const bodyContainer = ref<HTMLElement>()
let addAfterRemoval: HTMLElement | null = null
let nextParameterKey = 0
const draftNames = ref<Record<number, string>>({})
const bodyToggleKey = ref(0)
function parameterKey(parameter: Parameter) {
  if (!parameterKeys.has(parameter)) parameterKeys.set(parameter, ++nextParameterKey)
  return parameterKeys.get(parameter)!
}

function params(location: Location): Record<string, Parameter> {
  return props.spec[location] ?? {}
}

function parameterRows(location: Location) {
  return Object.entries(params(location)).map(([name, parameter]) => ({
    id: parameterKey(parameter),
    name,
    parameter,
  }))
}

function add(location: Location) {
  const values = params(location)
  const name = newKey(values, location === 'headers' ? 'X-Api-Param-Name-' : 'parameter')
  const parameter: Parameter = { schema: { type: 'string' }, required: location === 'path' }
  newParameters.set(parameter, { name, initial: JSON.stringify(parameter) })
  props.spec[location] = {
    ...values,
    [name]: parameter,
  }
}

function invalidParameter(id: number) {
  return !!root.value?.querySelector(`[data-parameter-key="${id}"] textarea:invalid`)
}

function removeParameter(
  location: Location,
  name: string,
  parameter: Parameter,
  id: number,
  event: Event,
) {
  addAfterRemoval =
    (event.currentTarget as HTMLElement).closest('fieldset')?.querySelector(':scope > button') ??
    null
  const initial = newParameters.get(toRaw(parameter))
  if (
    initial &&
    initial.name === name &&
    initial.initial === JSON.stringify(parameter) &&
    !invalidParameter(id)
  ) {
    delete props.spec[location]?.[name]
    focusAddAfterRemoval()
    return
  }
  pending.value = { kind: 'remove', location, name }
}
function focusAddAfterRemoval() {
  void nextTick(() =>
    requestAnimationFrame(() => {
      if (document.activeElement === document.body) addAfterRemoval?.focus({ preventScroll: true })
    }),
  )
}

function requireParameter(
  location: Location,
  name: string,
  parameter: Parameter,
  id: number,
  required: boolean,
) {
  if (required && (parameter.default !== undefined || invalidParameter(id))) {
    pending.value = { kind: 'require', location, name }
    return
  }
  parameter.required = required
}

function confirmChange() {
  const change = pending.value
  pending.value = undefined
  if (!change) return
  if (change.kind === 'requireBody') {
    props.spec.body_required = true
    if (props.spec.body) delete props.spec.body.default
    return
  }
  const parameter = props.spec[change.location]?.[change.name]
  if (!parameter) return
  if (change.kind === 'remove') {
    delete props.spec[change.location]?.[change.name]
    focusAddAfterRemoval()
  } else {
    parameter.required = true
    delete parameter.default
  }
}
function requireBody(required: boolean) {
  const defaultInput = [...(bodyContainer.value?.querySelectorAll('textarea:invalid') ?? [])].find(
    (element) => element.getAttribute('aria-label') === t('requestEditor.defaultValueJson'),
  )
  if (required && (props.spec.body?.default !== undefined || defaultInput)) {
    pending.value = { kind: 'requireBody' }
    return
  }
  props.spec.body_required = required
}

function change(location: Location, name: string, id: number, event: Event, final = false) {
  const input = event.target as HTMLInputElement
  draftNames.value[id] = input.value
  const values = params(location)
  const renamed = rename(values, name, input.value)
  props.spec[location] = renamed
  if (final) {
    const committed = renamed === values ? name : input.value.trim()
    draftNames.value[id] = committed
    input.value = committed
  }
}

function chooseFormat(format: RequestSpec['format']) {
  emit('format', format)
}
function toggleBody(checked: boolean) {
  bodyToggleKey.value++
  emit('format', checked ? 'json' : 'none', true)
}
</script>

<template>
  <div
    ref="root"
    class="request-editor"
  >
    <fieldset
      v-for="{ key, legend, name, schema, add: addParameter } in sections"
      :key="key"
    >
      <legend>{{ t(legend) }} ({{ parameterRows(key).length }})</legend>
      <p
        v-if="key === 'path' && parameterRows(key).length"
        class="muted"
      >
        {{ t('requestEditor.declareEachPlaceholderInTheUrlTemplate') }}
      </p>
      <TableScrollRegion
        v-if="parameterRows(key).length"
        :name="`${title} · ${t(legend)}`"
      >
        <Table
          class="parameter-table"
          :data="parameterRows(key)"
          :columns="parameterColumns"
          row-key="id"
          :pagination="false"
          :bordered="false"
          :scroll="{ x: 830 }"
        >
          <template #name="{ record }"
            ><Input
              :model-value="draftNames[record.id] ?? record.name"
              :placeholder="t('requestEditor.parameterNameExample')"
              :input-attrs="{ 'aria-label': t(name, { title }), required: true }"
              @input="(_, event) => change(key, record.name, record.id, event)"
              @change="(_, event) => change(key, record.name, record.id, event, true)"
          /></template>
          <template #required="{ record }"
            ><Checkbox
              :model-value="record.parameter.required"
              :disabled="key === 'path'"
              :aria-label="
                t('requestEditor.requiredFor', { title, location: t(legend), name: record.name })
              "
              @change="
                (value) => requireParameter(key, record.name, record.parameter, record.id, !!value)
              "
              >{{ t('common.required') }}</Checkbox
            ></template
          >
          <template #schema="{ record }">
            <details
              class="parameter-schema"
              :data-parameter-key="record.id"
              :name="`request-fields-${parameterGroup}`"
            >
              <summary>
                <code>{{
                  record.parameter.schema.reference?.key || record.parameter.schema.type
                }}</code>
                · {{ t('requestEditor.editConstraints') }}
              </summary>
              <JSONValue
                v-if="publicInput && !record.parameter.required"
                v-model="record.parameter.default"
                :label="t('requestEditor.defaultValueJson')"
              />
              <SchemaEditor
                :schema="record.parameter.schema"
                :label="t(schema)"
                :types="key === 'query' ? queryTypes : scalars"
                :can-be-null="false"
              />
            </details>
          </template>
          <template #actions="{ record }"
            ><Button
              type="text"
              status="danger"
              :aria-label="
                t('requestEditor.removeParameterFor', {
                  title,
                  location: t(legend),
                  name: record.name,
                })
              "
              @click="removeParameter(key, record.name, record.parameter, record.id, $event)"
              >{{ t('requestEditor.removeParameter') }}</Button
            ></template
          >
        </Table>
      </TableScrollRegion>
      <Button
        size="small"
        @click="add(key)"
        >{{ t(addParameter) }}</Button
      >
    </fieldset>
    <fieldset ref="bodyContainer">
      <legend>{{ t('requestEditor.jsonBody') }}</legend>
      <label
        >{{ t('raw.format')
        }}<Select
          :model-value="spec.format"
          :aria-label="title + ' ' + t('raw.format')"
          :placeholder="t('raw.format')"
          :options="[
            { value: 'none', label: t('raw.none') },
            { value: 'json', label: t('raw.contract') },
            { value: 'raw', label: t('raw.pass') },
          ]"
          @change="chooseFormat($event as RequestSpec['format'])"
      /></label>
      <RawBodyEditor
        v-if="spec.format === 'raw' && spec.raw"
        :spec="spec.raw"
      />
      <Checkbox
        v-if="spec.format !== 'raw'"
        :key="bodyToggleKey"
        :model-value="!!spec.body"
        :disabled="!bodyAllowed && !spec.body"
        :aria-label="t('requestEditor.defineBody', { title: title.toLowerCase() })"
        @change="(value) => toggleBody(!!value)"
        >{{ t('requestEditor.defineBodySchema') }}</Checkbox
      >
      <p
        v-if="!bodyAllowed"
        class="muted"
      >
        {{ t('requestEditor.selectAMethodThatAcceptsARequestBody') }}
      </p>
      <template v-if="spec.body">
        <Checkbox
          :model-value="!!spec.body_required"
          @change="(value) => requireBody(!!value)"
          >{{ t('requestEditor.requireBody') }}</Checkbox
        >
        <SchemaEditor
          :schema="spec.body"
          :label="t('requestEditor.bodySchema')"
          :public-body="publicInput"
          :optional-public-body="publicInput && !spec.body_required"
        />
      </template>
    </fieldset>
  </div>
  <Modal
    v-if="pending"
    :title="t('requestEditor.discardTitle')"
    :submit="t('requestEditor.discardConfirm')"
    :busy="false"
    @close="pending = undefined"
    @submit="confirmChange"
  >
    <p v-if="pending.kind === 'requireBody'">{{ t('requestEditor.requireBodyWarning') }}</p>
    <p v-else>
      {{
        t(
          pending.kind === 'remove'
            ? 'requestEditor.removeWarning'
            : 'requestEditor.requireWarning',
          { name: pending.name },
        )
      }}
    </p>
  </Modal>
</template>

<style scoped>
.request-editor {
  display: grid;
  gap: 12px;
}
.request-editor > fieldset {
  border: 0;
  margin: 0;
  padding: 0;
  min-width: 0;
}
.request-editor > fieldset > legend {
  float: left;
  line-height: 32px;
  padding: 0;
  font-size: 14px;
}
.request-editor > fieldset > :not(legend, button) {
  clear: both;
}
.request-editor > fieldset > button {
  float: right;
}
.request-editor > fieldset:last-child > label:first-of-type {
  max-width: 360px;
  margin-block: 12px 16px;
}
.request-editor > fieldset:last-child > .arco-checkbox {
  margin: 0 16px 16px 0;
}
.parameter-schema summary {
  cursor: pointer;
}
.parameter-schema[open] > summary {
  margin-bottom: 10px;
}
.parameter-table {
  margin-block: 10px;
}
.parameter-table :deep(td) {
  vertical-align: top;
}
.parameter-table :deep(input:not([type='checkbox'])) {
  width: 100%;
}
.parameter-table :deep(.arco-checkbox:has(input:focus-visible)) {
  outline: 2px solid var(--request-parameter-focus, #006a70);
  outline-offset: 2px;
  border-radius: 4px;
}
:global(body[arco-theme='dark']) {
  --request-parameter-focus: #9de0d8;
}
</style>
