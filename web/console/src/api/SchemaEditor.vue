<script setup lang="ts">
import { computed } from 'vue'
import { Button } from '@arco-design/web-vue'
import type { Schema, SchemaType } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import JSONValue from './JSONValue.vue'

const props = defineProps<{ schema: Schema; label: string; types?: SchemaType[]; canBeNull?: boolean; optionalPublicBody?: boolean; publicBody?: boolean }>()
const types: SchemaType[] = ['string', 'integer', 'number', 'boolean', 'object', 'array', 'null']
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

function setRequired(key: string, event: Event) {
  const names = (props.schema.required ?? []).filter((name) => name !== key)
  if ((event.target as HTMLInputElement).checked) {
    names.push(key)
    if (props.schema.properties?.[key]) delete props.schema.properties[key].default
  }
  props.schema.required = names
}

function setNumber(key: 'minimum' | 'maximum' | 'minLength' | 'maxLength' | 'minItems' | 'maxItems', event: Event) {
  const input = event.target as HTMLInputElement
  if (input.value) props.schema[key] = input.valueAsNumber
  else delete props.schema[key]
}
</script>

<template>
  <fieldset class="schema-node">
    <legend>{{ label }}</legend>
    <div class="form-grid">
      <label>Type
        <select v-model="type" :aria-label="label + ' type'">
          <option v-for="kind in props.types ?? types" :key="kind" :value="kind">{{ kind }}</option>
        </select>
      </label>
      <label v-if="type !== 'null' && canBeNull !== false" class="api-checkbox"><input v-model="nullable" type="checkbox" /> Allows null</label>
      <label class="full">Description<input v-model.trim="schema.description" /></label>
      <template v-if="type === 'string'">
        <label>Min length<input type="number" min="0" :value="schema.minLength" @input="setNumber('minLength', $event)" /></label>
        <label>Max length<input type="number" min="0" :value="schema.maxLength" @input="setNumber('maxLength', $event)" /></label>
        <label>Format<input v-model.trim="schema.format" placeholder="date-time" /></label>
      </template>
      <template v-if="type === 'number' || type === 'integer'">
        <label>Minimum<input type="number" step="any" :value="schema.minimum" @input="setNumber('minimum', $event)" /></label>
        <label>Maximum<input type="number" step="any" :value="schema.maximum" @input="setNumber('maximum', $event)" /></label>
      </template>
      <template v-if="type === 'array'">
        <label>Minimum items<input type="number" min="0" :value="schema.minItems" @input="setNumber('minItems', $event)" /></label>
        <label>Maximum items<input type="number" min="0" :value="schema.maxItems" @input="setNumber('maxItems', $event)" /></label>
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
      <section v-for="(child, key) in schema.properties" :key="key">
        <div class="named-row">
          <label>Property name<input :value="key" aria-label="Schema property name" required @change="changeProperty(key, $event)" /></label>
          <label class="api-checkbox"><input type="checkbox" :checked="schema.required?.includes(key)" @change="setRequired(key, $event)" /> Required</label>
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
