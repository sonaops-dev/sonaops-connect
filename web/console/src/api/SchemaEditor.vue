<script lang="ts">
import type { InjectionKey } from 'vue'
import type { Schema as SchemaNode } from '../../../shared/src/api'
const revealInvalidNodeKey: InjectionKey<(element: Element) => void> =
  Symbol('revealInvalidSchemaNode')
const schemaNodeKeys = new WeakMap<SchemaNode, number>()
let nextSchemaNodeKey = 0
function schemaNodeKey(schema: SchemaNode) {
  schema = toRaw(schema)
  if (!schemaNodeKeys.has(schema)) schemaNodeKeys.set(schema, ++nextSchemaNodeKey)
  return schemaNodeKeys.get(schema)!
}
</script>

<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { scrollBehavior } from '../../../shared/src/motion'
import { computed, inject, nextTick, provide, ref, toRaw, useId } from 'vue'
import { Button, Checkbox, Input, InputNumber, Select, Tree } from '@arco-design/web-vue'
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
  treeRoot?: string
}>()
const instanceID = useId()
const treeRoot = props.treeRoot ?? instanceID
const treeRootIsNested = !!props.treeRoot
const selectedKeys = ref<(string | number)[]>([])
const parentReveal = inject(revealInvalidNodeKey, undefined)
let revealingInvalid = false
function revealFirstInvalid(element: Element) {
  if (revealingInvalid) return
  revealingInvalid = true
  revealNode(element)
  queueMicrotask(() => {
    revealingInvalid = false
  })
}
const revealInvalidNode = treeRootIsNested && parentReveal ? parentReveal : revealFirstInvalid
provide(revealInvalidNodeKey, revealInvalidNode)
interface NavigationNode {
  key: string
  title: string
  children: NavigationNode[]
}
function navigationNode(schema: Schema, name: string): NavigationNode {
  const kind = Array.isArray(schema.type) ? schema.type.join(' | ') : (schema.type ?? 'reference')
  const children = Object.entries(schema.properties ?? {}).map(([key, child]) =>
    navigationNode(child, key),
  )
  if (schema.items) children.push(navigationNode(schema.items, t('schemaEditor.arrayItem')))
  return { key: `${treeRoot}-${schemaNodeKey(schema)}`, title: `${name} · ${kind}`, children }
}
const navigation = computed(() => [navigationNode(props.schema, props.label)])
function revealNode(element: Element) {
  for (
    let current = element.closest('details');
    current;
    current = current.parentElement?.closest('details') ?? null
  ) {
    current.open = true
  }
}
function navigateToNode(keys: (string | number)[]) {
  if (!keys.length) return
  selectedKeys.value = keys
  const element = document.getElementById(`schema-node-${keys[0]}`)
  if (!element) return
  revealNode(element)
  element.scrollIntoView({ block: 'center', behavior: scrollBehavior() })
}
function revealInvalid(event: Event) {
  if (event.target instanceof Element) revealInvalidNode(event.target)
}
const types: SchemaType[] = ['string', 'integer', 'number', 'boolean', 'object', 'array', 'null']
const pendingChange = ref<{ mode: 'type'; next: SchemaType } | { mode: 'reference' | 'inline' }>()
const selectKey = ref(0)
const nodeElement = ref<HTMLFieldSetElement>()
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
    property.open = true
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
  const fields = section?.querySelector(
    ':scope > .schema-editor > .schema-editor-layout > fieldset > .form-grid',
  )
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
    class="schema-editor"
    :class="{ 'schema-editor--root': !treeRootIsNested }"
  >
    <div
      class="schema-editor-layout"
      :class="{
        'schema-editor-layout--complex':
          !treeRootIsNested && (type === 'object' || type === 'array'),
      }"
    >
      <nav
        v-if="!treeRootIsNested && (type === 'object' || type === 'array')"
        class="schema-navigation"
        :aria-label="t('schemaEditor.structure', { name: label })"
      >
        <span class="schema-navigation-title">{{
          t('schemaEditor.structure', { name: label })
        }}</span>
        <Tree
          :data="navigation"
          :default-expanded-keys="[navigation[0]!.key]"
          :selected-keys="selectedKeys"
          block-node
          @select="navigateToNode"
        />
      </nav>
      <fieldset
        ref="nodeElement"
        :id="`schema-node-${treeRoot}-${schemaNodeKey(schema)}`"
        class="schema-node"
        @invalid.capture="revealInvalid"
      >
        <legend>{{ label }}</legend>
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
          class="form-grid"
        >
          <div style="display: grid; gap: 6px; font-size: 13px">
            <span>{{ t('common.type') }}</span
            ><Select
              :key="selectKey"
              :model-value="type"
              :aria-label="t('schemaEditor.fieldType', { field: label })"
              :options="props.types ?? types"
              @change="changeType"
            />
          </div>
          <Checkbox
            v-if="type !== 'null' && canBeNull !== false"
            v-model="nullable"
            >{{ t('schemaEditor.allowsNull') }}</Checkbox
          >
          <label class="full"
            >{{ t('common.description')
            }}<Input
              v-model.trim="schema.description"
              :placeholder="t('schemaEditor.descriptionExample')"
              :input-attrs="{ 'aria-label': t('common.description') }"
          /></label>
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
        <div
          v-if="type === 'object'"
          class="schema-children"
        >
          <details
            v-for="(child, key) in schema.properties"
            :key="propertyKey(child)"
            :data-schema-property="propertyKey(child)"
            :name="`schema-properties-${instanceID}`"
          >
            <summary>
              <code>{{ key }}</code
              ><span>{{ child.reference?.key || child.type }}</span>
              <span v-if="schema.required?.includes(key)">{{ t('common.required') }}</span>
            </summary>
            <div class="named-row">
              <label
                >{{ t('schemaEditor.propertyName')
                }}<Input
                  :model-value="pendingNames[propertyKey(child)] ?? key"
                  :input-attrs="{
                    'aria-label': t('schemaEditor.schemaPropertyName'),
                    required: true,
                  }"
                  placeholder="order_id"
                  @update:model-value="(value) => (pendingNames[propertyKey(child)] = value)"
                  @change="(value) => changeProperty(key, value)"
              /></label>
              <Checkbox
                :model-value="!!schema.required?.includes(key)"
                @change="(value) => setRequired(key, !!value)"
                >{{ t('common.required') }}</Checkbox
              >
              <Button
                type="text"
                status="danger"
                @click="removeProperty(key)"
                >{{ t('schemaEditor.removeProperty') }}</Button
              >
            </div>
            <SchemaEditor
              :schema="child"
              :label="key"
              :tree-root="treeRoot"
              :public-body="publicBody"
              :optional-public-body="publicBody && !schema.required?.includes(key)"
            />
          </details>
          <Button
            ref="addPropertyButton"
            size="small"
            @click="addProperty"
            >{{ t('schemaEditor.addProperty') }}</Button
          >
        </div>
        <SchemaEditor
          v-if="type === 'array' && schema.items"
          :schema="schema.items"
          :label="t('schemaEditor.arrayItem')"
          :tree-root="treeRoot"
          :public-body="publicBody"
          :types="props.types?.filter((type) => type !== 'array')"
          :can-be-null="canBeNull"
        />
      </fieldset>
    </div>
    <details v-if="!treeRootIsNested">
      <summary>{{ t('catalog.jsonSchema') }}</summary>
      <CodePreview
        :title="t('catalog.jsonSchema')"
        :value="JSON.stringify(schema, null, 2)"
      />
    </details>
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
.schema-editor,
.schema-editor-layout,
.schema-node {
  min-width: 0;
}
.schema-editor--root {
  display: grid;
  gap: 16px;
  container: schema-editor / inline-size;
}
.schema-editor-layout--complex {
  display: grid;
  gap: 16px;
}
@container schema-editor (min-width: 640px) {
  .schema-editor-layout--complex {
    grid-template-columns: minmax(180px, 240px) minmax(0, 1fr);
    align-items: start;
  }
  .schema-editor-layout--complex > .schema-navigation {
    border-inline-end: 1px solid var(--color-border-2);
    padding-inline-end: 12px;
  }
}
.schema-navigation {
  min-width: 0;
  overflow-wrap: anywhere;
}
.schema-navigation-title {
  color: var(--color-text-2);
  font-size: 13px;
  font-weight: 500;
}
.schema-node,
.schema-children {
  display: grid;
  gap: 10px;
}
.schema-node {
  border: none;
  padding: 0;
  margin: 0;
}
.schema-node > legend {
  margin-bottom: 12px;
  padding: 0;
}
.schema-children > button,
.schema-node > button {
  justify-self: start;
}
.schema-children > details {
  border-top: 1px solid var(--line);
  padding-block: 8px;
}
.schema-children > details > summary {
  gap: 12px;
  cursor: pointer;
  overflow-wrap: anywhere;
}
.schema-children summary code {
  flex: 1;
  min-width: 0;
}
.schema-children summary span {
  font-size: 12px;
  color: var(--color-text-2);
}
.schema-children > details[open] > .named-row {
  margin-block: 12px;
}
</style>
