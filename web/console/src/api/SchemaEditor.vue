<script setup lang="ts">
import { computed } from 'vue'
import { Button, Checkbox, Input, InputNumber, Select } from '@arco-design/web-vue'
import type { Schema, SchemaType } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import JSONValue from './JSONValue.vue'

const props = defineProps<{ schema: Schema; label: string; types?: SchemaType[]; canBeNull?: boolean; optionalPublicBody?: boolean; publicBody?: boolean }>()
const types: SchemaType[] = ['string', 'integer', 'number', 'boolean', 'object', 'array', 'null']
const propertyKeys = new WeakMap<Schema, number>()
let nextPropertyKey = 0
function propertyKey(schema: Schema) {
  if (!propertyKeys.has(schema)) propertyKeys.set(schema, ++nextPropertyKey)
  return propertyKeys.get(schema)!
}
const type = computed({
  get: () => Array.isArray(props.schema.type) ? props.schema.type[0] : props.schema.type,
  set: (value: SchemaType) => {
    const schema = props.schema
    schema.type = value
    for (const key of ['properties', 'required', 'items', 'format', 'minLength', 'maxLength', 'minimum', 'maximum', 'minItems', 'maxItems', 'enum', 'default', 'additionalProperties'] as const) {
      delete schema[key]
    }
    if (value === 'object') schema.properties = {}
    if (value === 'array') schema.items = { type: 'string' }
  },
})
const nullable = computed({
  get: () => Array.isArray(props.schema.type),
  set: (value: boolean) => { props.schema.type = value ? [type.value, 'null'] : type.value },
})

function addProperty() {
  const properties = props.schema.properties ?? {}
  props.schema.properties = { ...properties, [newKey(properties, 'field')]: { type: 'string' } }
}

function changeProperty(key: string, event: Event) {
  const input = event.target as HTMLInputElement
  const properties = props.schema.properties
  if (!properties) return
  const newName = input.value.trim()
  const updated = rename(properties, key, newName)
  if (properties === updated) {
    input.value = key
    return
  }
  props.schema.properties = updated
  props.schema.required = props.schema.required?.map((name) => name === key ? newName : name)
}

function removeProperty(key: string) {
  delete props.schema.properties?.[key]
  props.schema.required = props.schema.required?.filter((name) => name !== key)
}

function setRequired(key: string, checked: boolean) {
  const names = (props.schema.required ?? []).filter((name) => name !== key)
  if (checked) {
    names.push(key)
    if (props.schema.properties?.[key]) delete props.schema.properties[key].default
  }
  props.schema.required = names
}

function setNumber(key: 'minimum' | 'maximum' | 'minLength' | 'maxLength' | 'minItems' | 'maxItems', value: number | undefined) {
  if (value !== undefined && Number.isFinite(value)) props.schema[key] = value
  else delete props.schema[key]
}
</script>

<template>
  <fieldset class="schema-node">
    <legend>{{ label }}</legend>
    <div class="form-grid">
      <div style="display: grid; gap: 6px; font-size: 13px"><span>Type</span><Select v-model="type" :aria-label="label + ' type'" :options="props.types ?? types" /></div>
      <Checkbox v-if="type !== 'null' && canBeNull !== false" v-model="nullable">Allows null</Checkbox>
      <label class="full">Description<Input v-model.trim="schema.description" :input-attrs="{ 'aria-label': 'Description' }" /></label>
      <template v-if="type === 'string'">
        <label>Min length<InputNumber :model-value="schema.minLength" :min="0" :precision="0" :input-attrs="{ 'aria-label': 'Min length' }" @change="value => setNumber('minLength', value)" /></label>
        <label>Max length<InputNumber :model-value="schema.maxLength" :min="0" :precision="0" :input-attrs="{ 'aria-label': 'Max length' }" @change="value => setNumber('maxLength', value)" /></label>
        <label>Format<Input v-model.trim="schema.format" :input-attrs="{ 'aria-label': 'Format' }" placeholder="date-time" /></label>
      </template>
      <template v-if="type === 'number' || type === 'integer'">
        <label>Minimum<InputNumber :model-value="schema.minimum" :input-attrs="{ 'aria-label': 'Minimum' }" @change="value => setNumber('minimum', value)" /></label>
        <label>Maximum<InputNumber :model-value="schema.maximum" :input-attrs="{ 'aria-label': 'Maximum' }" @change="value => setNumber('maximum', value)" /></label>
      </template>
      <template v-if="type === 'array'">
        <label>Minimum items<InputNumber :model-value="schema.minItems" :min="0" :precision="0" :input-attrs="{ 'aria-label': 'Minimum items' }" @change="value => setNumber('minItems', value)" /></label>
        <label>Maximum items<InputNumber :model-value="schema.maxItems" :min="0" :precision="0" :input-attrs="{ 'aria-label': 'Maximum items' }" @change="value => setNumber('maxItems', value)" /></label>
      </template>
      <JSONValue
        v-if="type !== 'object' && type !== 'array'"
        :model-value="schema.enum"
        label="Allowed values (JSON array)"
        @update:model-value="schema.enum = $event as unknown[] | undefined"
      />
      <JSONValue v-if="optionalPublicBody" v-model="schema.default" label="Default value (JSON)" />
    </div>
    <div v-if="type === 'object'" class="schema-children">
      <section v-for="(child, key) in schema.properties" :key="propertyKey(child)">
        <div class="named-row">
          <label>Property name<input :value="key" aria-label="Schema property name" required @change="changeProperty(key, $event)" /></label>
          <Checkbox :model-value="schema.required?.includes(key)" @change="value => setRequired(key, !!value)">Required</Checkbox>
          <Button type="text" status="danger" @click="removeProperty(key)">Remove property</Button>
        </div>
        <SchemaEditor :schema="child" :label="key" :public-body="publicBody" :optional-public-body="publicBody && !schema.required?.includes(key)" />
      </section>
      <Button size="small" @click="addProperty">Add property</Button>
    </div>
    <SchemaEditor v-if="type === 'array' && schema.items" :schema="schema.items" label="Array item" :public-body="publicBody"
      :types="props.types?.filter((type) => type !== 'array')" :can-be-null="canBeNull" />
  </fieldset>
</template>

<style scoped>
.schema-node, .schema-children {
  display: grid;
  gap: 10px;
}
.schema-children > section {
  display: grid;
  gap: 6px;
}
</style>
