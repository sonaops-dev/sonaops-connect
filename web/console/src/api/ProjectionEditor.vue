<script setup lang="ts">
import { computed } from 'vue'
import { Button, Input, Select } from '@arco-design/web-vue'
import type { Projection } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import ConversionEditor from './ConversionEditor.vue'
import PredicateEditor from './PredicateEditor.vue'

const props = defineProps<{ projection: Projection; label: string }>()
const mappingKeys = new WeakMap<Projection, number>()
let nextMappingKey = 0
function mappingKey(projection: Projection) {
  if (!mappingKeys.has(projection)) mappingKeys.set(projection, ++nextMappingKey)
  return mappingKeys.get(projection)!
}
const shape = computed({
  get: () => props.projection.properties ? 'object' : props.projection.items ? 'array' : 'value',
  set: (next: string) => {
    delete props.projection.properties
    delete props.projection.items
    if (next === 'object') props.projection.properties = {}
    if (next === 'array') props.projection.items = {}
  },
})

function add() {
  const fields = props.projection.properties ?? {}
  props.projection.properties = { ...fields, [newKey(fields, 'field')]: { from: '' } }
}

function change(name: string, event: Event) {
  const input = event.target as HTMLInputElement
  const fields = props.projection.properties
  if (!fields) return
  props.projection.properties = rename(fields, name, input.value)
  if (fields === props.projection.properties) input.value = name
}
</script>

<template>
  <fieldset class="projection">
    <legend>{{ label }}</legend>
    <div class="form-grid">
      <div style="display: grid; gap: 6px; font-size: 13px"><span>Output kind</span><Select v-model="shape" :aria-label="label + ' output kind'" :options="[{label: 'Value', value: 'value'}, {label: 'Object', value: 'object'}, {label: 'Array', value: 'array'}]" /></div>
      <label>Upstream source path<Input v-model.trim="projection.from" :input-attrs="{ 'aria-label': label + ' source path' }" placeholder="$" /></label>
      <ConversionEditor v-if="shape === 'value'" v-model="projection.conversion" label="Response conversion" />
    </div>
    <PredicateEditor v-model="projection.when" label="Conditional field" />
    <template v-if="shape === 'object' && projection.properties">
      <section v-for="(child, name) in projection.properties" :key="mappingKey(child)" class="projection">
        <div class="named-row">
          <label>Public property name<input :value="name" aria-label="Response mapping property" required @change="change(name, $event)" /></label>
          <Button type="text" status="danger" @click="delete projection.properties?.[name]">Remove mapping</Button>
        </div>
        <ProjectionEditor :projection="child" :label="name" />
      </section>
      <Button size="small" @click="add">Add mapped property</Button>
    </template>
    <ProjectionEditor v-if="shape === 'array' && projection.items" :projection="projection.items" label="Array item mapping" />
  </fieldset>
</template>

<style scoped>
.projection {
  display: grid;
  gap: 10px;
}
</style>
