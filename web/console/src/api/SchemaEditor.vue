<script lang="ts">
import type { Schema as SchemaNode } from '../../../shared/src/api'
const schemaNodeKeys = new WeakMap<SchemaNode, number>()
let nextSchemaNodeKey = 0
function schemaNodeKey(schema: SchemaNode) {
  schema = toRaw(schema)
  if (!schemaNodeKeys.has(schema)) schemaNodeKeys.set(schema, ++nextSchemaNodeKey)
  return schemaNodeKeys.get(schema)!
}
</script>

<script setup lang="ts">
import { IconPlus, IconSettings, IconDelete } from '@arco-design/web-vue/es/icon'
import { t } from '../../../shared/src/locale'
import { watch, computed, nextTick, ref, shallowRef, toRaw } from 'vue'
import {
  Textarea,
  Button,
  Checkbox,
  Input,
  InputNumber,
  Select,
  RadioGroup,
  Radio,
} from '@arco-design/web-vue'
import { sample, parseSchema, SchemaValidationError } from './schemaTools'
import CopyButton from '../../../shared/src/CopyButton.vue'
import CodePreview from '../../../shared/src/CodePreview.vue'
import Modal from '../../../shared/src/Modal.vue'
import type { Schema, SchemaType } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import JSONValue from './JSONValue.vue'
import SchemaReferencePicker from './SchemaReferencePicker.vue'
import { replaceWithReference } from './schemaReference'
import { useConsoleAccess } from '../access'
const access = useConsoleAccess()

const props = defineProps<{
  schema: Schema
  label: string
  types?: SchemaType[]
  canBeNull?: boolean
  optionalPublicBody?: boolean
  publicBody?: boolean
  depth?: number
  inline?: boolean
  workspace?: boolean
  messageRoot?: boolean
  parameter?: boolean
  path?: boolean
}>()
const selected = defineModel<number>('selected', { default: 0 })
const view = ref<'fields' | 'json' | 'example'>('fields')
const previewMode = ref<'json' | 'example'>('json')
const previewText = computed(() =>
  JSON.stringify(previewMode.value === 'json' ? props.schema : sample(props.schema), null, 2),
)
const source = ref<string>()
const sourceFailure = shallowRef<unknown>()
const sourceError = computed(() => {
  const failure = sourceFailure.value
  if (failure instanceof SchemaValidationError) return t(failure.key, failure.values)
  return failure instanceof Error ? failure.message : ''
})
function openSource() {
  if (hasUnparsedInput()) {
    view.value = 'fields'
    nodeElement.value?.querySelector<HTMLTextAreaElement>('textarea:invalid')?.reportValidity()
    return
  }
  selected.value = 0
  source.value = JSON.stringify(props.schema, null, 2)
  sourceFailure.value = undefined
}
function applySource() {
  try {
    const replacement = parseSchema(source.value ?? '')
    for (const key of Object.keys(props.schema)) delete props.schema[key as keyof Schema]
    Object.assign(props.schema, replacement)
    source.value = undefined
  } catch (error) {
    sourceFailure.value = error
  }
}
const collapsed = ref(false)
const active = computed(() => selected.value === schemaNodeKey(props.schema))
const panel = ref<HTMLElement>()
const visited = ref(false)
watch(active, (visible) => {
  if (!visible) return
  visited.value = true
  void nextTick(() => panel.value?.focus({ preventScroll: true }))
})
const trigger = ref<InstanceType<typeof Button>>()
function close() {
  selected.value = 0
  trigger.value?.$el.focus()
}
function revealInvalid(event: Event) {
  view.value = 'fields'
  collapsed.value = false
  if (
    event.target instanceof Element &&
    event.target.closest('.properties') === nodeElement.value?.querySelector(':scope > .properties')
  )
    selected.value = schemaNodeKey(props.schema)
}
const types: SchemaType[] = ['string', 'integer', 'number', 'boolean', 'object', 'array', 'null']
const pendingChange = ref<{ mode: 'type'; next: SchemaType } | { mode: 'reference' | 'inline' }>()
const selectKey = ref(0)
const nodeElement = ref<HTMLElement>()
function hasUnparsedInput() {
  return Array.from(nodeElement.value?.querySelectorAll('textarea:invalid') ?? []).some((input) =>
    (input as HTMLTextAreaElement).value.trim(),
  )
}
function hasTypeDetails(schema: Schema) {
  const defaultItem =
    schema.items &&
    schema.items.type === 'string' &&
    Object.keys(schema.items).every(
      (key) => key === 'type' || (key === 'description' && !schema.items?.description),
    )
  return (
    !!Object.keys(schema.properties ?? {}).length ||
    !!schema.required?.length ||
    (!!schema.items && !defaultItem) ||
    !!schema.format ||
    schema.minLength !== undefined ||
    schema.maxLength !== undefined ||
    schema.minimum !== undefined ||
    schema.maximum !== undefined ||
    schema.minItems !== undefined ||
    schema.maxItems !== undefined ||
    schema.enum !== undefined ||
    schema.default !== undefined ||
    schema.additionalProperties !== undefined
  )
}
function applyType(value: SchemaType) {
  const schema = props.schema
  schema.type = Array.isArray(schema.type) && value !== 'null' ? [value, 'null'] : value
  for (const key of [
    'properties',
    'required',
    'items',
    'format',
    'minLength',
    'maxLength',
    'minimum',
    'maximum',
    'minItems',
    'maxItems',
    'enum',
    'default',
    'additionalProperties',
  ] as const)
    delete schema[key]
  if (value === 'object') schema.properties = {}
  if (value === 'array') schema.items = { type: 'string' }
}
function changeType(value: unknown) {
  if (typeof value !== 'string' || !types.includes(value as SchemaType) || value === type.value)
    return
  if (hasTypeDetails(props.schema) || hasUnparsedInput()) {
    selectKey.value++
    pendingChange.value = { mode: 'type', next: value as SchemaType }
  } else applyType(value as SchemaType)
}
function referenceMode() {
  const schema = props.schema
  if (
    hasTypeDetails(schema) ||
    hasUnparsedInput() ||
    !!schema.description?.trim() ||
    Array.isArray(schema.type) ||
    (schema.type && !['string', 'object'].includes(schema.type))
  )
    pendingChange.value = { mode: 'reference' }
  else replaceWithReference(schema, { key: '', revision: '' })
}
function inlineMode() {
  if (props.schema.reference?.key || props.schema.reference?.revision)
    pendingChange.value = { mode: 'inline' }
  else applyInline()
}
function applyInline() {
  delete props.schema.reference
  props.schema.type = 'string'
}
function confirmChange() {
  const change = pendingChange.value
  if (!change) return
  if (change.mode === 'type') applyType(change.next)
  else if (change.mode === 'reference')
    replaceWithReference(props.schema, { key: '', revision: '' })
  else applyInline()
  pendingChange.value = undefined
}
const propertyKeys = new WeakMap<Schema, number>()
const newProperties = new WeakMap<Schema, string>()
const pendingNames = ref<Record<number, string>>({})
const pendingProperty = ref<{ mode: 'remove' | 'require'; key: string }>()
const addPropertyButton = ref<InstanceType<typeof Button>>()
let nextPropertyKey = 0
function propertyKey(schema: Schema) {
  schema = toRaw(schema)
  if (!propertyKeys.has(schema)) propertyKeys.set(schema, ++nextPropertyKey)
  return propertyKeys.get(schema)!
}
const type = computed(() =>
  Array.isArray(props.schema.type) ? props.schema.type[0] : (props.schema.type ?? 'string'),
)
const nullable = computed({
  get: () => Array.isArray(props.schema.type),
  set: (value: boolean) => {
    props.schema.type = value ? [type.value, 'null'] : type.value
  },
})

function addProperty() {
  collapsed.value = false
  const properties = props.schema.properties ?? {}
  const key = newKey(properties, 'field')
  const child: Schema = { type: 'string' }
  newProperties.set(child, key)
  props.schema.properties = { ...properties, [key]: child }
  void nextTick(() => {
    const property = nodeElement.value?.querySelector<HTMLDetailsElement>(
      `[data-schema-property="${propertyKey(child)}"]`,
    )
    if (!property) return
    collapsed.value = false
    property.querySelector('input')?.focus()
  })
}

function changeProperty(key: string, value: string) {
  const properties = props.schema.properties
  const property = properties?.[key]
  if (!properties || !property) return
  delete pendingNames.value[propertyKey(property)]
  const newName = value.trim()
  const updated = rename(properties, key, newName)
  if (properties === updated) return
  props.schema.properties = updated
  props.schema.required = props.schema.required?.map((name) => (name === key ? newName : name))
}

function applyRemoveProperty(key: string) {
  const child = props.schema.properties?.[key]
  if (child) delete pendingNames.value[propertyKey(child)]
  delete props.schema.properties?.[key]
  props.schema.required = props.schema.required?.filter((name) => name !== key)
  void nextTick(() =>
    requestAnimationFrame(() => {
      if (document.activeElement === document.body)
        addPropertyButton.value?.$el?.focus({ preventScroll: true })
    }),
  )
}
function invalidPropertyInput(key: string) {
  const child = props.schema.properties?.[key]
  if (!child) return false
  return !!nodeElement.value?.querySelector(
    `[data-schema-property="${propertyKey(child)}"] textarea:invalid`,
  )
}
function invalidPropertyDefault(key: string) {
  const child = props.schema.properties?.[key]
  if (!child) return false
  const section = nodeElement.value?.querySelector(`[data-schema-property="${propertyKey(child)}"]`)
  const fields = section?.querySelector(':scope > .schema-editor > .properties')
  return [...(fields?.querySelectorAll('textarea:invalid') ?? [])].some(
    (element) => element.getAttribute('aria-label') === t('requestEditor.defaultValueJson'),
  )
}
function removeProperty(key: string) {
  const child = props.schema.properties?.[key]
  if (
    child &&
    newProperties.get(toRaw(child)) === key &&
    JSON.stringify(child) === JSON.stringify({ type: 'string' }) &&
    !props.schema.required?.includes(key) &&
    !invalidPropertyInput(key)
  )
    applyRemoveProperty(key)
  else pendingProperty.value = { mode: 'remove', key }
}
function applyRequired(key: string, checked: boolean) {
  const names = (props.schema.required ?? []).filter((name) => name !== key)
  if (checked) {
    names.push(key)
    if (props.schema.properties?.[key]) delete props.schema.properties[key].default
  }
  props.schema.required = names
}
function setRequired(key: string, checked: boolean) {
  if (
    checked &&
    (props.schema.properties?.[key]?.default !== undefined || invalidPropertyDefault(key))
  ) {
    pendingProperty.value = { mode: 'require', key }
  } else applyRequired(key, checked)
}
function confirmProperty() {
  const change = pendingProperty.value
  pendingProperty.value = undefined
  if (!change) return
  if (change.mode === 'remove') applyRemoveProperty(change.key)
  else {
    applyRequired(change.key, true)
  }
}

function setNumber(
  key: 'minimum' | 'maximum' | 'minLength' | 'maxLength' | 'minItems' | 'maxItems',
  value: number | undefined,
) {
  if (value !== undefined && Number.isFinite(value)) props.schema[key] = value
  else delete props.schema[key]
}
</script>

<template>
  <div
    ref="nodeElement"
    class="schema-editor"
    :class="{ inline, workspaceSchema: workspace, rootSchema: !depth && !parameter }"
    @invalid.capture="revealInvalid"
    @reveal-field.capture="revealInvalid"
  >
    <header
      v-if="workspace"
      class="schema-toolbar"
    >
      <h2>{{ t('schemaEditor.fields') }}</h2>
      <Button
        size="small"
        @click="openSource"
        >{{ t('schemaEditor.editJsonSchema') }}</Button
      >
    </header>
    <div
      v-else-if="!depth && !parameter"
      class="views"
    >
      <Button
        size="small"
        :aria-pressed="view === 'fields'"
        @click="view = 'fields'"
        >{{ t('schemaEditor.fields') }}</Button
      >
      <Button
        size="small"
        :aria-pressed="view === 'json'"
        @click="view = 'json'"
        >JSON Schema</Button
      >
      <Button
        size="small"
        :aria-pressed="view === 'example'"
        @click="view = 'example'"
        >{{ t('schemaEditor.example') }}</Button
      >
      <Button
        v-if="view === 'json'"
        size="small"
        @click="openSource"
        >{{ t('schemaEditor.editJsonSchema') }}</Button
      >
    </div>
    <Modal
      v-if="source !== undefined"
      wide
      title="JSON Schema"
      :busy="false"
      :submit="t('schemaEditor.applyReplaceSchema')"
      @close="source = undefined"
      @submit="applySource"
    >
      <Textarea
        v-model="source"
        :textarea-attrs="{ 'aria-label': 'JSON Schema', rows: 16 }"
      />
      <p
        role="alert"
        v-if="sourceError"
        class="error-notice"
      >
        {{ sourceError }}
      </p>
    </Modal>
    <aside
      v-if="workspace"
      class="live-preview"
    >
      <div class="schema-toolbar">
        <RadioGroup
          v-model="previewMode"
          type="button"
          size="small"
          :aria-label="t('schemaEditor.livePreview')"
        >
          <Radio value="json">JSON Schema</Radio>
          <Radio value="example">{{ t('schemaEditor.example') }}</Radio>
        </RadioGroup>
        <CopyButton
          :value="previewText"
          :name="previewMode === 'json' ? 'JSON Schema' : t('schemaEditor.example')"
        />
      </div>
      <span
        v-if="previewMode === 'example'"
        class="muted"
        >{{ t('schemaEditor.illustrationOnlyNotValidated') }}</span
      >
      <pre><code>{{previewText}}</code></pre>
    </aside>
    <CodePreview
      v-else-if="view !== 'fields'"
      :title="view === 'json' ? 'JSON Schema' : t('schemaEditor.illustrationNotValidated')"
      :value="JSON.stringify(view === 'json' ? schema : sample(schema), null, 2)"
    />
    <div
      v-show="view === 'fields'"
      class="grid-region"
    >
      <div
        v-if="!depth && !parameter"
        class="field header column-heading"
      >
        <span>{{ t('common.name') }}</span
        ><span>{{ t('common.type') }}</span
        ><span>{{ t('common.required') }}</span
        ><span>{{ t('common.description') }}</span
        ><span>{{ t('common.actions') }}</span>
      </div>
      <div
        class="field"
        :class="{ active, path }"
      >
        <div
          class="name"
          :style="{ paddingInlineStart: Math.min(depth ?? 0, 8) * 12 + 'px' }"
        >
          <Button
            size="mini"
            type="text"
            v-if="schema.items || Object.keys(schema.properties ?? {}).length"
            :aria-expanded="!collapsed"
            :aria-label="label"
            @click="collapsed = !collapsed"
            >{{ collapsed ? '▸' : '▾' }}</Button
          >
          <slot name="name"
            ><span>{{ label }}</span></slot
          >
        </div>
        <Select
          v-if="!schema.reference"
          size="small"
          :key="selectKey"
          :model-value="type"
          :aria-label="t('schemaEditor.fieldType', { field: label })"
          :options="props.types ?? types"
          @change="changeType"
        />
        <Button
          v-else
          size="small"
          @click="selected = schemaNodeKey(schema)"
          >{{ schema.reference.key || t('schemas.useShared') }}</Button
        >
        <div
          v-if="!path"
          class="required-cell"
        >
          <slot name="required">
            <span
              v-if="messageRoot"
              class="fixed-required"
              :title="t('schemaEditor.requiredRoot')"
              >{{ t('common.required') }}</span
            >
            <span
              v-else
              class="muted"
              :title="t('schemaEditor.requiredPropertyOnly')"
              >-</span
            >
          </slot>
        </div>
        <Input
          size="small"
          v-if="!schema.reference"
          v-model.trim="schema.description"
          :placeholder="t('common.description')"
          :input-attrs="{ 'aria-label': label + ' · ' + t('common.description') }"
        />
        <span v-else>{{ t('schemas.useShared') }}</span>
        <div class="actions">
          <Button
            v-if="type === 'object'"
            ref="addPropertyButton"
            type="text"
            size="small"
            :aria-label="t('schemaEditor.addProperty')"
            :title="t('schemaEditor.addProperty')"
            @click="addProperty"
            ><template #icon><IconPlus /></template
          ></Button>
          <Button
            ref="trigger"
            type="text"
            size="small"
            :aria-label="label + ' · ' + t('requestEditor.editConstraints')"
            :title="t('requestEditor.editConstraints')"
            :aria-expanded="active"
            @click="selected = active ? 0 : schemaNodeKey(schema)"
            ><template #icon><IconSettings /></template
          ></Button>
          <slot name="actions" />
        </div>
      </div>
      <div v-show="!collapsed">
        <div
          v-for="(child, key) in schema.properties"
          :key="propertyKey(child)"
          :data-schema-property="propertyKey(child)"
        >
          <SchemaEditor
            :inline="inline"
            v-model:selected="selected"
            :schema="child"
            :label="key"
            :depth="(depth ?? 0) + 1"
            :public-body="publicBody"
            :optional-public-body="publicBody && !schema.required?.includes(key)"
          >
            <template #name>
              <Input
                size="small"
                :model-value="pendingNames[propertyKey(child)] ?? key"
                :input-attrs="{
                  'aria-label': t('schemaEditor.schemaPropertyName'),
                  required: true,
                }"
                @update:model-value="(value) => (pendingNames[propertyKey(child)] = value)"
                @change="(value) => changeProperty(key, value)"
              />
            </template>
            <template #required
              ><Checkbox
                :aria-label="key + ' ' + t('common.required')"
                :model-value="!!schema.required?.includes(key)"
                @change="(value) => setRequired(key, !!value)"
            /></template>
            <template #actions
              ><Button
                type="text"
                size="mini"
                :aria-label="t('schemaEditor.removeProperty')"
                :title="t('schemaEditor.removeProperty')"
                @click="removeProperty(key)"
                ><template #icon><IconDelete /></template></Button
            ></template>
          </SchemaEditor>
        </div>
        <SchemaEditor
          v-if="type === 'array' && schema.items"
          :inline="inline"
          v-model:selected="selected"
          :depth="(depth ?? 0) + 1"
          :schema="schema.items"
          :label="t('schemaEditor.arrayItem')"
          :public-body="publicBody"
          :types="props.types?.filter((t) => t !== 'array')"
          :can-be-null="canBeNull"
        />
      </div>
    </div>
    <aside
      v-if="visited || active"
      v-show="active"
      tabindex="-1"
      ref="panel"
      class="properties"
      :aria-label="label"
      @keydown.esc.stop="close"
    >
      <div class="panel-heading">
        <span>{{ label }} · {{ type }}</span
        ><Button
          :aria-label="t('common.close')"
          @click="close"
          >×</Button
        >
      </div>
      <slot name="defaultValue" />
      <div class="action-row">
        <Button
          v-if="!schema.reference && access.can('schemas:read')"
          @click="referenceMode"
          >{{ t('schemas.useShared') }}</Button
        ><Button
          v-if="schema.reference"
          @click="inlineMode"
          >{{ t('schemas.useInline') }}</Button
        >
      </div>
      <SchemaReferencePicker
        v-if="schema.reference && access.can('schemas:read')"
        :schema="schema"
      /><code v-else-if="schema.reference"
        >{{ schema.reference.key }} @ {{ schema.reference.revision }}</code
      >
      <div
        v-else
        class="constraints"
      >
        <Checkbox
          v-if="type !== 'null' && canBeNull !== false"
          v-model="nullable"
          >{{ t('schemaEditor.allowsNull') }}</Checkbox
        >
        <template v-if="type === 'string'">
          <label
            >{{ t('schemaEditor.minLength')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              :model-value="schema.minLength"
              :min="0"
              :precision="0"
              :input-attrs="{ 'aria-label': t('schemaEditor.minLength') }"
              @change="(value) => setNumber('minLength', value)"
          /></label>
          <label
            >{{ t('schemaEditor.maxLength')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              :model-value="schema.maxLength"
              :min="0"
              :precision="0"
              :input-attrs="{ 'aria-label': t('schemaEditor.maxLength') }"
              @change="(value) => setNumber('maxLength', value)"
          /></label>
          <label
            >{{ t('importCandidates.format')
            }}<Input
              v-model.trim="schema.format"
              :input-attrs="{ 'aria-label': t('importCandidates.format') }"
              placeholder="date-time"
          /></label>
        </template>
        <template v-if="type === 'number' || type === 'integer'">
          <label
            >{{ t('schemaEditor.minimum')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              :model-value="schema.minimum"
              :input-attrs="{ 'aria-label': t('schemaEditor.minimum') }"
              @change="(value) => setNumber('minimum', value)"
          /></label>
          <label
            >{{ t('schemaEditor.maximum')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              :model-value="schema.maximum"
              :input-attrs="{ 'aria-label': t('schemaEditor.maximum') }"
              @change="(value) => setNumber('maximum', value)"
          /></label>
        </template>
        <template v-if="type === 'array'">
          <label
            >{{ t('schemaEditor.minimumItems')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              :model-value="schema.minItems"
              :min="0"
              :precision="0"
              :input-attrs="{ 'aria-label': t('schemaEditor.minimumItems') }"
              @change="(value) => setNumber('minItems', value)"
          /></label>
          <label
            >{{ t('schemaEditor.maximumItems')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              :model-value="schema.maxItems"
              :min="0"
              :precision="0"
              :input-attrs="{ 'aria-label': t('schemaEditor.maximumItems') }"
              @change="(value) => setNumber('maxItems', value)"
          /></label>
        </template>
        <JSONValue
          v-if="type !== 'object' && type !== 'array'"
          :model-value="schema.enum"
          :label="t('schemaEditor.allowedValuesJsonArray')"
          @update:model-value="schema.enum = $event as unknown[] | undefined"
        />
        <JSONValue
          v-if="optionalPublicBody"
          v-model="schema.default"
          :label="t('requestEditor.defaultValueJson')"
        />
      </div>
    </aside>
  </div>
  <Modal
    v-if="pendingProperty"
    :title="t('schemaChange.propertyTitle')"
    :submit="t('schemaChange.propertyConfirm')"
    :busy="false"
    @close="pendingProperty = undefined"
    @submit="confirmProperty"
  >
    <p>
      {{
        t(
          pendingProperty.mode === 'remove'
            ? 'schemaChange.propertyRemove'
            : 'schemaChange.propertyRequired',
          { field: pendingProperty.key },
        )
      }}
    </p>
  </Modal>
  <Modal
    v-if="pendingChange"
    :title="t('schemaChange.title')"
    :submit="t('schemaChange.confirm')"
    :busy="false"
    @close="pendingChange = undefined"
    @submit="confirmChange"
  >
    <p>
      {{
        t(
          pendingChange.mode === 'type'
            ? 'schemaChange.typeLoss'
            : pendingChange.mode === 'reference'
              ? 'schemaChange.referenceLoss'
              : 'schemaChange.inlineLoss',
          { field: label },
        )
      }}
    </p>
  </Modal>
</template>

<style scoped>
.schema-editor {
  min-width: 0;
}
.views,
.actions,
.name,
.panel-heading {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}
.views {
  margin-bottom: 12px;
}
.grid-region {
  overflow-x: auto;
}
.field {
  display: grid;
  grid-template-columns: minmax(155px, 1fr) 136px 84px minmax(118px, 1.2fr) 120px;
  gap: 8px;
  align-items: center;
  min-height: 46px;
  border-bottom: 1px solid var(--color-border-2);
  padding: 4px 8px;
  min-width: 680px;
}
.field.path {
  grid-template-columns: minmax(155px, 1.2fr) 118px minmax(118px, 1fr) 172px;
}
.field > * {
  min-width: 0;
  overflow-wrap: anywhere;
}
.header {
  min-height: 36px;
  background: var(--color-fill-1);
}
.actions {
  justify-content: center;
}
.active {
  background: rgb(var(--primary-1));
}
.properties {
  position: fixed;
  right: 0;
  top: 0;
  bottom: 0;
  width: min(390px, 100vw);
  z-index: 900;
  background: var(--color-bg-2);
  box-shadow: 0 0 20px #0002;
  overflow: auto;
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 18px;
}
@container workspace (min-width: 1100px) and (min-height: 540px) {
  .properties {
    top: var(--panel-top, 0);
    right: var(--panel-right, 0);
    bottom: 14px;
    border: 1px solid var(--color-border-2);
  }
}
.panel-heading {
  justify-content: space-between;
  overflow-wrap: anywhere;
}
.constraints {
  display: grid;
  gap: 14px;
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.constraints > :is(label:has(textarea), .arco-checkbox) {
  grid-column: 1/-1;
}
.rootSchema {
  container: schema / inline-size;
}
@container schema (min-width:1100px) {
  .rootSchema:not(.inline) > .grid-region:has(.active) {
    padding-right: 390px;
  }
}

.views {
  flex-wrap: wrap;
  gap: 6px;
}
.views button {
  border-radius: 5px;
}
.views button[aria-pressed='true'] {
  color: rgb(var(--primary-6));
  background: var(--color-primary-light-1);
}
.required-cell,
.header span:nth-child(3),
.header span:last-child {
  text-align: center;
}
.fixed-required {
  font-size: 12px;
  color: var(--color-text-2);
  background: var(--color-fill-2);
  border-radius: 4px;
  padding: 3px 7px;
}
.actions :deep(button) {
  width: 30px;
  height: 30px;
  color: var(--color-text-2);
  border-radius: 5px;
}
.actions :deep(button:hover),
.actions :deep(button[aria-expanded='true']) {
  background: var(--color-primary-light-1);
  color: rgb(var(--primary-6));
}
.actions :deep(button:has(.arco-icon-delete):hover) {
  background: var(--color-danger-light-1);
  color: rgb(var(--danger-6));
}

.inline > .properties {
  position: static;
  width: 100%;
  box-shadow: none;
  border: none;
  border-left: 2px solid rgb(var(--primary-5));
  padding: 14px;
  gap: 12px;
}
.inline > .properties .constraints {
  grid-template-columns: repeat(auto-fit, minmax(min(175px, 100%), 1fr));
}
@container schema (max-width: 690px) {
  .inline > .grid-region > .header {
    display: none;
  }
  .inline > .grid-region > .field:not(.header) {
    min-width: 0;
    grid-template-columns: minmax(0, 1fr) 42px auto;
    padding: 10px 0;
  }
  .inline .name {
    grid-column: 1/-1;
  }
  .inline .actions {
    grid-column: 3;
    grid-row: 2;
  }
  .inline .field > :nth-child(4) {
    grid-column: 1/-1;
  }
}

.workspaceSchema {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px 24px;
  align-items: start;
}
.workspaceSchema > .grid-region {
  grid-row: 2;
}
.schema-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}
.live-preview {
  min-width: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
}
.live-preview pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  margin: 0;
  padding: 16px;
  background: var(--color-fill-1);
  font-size: 13px;
  line-height: 22px;
  tab-size: 2;
}
@container definition (min-width: 1080px) {
  .workspaceSchema {
    grid-template-columns: minmax(688px, 1.7fr) minmax(340px, 1fr);
    grid-template-rows: auto 1fr;
  }
  .live-preview {
    grid-column: 2;
    grid-row: 1 / 3;
  }
}
</style>
