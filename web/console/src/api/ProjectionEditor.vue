<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed } from 'vue'
import { Button, Input, Select } from '@arco-design/web-vue'
import type { Projection } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import ExpressionEditor from './ExpressionEditor.vue'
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
    delete props.projection.expression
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
      <div style="display: grid; gap: 6px; font-size: 13px"><span>{{ t('projectionEditor.outputKind') }}</span><Select v-model="shape" :aria-label="t('projectionEditor.fieldOutputKind', { field: label })" :options="[{label: t('projectionEditor.value'), value: 'value'}, {label: t('projectionEditor.object'), value: 'object'}, {label: t('projectionEditor.array'), value: 'array'}]" /></div>
      <label v-if="!projection.expression">{{ t('projectionEditor.upstreamSourcePath') }}<Input v-model.trim="projection.from" :input-attrs="{ 'aria-label': t('projectionEditor.fieldSourcePath', { field: label }) }" placeholder="$" /></label>
      <ConversionEditor v-if="shape === 'value' && !projection.expression" v-model="projection.conversion" :label="t('projectionEditor.responseConversion')" />
    </div>
    <label v-if="shape === 'value'"><input type="checkbox" :checked="!!projection.expression" @change="projection.expression = ($event.target as HTMLInputElement).checked ? {code:'',inputs:{}} : undefined; delete projection.from; delete projection.conversion" /> CEL</label>
    <ExpressionEditor v-if="projection.expression" v-model="projection.expression" />
    <PredicateEditor v-model="projection.when" :label="t('projectionEditor.conditionalField')" />
    <template v-if="shape === 'object' && projection.properties">
      <section v-for="(child, name) in projection.properties" :key="mappingKey(child)" class="projection">
        <div class="named-row">
          <label>{{ t('projectionEditor.publicPropertyName') }}<input :value="name" :aria-label="t('projectionEditor.responseMappingProperty')" placeholder="order_id" required @change="change(name, $event)" /></label>
          <Button type="text" status="danger" @click="delete projection.properties?.[name]">{{ t('projectionEditor.removeMapping') }}</Button>
        </div>
        <ProjectionEditor :projection="child" :label="name" />
      </section>
      <Button size="small" @click="add">{{ t('projectionEditor.addMappedProperty') }}</Button>
    </template>
    <ProjectionEditor v-if="shape === 'array' && projection.items" :projection="projection.items" :label="t('projectionEditor.arrayItemMapping')" />
  </fieldset>
</template>

<style scoped>
.projection {
  display: grid;
  gap: 10px;
}
</style>
