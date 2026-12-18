<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed, nextTick, ref, toRaw, useId } from 'vue'
import { Button, Input, Select } from '@arco-design/web-vue'
import type { Projection } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import ExpressionEditor from './ExpressionEditor.vue'
import ConversionEditor from './ConversionEditor.vue'
import PredicateEditor from './PredicateEditor.vue'
import Modal from '../../../shared/src/Modal.vue'

const propertyGroup = useId()
const props = defineProps<{ projection: Projection; label: string }>()
const mappingKeys = new WeakMap<Projection, number>()
const newMappingNames = new WeakMap<Projection, string>()
const pendingNames = ref<Record<number, string>>({})
let nextMappingKey = 0
function mappingKey(projection: Projection) {
  projection = toRaw(projection)
  if (!mappingKeys.has(projection)) mappingKeys.set(projection, ++nextMappingKey)
  return mappingKeys.get(projection)!
}
const shape = computed(() =>
  props.projection.properties ? 'object' : props.projection.items ? 'array' : 'value',
)
const root = ref<HTMLElement>()
const shapeControl = ref<HTMLElement>()
const addButton = ref<InstanceType<typeof Button>>()
let removeTrigger: HTMLElement | null = null
const pending = ref<
  | { kind: 'shape'; next: string }
  | { kind: 'expression'; enabled: boolean }
  | { kind: 'remove'; name: string }
>()
function hasContent(projection: Projection): boolean {
  return (
    !!projection.from?.trim() ||
    !!projection.conversion ||
    !!projection.when ||
    !!projection.expression?.code.trim() ||
    !!Object.keys(projection.expression?.inputs ?? {}).length ||
    !!Object.keys(projection.properties ?? {}).length ||
    !!(projection.items && hasContent(projection.items))
  )
}
function hasInvalidInput(element?: Element | null) {
  return [...(element?.querySelectorAll('textarea:invalid') ?? [])].some((input) =>
    (input as HTMLTextAreaElement).value.trim(),
  )
}
function applyShape(next: string) {
  delete props.projection.expression
  delete props.projection.properties
  delete props.projection.items
  if (next === 'object') props.projection.properties = {}
  if (next === 'array') props.projection.items = {}
}
function changeShape(next: string) {
  if (next === shape.value) return
  const p = props.projection
  if (
    (p.expression && (p.expression.code.trim() || Object.keys(p.expression.inputs).length)) ||
    Object.keys(p.properties ?? {}).length ||
    (p.items && hasContent(p.items)) ||
    hasInvalidInput(root.value)
  ) {
    pending.value = { kind: 'shape', next }
  } else {
    applyShape(next)
    restoreFocus(() => shapeControl.value?.querySelector('input'))
  }
}
function changeExpression(event: Event) {
  const input = event.target as HTMLInputElement
  const enabled = input.checked
  input.checked = !!props.projection.expression
  if (
    props.projection.from?.trim() ||
    props.projection.conversion ||
    props.projection.expression?.code.trim() ||
    Object.keys(props.projection.expression?.inputs ?? {}).length ||
    hasInvalidInput(root.value)
  ) {
    pending.value = { kind: 'expression', enabled }
  } else applyExpression(enabled)
}
function applyExpression(enabled: boolean) {
  props.projection.expression = enabled ? { code: '', inputs: {} } : undefined
  delete props.projection.from
  delete props.projection.conversion
}
function remove(name: string, event: Event) {
  const child = props.projection.properties?.[name]
  if (
    child &&
    newMappingNames.get(toRaw(child)) === name &&
    !hasContent(child) &&
    !hasInvalidInput((event.currentTarget as HTMLElement).closest('details'))
  ) {
    delete props.projection.properties![name]
    restoreFocus(() => addButton.value?.$el)
    return
  }
  removeTrigger = event.currentTarget as HTMLElement
  pending.value = { kind: 'remove', name }
}
function restoreFocus(target: () => HTMLElement | null | undefined) {
  void nextTick(() =>
    requestAnimationFrame(() => {
      if (!pending.value && document.activeElement === document.body)
        target()?.focus({ preventScroll: true })
    }),
  )
}
function cancelChange() {
  const change = pending.value
  pending.value = undefined
  if (change?.kind === 'shape') restoreFocus(() => shapeControl.value?.querySelector('input'))
  else if (change?.kind === 'remove') restoreFocus(() => removeTrigger)
}
function confirmChange() {
  const change = pending.value
  pending.value = undefined
  if (change?.kind === 'shape') {
    applyShape(change.next)
    restoreFocus(() => shapeControl.value?.querySelector('input'))
  } else if (change?.kind === 'expression') applyExpression(change.enabled)
  else if (change?.kind === 'remove' && props.projection.properties) {
    delete props.projection.properties[change.name]
    restoreFocus(() => addButton.value?.$el)
  }
}

function add() {
  const fields = props.projection.properties ?? {}
  const name = newKey(fields, 'field')
  const child: Projection = { from: '' }
  newMappingNames.set(child, name)
  props.projection.properties = { ...fields, [name]: child }
  void nextTick(() => {
    const field = root.value?.querySelector<HTMLDetailsElement>(
      `[data-mapping-key="${mappingKey(child)}"]`,
    )
    if (!field) return
    field.open = true
    field.querySelector('input')?.focus()
  })
}

function change(name: string, value: string) {
  const fields = props.projection.properties
  const field = fields?.[name]
  if (!fields || !field) return
  delete pendingNames.value[mappingKey(field)]
  props.projection.properties = rename(fields, name, value)
}
</script>

<template>
  <fieldset
    ref="root"
    class="projection"
  >
    <legend>{{ label }}</legend>
    <div class="form-grid">
      <div
        ref="shapeControl"
        style="display: grid; gap: 6px; font-size: 13px"
      >
        <span>{{ t('projectionEditor.outputKind') }}</span
        ><Select
          :model-value="shape"
          @change="(value) => changeShape(String(value))"
          :aria-label="t('projectionEditor.fieldOutputKind', { field: label })"
          :options="[
            { label: t('projectionEditor.value'), value: 'value' },
            { label: t('projectionEditor.object'), value: 'object' },
            { label: t('projectionEditor.array'), value: 'array' },
          ]"
        />
      </div>
      <label v-if="!projection.expression"
        >{{ t('projectionEditor.upstreamSourcePath')
        }}<Input
          v-model.trim="projection.from"
          :input-attrs="{ 'aria-label': t('projectionEditor.fieldSourcePath', { field: label }) }"
          placeholder="$"
      /></label>
      <ConversionEditor
        v-if="shape === 'value' && !projection.expression"
        v-model="projection.conversion"
        :label="t('projectionEditor.responseConversion')"
      />
    </div>
    <label v-if="shape === 'value'"
      ><input
        type="checkbox"
        :checked="!!projection.expression"
        @change="changeExpression"
      />
      CEL</label
    >
    <ExpressionEditor
      v-if="projection.expression"
      v-model="projection.expression"
    />
    <PredicateEditor
      v-model="projection.when"
      :label="t('projectionEditor.conditionalField')"
    />
    <template v-if="shape === 'object' && projection.properties">
      <details
        v-for="(child, name) in projection.properties"
        :key="mappingKey(child)"
        :data-mapping-key="mappingKey(child)"
        :name="`projection-${propertyGroup}`"
        class="projection-property"
      >
        <summary>
          <code>{{ name }}</code>
          <span v-if="child.from">
            · <code>{{ child.from }}</code></span
          >
          <span v-else-if="child.expression"> · CEL</span>
          <span v-else-if="child.properties"> · {{ t('projectionEditor.object') }}</span>
          <span v-else-if="child.items"> · {{ t('projectionEditor.array') }}</span>
        </summary>
        <div class="named-row">
          <label
            >{{ t('projectionEditor.publicPropertyName')
            }}<Input
              :model-value="pendingNames[mappingKey(child)] ?? name"
              :input-attrs="{
                'aria-label': t('projectionEditor.responseMappingProperty'),
                required: true,
              }"
              placeholder="order_id"
              @update:model-value="(value) => (pendingNames[mappingKey(child)] = value)"
              @change="(value) => change(name, value)"
          /></label>
          <Button
            type="text"
            status="danger"
            @click="remove(String(name), $event)"
            >{{ t('projectionEditor.removeMapping') }}</Button
          >
        </div>
        <ProjectionEditor
          :projection="child"
          :label="name"
        />
      </details>
      <Button
        ref="addButton"
        size="small"
        @click="add"
        >{{ t('projectionEditor.addMappedProperty') }}</Button
      >
    </template>
    <ProjectionEditor
      v-if="shape === 'array' && projection.items"
      :projection="projection.items"
      :label="t('projectionEditor.arrayItemMapping')"
    />
  </fieldset>
  <Modal
    v-if="pending"
    :title="t('projectionEditor.discardTitle')"
    :submit="t('projectionEditor.discardConfirm')"
    :busy="false"
    @close="cancelChange"
    @submit="confirmChange"
  >
    <p>{{ t('projectionEditor.discardWarning') }}</p>
  </Modal>
</template>

<style scoped>
.projection-property {
  border-top: 1px solid var(--line);
  padding-block: 8px;
  overflow-wrap: anywhere;
}
.projection-property > summary {
  cursor: pointer;
}
.projection-property[open] > .named-row {
  margin-block: 12px;
}
.projection {
  display: grid;
  gap: 10px;
}
</style>
