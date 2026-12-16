<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { Button, Checkbox, Table } from '@arco-design/web-vue'
import { computed, ref } from 'vue'
import type { Parameter, RequestSpec, SchemaType } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import JSONValue from './JSONValue.vue'
import SchemaEditor from './SchemaEditor.vue'
import RawBodyEditor from './RawBodyEditor.vue'

const props = defineProps<{
  spec: RequestSpec
  title: string
  bodyAllowed: boolean
  publicInput?: boolean
}>()
const emit = defineEmits<{ format: [value: RequestSpec['format']] }>()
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
let nextParameterKey = 0
const draftNames = ref<Record<number, string>>({})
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
  props.spec[location] = {
    ...values,
    [name]: { schema: { type: 'string' }, required: location === 'path' },
  }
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

function chooseFormat(event: Event) {
  const format = (event.target as HTMLSelectElement).value as RequestSpec['format']
  props.spec.format = format
  delete props.spec.raw
  if (format === 'raw') {
    delete props.spec.body
    props.spec.raw = { media_types: ['application/octet-stream'], max_bytes: 16777216 }
    props.spec.body_required = true
  } else if (format === 'json') {
    props.spec.body ||= { type: 'object', properties: {} }
  } else {
    delete props.spec.body
    delete props.spec.body_required
  }
  emit('format', format)
}
function toggleBody(checked: boolean) {
  if (checked) {
    props.spec.format = 'json'
    props.spec.body = { type: 'object', properties: {} }
    props.spec.body_required = true
  } else {
    props.spec.format = 'none'
    delete props.spec.body
    delete props.spec.body_required
  }
}
</script>

<template>
  <div class="request-editor">
    <fieldset
      v-for="{ key, legend, name, schema, add: addParameter } in sections"
      :key="key"
    >
      <legend>{{ t(legend) }}</legend>
      <p
        v-if="key === 'path'"
        class="muted"
      >
        {{ t('requestEditor.declareEachPlaceholderInTheUrlTemplate') }}
      </p>
      <Table
        v-if="parameterRows(key).length"
        class="parameter-table"
        :data="parameterRows(key)"
        :columns="parameterColumns"
        row-key="id"
        :pagination="false"
        :bordered="false"
        :scroll="{ x: 830 }"
      >
        <template #name="{ record }"
          ><input
            :value="draftNames[record.id] ?? record.name"
            :placeholder="t('requestEditor.parameterNameExample')"
            :aria-label="t(name, { title })"
            required
            @input="change(key, record.name, record.id, $event)"
            @change="change(key, record.name, record.id, $event, true)"
        /></template>
        <template #required="{ record }"
          ><Checkbox
            v-model="record.parameter.required"
            :disabled="key === 'path'"
            @change="record.parameter.required && delete record.parameter.default"
            >{{ t('common.required') }}</Checkbox
          ></template
        >
        <template #schema="{ record }">
          <div class="parameter-schema">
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
          </div>
        </template>
        <template #actions="{ record }"
          ><Button
            type="text"
            status="danger"
            @click="delete spec[key]?.[record.name]"
            >{{ t('requestEditor.removeParameter') }}</Button
          ></template
        >
      </Table>
      <Button
        size="small"
        @click="add(key)"
        >{{ t(addParameter) }}</Button
      >
    </fieldset>
    <fieldset>
      <legend>{{ t('requestEditor.jsonBody') }}</legend>
      <label
        >{{ t('raw.format')
        }}<select
          :value="spec.format"
          :aria-label="title + ' ' + t('raw.format')"
          @change="chooseFormat"
        >
          <option value="none">{{ t('raw.none') }}</option>
          <option value="json">{{ t('raw.contract') }}</option>
          <option value="raw">{{ t('raw.pass') }}</option>
        </select></label
      >
      <RawBodyEditor
        v-if="spec.format === 'raw' && spec.raw"
        :spec="spec.raw"
      />
      <Checkbox
        v-if="spec.format !== 'raw'"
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
          v-model="spec.body_required"
          @change="spec.body_required && spec.body && delete spec.body.default"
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
</template>

<style scoped>
.request-editor {
  display: grid;
  gap: 12px;
}
.parameter-schema {
  display: grid;
  gap: 8px;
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
</style>
