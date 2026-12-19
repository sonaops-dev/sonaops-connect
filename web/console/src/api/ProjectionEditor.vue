<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed, nextTick, ref, toRaw } from 'vue'
import { Button, Checkbox, Input, Select } from '@arco-design/web-vue'
import type { Projection, Schema } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import MappingFlow from './MappingFlow.vue'
import ExpressionEditor from './ExpressionEditor.vue'
import ConversionEditor from './ConversionEditor.vue'
import PredicateEditor from './PredicateEditor.vue'
import Modal from '../../../shared/src/Modal.vue'

const props = defineProps<{
  projection: Projection
  schema?: Schema
  label: string
  message?: boolean
}>()
const mappingKeys = new WeakMap<Projection, number>()
const newMappingNames = new WeakMap<Projection, string>()
const pendingNames = ref<Record<number, string>>({})
let nextMappingKey = 0
function mappingKey(projection: Projection) {
  projection = toRaw(projection)
  if (!mappingKeys.has(projection)) mappingKeys.set(projection, ++nextMappingKey)
  return mappingKeys.get(projection)!
}

const root = ref<HTMLElement>()
const active = ref<number>()
const pending = ref<() => void>()
type Row = {
  key: number
  name: string
  path: string
  node: Projection
  parent?: Projection
  depth: number
  shape: string
  schema?: Schema
}
const rows = computed(() => {
  const list: Row[] = []
  function walk(
    node: Projection,
    name: string,
    depth: number,
    schema?: Schema,
    parent?: Projection,
    path = name,
  ) {
    const shape = node.properties ? 'object' : node.items ? 'array' : 'value'
    list.push({ key: mappingKey(node), node, name, path, depth, shape, schema, parent })
    for (const [field, child] of Object.entries(node.properties ?? {}))
      walk(child, field, depth + 1, schema?.properties?.[field], node, path + '.' + field)
    if (node.items)
      walk(
        node.items,
        t('projectionEditor.arrayItemMapping'),
        depth + 1,
        schema?.items,
        undefined,
        path + '[]',
      )
  }
  walk(props.projection, props.label, 0, props.schema)
  return list
})
const selected = computed(() => rows.value.find((row) => row.key === active.value) ?? rows.value[0])
function select(key: number) {
  active.value = key
  void nextTick(() =>
    root.value
      ?.querySelector<HTMLInputElement>(`[data-mapping-key="${key}"] input`)
      ?.focus({ preventScroll: true }),
  )
}
function changeShape(row: Row, next: string) {
  if (next === row.shape) return
  const p = row.node
  const apply = () => {
    delete p.properties
    delete p.items
    delete p.expression
    delete p.conversion
    if (next === 'object') p.properties = {}
    if (next === 'array') p.items = {}
  }
  if (p.items || Object.keys(p.properties ?? {}).length || p.expression || p.conversion)
    pending.value = apply
  else apply()
}
function changeExpression(row: Row, enabled: boolean) {
  const p = row.node
  const apply = () => {
    p.expression = enabled ? { code: '', inputs: {} } : undefined
    delete p.from
    delete p.conversion
  }
  if (p.expression || p.from || p.conversion) pending.value = apply
  else apply()
}
function add(row: Row) {
  const fields = row.node.properties ?? {}
  const name = newKey(fields, 'field')
  const child: Projection = { from: '' }
  newMappingNames.set(child, name)
  row.node.properties = { ...fields, [name]: child }
  select(mappingKey(child))
}
function remove(row: Row) {
  const parent = row.parent
  if (!parent) return
  const apply = () => {
    delete parent.properties![row.name]
    delete pendingNames.value[row.key]
    select(mappingKey(parent))
  }
  const p = row.node
  if (
    newMappingNames.get(toRaw(p)) === row.name &&
    !p.from &&
    !p.conversion &&
    !p.when &&
    !p.expression &&
    !p.items &&
    !p.properties &&
    pendingNames.value[row.key] === undefined
  )
    apply()
  else pending.value = apply
}
function renameRow(row: Row, name: string) {
  const parent = row.parent
  if (!parent?.properties) return
  parent.properties = rename(parent.properties, row.name, name)
  delete pendingNames.value[row.key]
}
function confirmChange() {
  pending.value?.()
  pending.value = undefined
}
</script>
<template>
  <div
    class="mapping"
    ref="root"
  >
    <MappingFlow
      :edges="rows.map((row) => ({ id: row.key, target: row.path, projection: row.node }))"
      :active="selected.key"
      @select="select"
    />
    <div class="fields">
      <div class="columns heading column-heading">
        <span>{{
          t(message ? 'workspace.socketSource' : 'projectionEditor.upstreamSourcePath')
        }}</span
        ><span>{{
          t(message ? 'workspace.socketTarget' : 'projectionEditor.publicPropertyName')
        }}</span
        ><span>{{ t('common.type') }}</span>
      </div>
      <button
        v-for="row in rows"
        type="button"
        class="columns"
        :key="row.key"
        :aria-pressed="selected.key === row.key"
        @click="select(row.key)"
      >
        <code>{{ row.node.expression ? 'CEL' : row.node.from || '$' }}</code>
        <code :style="{ paddingInlineStart: Math.min(row.depth, 6) * 10 + 'px' }"
          >{{ row.depth ? '↳ ' : '' }}{{ row.name }}</code
        >
        <code>{{
          row.schema?.reference?.key ||
          (Array.isArray(row.schema?.type) ? row.schema.type.join(' | ') : row.schema?.type) ||
          row.shape
        }}</code>
      </button>
    </div>
    <div class="settings">
      <div
        v-for="row in rows"
        :key="row.key"
        v-show="selected.key === row.key"
        class="editor"
        :data-mapping-key="row.key"
        @reveal-field="active = row.key"
      >
        <span>{{ row.name }}</span>
        <label v-if="row.parent"
          >{{ t(message ? 'workspace.socketTarget' : 'projectionEditor.publicPropertyName') }}
          <Input
            :model-value="pendingNames[row.key] ?? row.name"
            :input-attrs="{
              'aria-label': t('projectionEditor.responseMappingProperty'),
              required: true,
            }"
            @update:model-value="pendingNames[row.key] = $event"
            @change="renameRow(row, $event)"
          />
        </label>
        <div class="form-grid">
          <div style="display: grid; gap: 6px; font-size: 13px">
            <span>{{ t('projectionEditor.outputKind') }}</span
            ><Select
              :model-value="row.shape"
              @change="(value) => changeShape(row, String(value))"
              :aria-label="t('projectionEditor.fieldOutputKind', { field: row.name })"
              :options="[
                { label: t('projectionEditor.value'), value: 'value' },
                { label: t('projectionEditor.object'), value: 'object' },
                { label: t('projectionEditor.array'), value: 'array' },
              ]"
            />
          </div>
          <label v-if="!row.node.expression"
            >{{ t(message ? 'workspace.socketSource' : 'projectionEditor.upstreamSourcePath')
            }}<Input
              v-model.trim="row.node.from"
              :input-attrs="{
                'aria-label': t('projectionEditor.fieldSourcePath', { field: row.name }),
              }"
              placeholder="$"
          /></label>
          <ConversionEditor
            v-if="row.shape === 'value' && !row.node.expression"
            v-model="row.node.conversion"
            :label="t('projectionEditor.responseConversion')"
          />
        </div>
        <Checkbox
          v-if="row.shape === 'value'"
          :model-value="!!row.node.expression"
          @update:model-value="changeExpression(row, $event === true)"
          >CEL</Checkbox
        >
        <ExpressionEditor
          v-if="row.node.expression"
          v-model="row.node.expression"
        />
        <PredicateEditor
          field
          v-model="row.node.when"
          :label="t('projectionEditor.conditionalField')"
        />

        <div class="action-row">
          <Button
            v-if="row.node.properties"
            size="small"
            @click="add(row)"
            >{{ t('projectionEditor.addMappedProperty') }}</Button
          >
          <Button
            v-if="row.parent"
            type="text"
            status="danger"
            @click="remove(row)"
            >{{ t('projectionEditor.removeMapping') }}</Button
          >
        </div>
      </div>
    </div>
    <Modal
      v-if="pending"
      :title="t('projectionEditor.discardTitle')"
      :submit="t('projectionEditor.discardConfirm')"
      :busy="false"
      @close="pending = undefined"
      @submit="confirmChange"
    >
      <p>{{ t('projectionEditor.discardWarning') }}</p>
    </Modal>
  </div>
</template>
<style scoped>
.mapping {
  min-width: 0;
  display: grid;
  gap: 16px;
  grid-template-columns: repeat(auto-fit, minmax(min(370px, 100%), 1fr));
  align-items: start;
}
.fields,
.settings {
  min-width: 0;
  max-height: 65vh;
  overflow: auto;
}
.columns {
  display: grid;
  grid-template-columns: 1fr 1fr 0.7fr;
  gap: 8px;
  align-items: center;
  text-align: start;
  min-height: 44px;
  padding: 8px;
  width: 100%;
  background: transparent;
  border: 0;
  border-bottom: 1px solid var(--line);
  cursor: pointer;
  overflow-wrap: anywhere;
}
.heading {
  cursor: default;
  background: var(--color-fill-1);
}
button.columns {
  color: var(--color-text-2);
}
button.columns:hover {
  background: var(--color-fill-1);
}
button.columns[aria-pressed='true'] {
  background: var(--color-primary-light-1);
  color: rgb(var(--primary-6));
}
.editor {
  display: grid;
  gap: 12px;
  padding: 14px;
  border: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.editor label {
  display: grid;
  gap: 6px;
}
@container (min-width: 960px) {
  .mapping {
    grid-template-columns: minmax(0, 1fr) clamp(380px, 36%, 570px);
  }
}
.editor {
  border-radius: 6px;
  background: var(--color-bg-2);
}
</style>
