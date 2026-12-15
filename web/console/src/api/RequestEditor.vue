<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import type { Parameter, RequestSpec, SchemaType } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import JSONValue from './JSONValue.vue'
import SchemaEditor from './SchemaEditor.vue'

const props = defineProps<{ spec: RequestSpec; title: string; bodyAllowed: boolean; publicInput?: boolean }>()
const scalars: SchemaType[] = ['string', 'integer', 'number', 'boolean']
const queryTypes: SchemaType[] = [...scalars, 'array']
const sections = [
  { key: 'path', label: 'Path' },
  { key: 'query', label: 'Query' },
  { key: 'headers', label: 'Header' },
] as const
type Location = (typeof sections)[number]['key']

function params(location: Location): Record<string, Parameter> {
  return props.spec[location] ?? {}
}

function add(location: Location) {
  const values = params(location)
  const name = newKey(values, location === 'headers' ? 'X-Api-Param-Name-' : 'parameter')
  props.spec[location] = { ...values, [name]: { schema: { type: 'string' }, required: location === 'path' } }
}

function change(location: Location, name: string, event: Event) {
  const input = event.target as HTMLInputElement
  const values = params(location)
  props.spec[location] = rename(values, name, input.value)
  if (values === props.spec[location]) input.value = name
}

function toggleBody(event: Event) {
  if ((event.target as HTMLInputElement).checked) {
    props.spec.body = { type: 'object', properties: {} }
    props.spec.body_required = true
  } else {
    delete props.spec.body
    delete props.spec.body_required
  }
}
</script>

<template>
  <div class="request-editor">
    <fieldset v-for="{ key, label } in sections" :key="key">
      <legend>{{ label }} parameters</legend>
      <p v-if="key === 'path'" class="muted">Declare each placeholder in the URL template.</p>
      <div v-for="(param, name) in spec[key]" :key="name" class="parameter">
        <div class="named-row">
          <label>Name<input :value="name" :aria-label="title + ' ' + label + ' name'" required @change="change(key, name, $event)" /></label>
          <label class="api-checkbox"><input v-model="param.required" type="checkbox" :disabled="key === 'path'" @change="param.required && delete param.default" /> Required</label>
          <Button type="text" status="danger" @click="delete spec[key]?.[name]">Remove parameter</Button>
        </div>
        <JSONValue v-if="publicInput && !param.required" v-model="param.default" label="Default value (JSON)" />
        <SchemaEditor :schema="param.schema" :label="label + ' schema'" :types="key === 'query' ? queryTypes : scalars" :can-be-null="false" />
      </div>
      <Button size="small" @click="add(key)">Add {{ label.toLowerCase() }} parameter</Button>
    </fieldset>
    <fieldset>
      <legend>JSON body</legend>
      <label class="api-checkbox">
        <input type="checkbox" :checked="!!spec.body" :disabled="!bodyAllowed && !spec.body" :aria-label="'Define ' + title.toLowerCase() + ' body'" @change="toggleBody" />
        Define body schema
      </label>
      <p v-if="!bodyAllowed" class="muted">Select a method that accepts a request body.</p>
      <template v-if="spec.body">
        <label class="api-checkbox"><input v-model="spec.body_required" type="checkbox" @change="spec.body_required && spec.body && delete spec.body.default" /> Require body</label>
        <SchemaEditor :schema="spec.body" label="Body schema" :public-body="publicInput" :optional-public-body="publicInput && !spec.body_required" />
      </template>
    </fieldset>
  </div>
</template>

<style scoped>
.request-editor {
  display: grid;
  gap: 12px;
}
.parameter {
  display: grid;
  gap: 8px;
  margin-block: 10px;
}
</style>
