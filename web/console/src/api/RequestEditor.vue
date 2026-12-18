<script setup lang="ts">
import { IconDelete } from '@arco-design/web-vue/es/icon'
import { t } from '../../../shared/src/locale'
import { Button, Checkbox, Input, Select } from '@arco-design/web-vue'
import { computed, watch, nextTick, ref, toRaw } from 'vue'
import type { Parameter, RequestSpec, SchemaType } from '../../../shared/src/api'
import { newKey, rename } from './editor'
import JSONValue from './JSONValue.vue'
import SchemaEditor from './SchemaEditor.vue'
import RawBodyEditor from './RawBodyEditor.vue'
import Modal from '../../../shared/src/Modal.vue'
import { ui } from './schemaTools'
const props = defineProps<{
  spec: RequestSpec
  title: string
  bodyAllowed: boolean
  publicInput?: boolean
  webhook?: boolean
}>()
const emit = defineEmits<{ format: [value: RequestSpec['format'], fromToggle?: boolean] }>()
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
const selected = ref(0)
const bodyOnly = computed(() => props.webhook && props.publicInput)
const active = ref<Location | 'body'>('path')
watch(
  () => props.spec,
  () => {
    active.value =
      sections.find((section) => Object.keys(params(section.key)).length)?.key ??
      (props.spec.body || props.spec.raw ? 'body' : 'query')
  },
  { immediate: true },
)
watch(
  () => props.bodyAllowed,
  (allowed) => {
    if (!allowed && active.value === 'body') active.value = 'query'
  },
  { immediate: true },
)
const parameterKeys = new WeakMap<Parameter, number>()
const newParameters = new WeakMap<Parameter, { name: string; initial: string }>()
const root = ref<HTMLElement>()
const pending = ref<
  { kind: 'remove' | 'require'; location: Location; name: string } | { kind: 'requireBody' }
>()
const bodyContainer = ref<HTMLElement>()
let addAfterRemoval: HTMLElement | null = null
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
  const parameter: Parameter = { schema: { type: 'string' }, required: location === 'path' }
  newParameters.set(parameter, { name, initial: JSON.stringify(parameter) })
  props.spec[location] = {
    ...values,
    [name]: parameter,
  }
  void nextTick(() => {
    const rows = root.value?.querySelectorAll<HTMLInputElement>(
      `[data-section="${location}"] [data-parameter-key] .name input`,
    )
    const field = rows?.[rows.length - 1]
    field?.focus()
    field?.select()
  })
}

function invalidParameter(id: number) {
  return !!root.value?.querySelector(`[data-parameter-key="${id}"] textarea:invalid`)
}

function removeParameter(
  location: Location,
  name: string,
  parameter: Parameter,
  id: number,
  event: Event,
) {
  addAfterRemoval =
    (event.currentTarget as HTMLElement).closest('fieldset')?.querySelector(':scope > button') ??
    null
  const initial = newParameters.get(toRaw(parameter))
  if (
    initial &&
    initial.name === name &&
    initial.initial === JSON.stringify(parameter) &&
    !invalidParameter(id)
  ) {
    delete props.spec[location]?.[name]
    focusAddAfterRemoval()
    return
  }
  pending.value = { kind: 'remove', location, name }
}
function focusAddAfterRemoval() {
  void nextTick(() =>
    requestAnimationFrame(() => {
      if (document.activeElement === document.body) addAfterRemoval?.focus({ preventScroll: true })
    }),
  )
}

function requireParameter(
  location: Location,
  name: string,
  parameter: Parameter,
  id: number,
  required: boolean,
) {
  if (required && (parameter.default !== undefined || invalidParameter(id))) {
    pending.value = { kind: 'require', location, name }
    return
  }
  parameter.required = required
}

function confirmChange() {
  const change = pending.value
  pending.value = undefined
  if (!change) return
  if (change.kind === 'requireBody') {
    props.spec.body_required = true
    if (props.spec.body) delete props.spec.body.default
    return
  }
  const parameter = props.spec[change.location]?.[change.name]
  if (!parameter) return
  if (change.kind === 'remove') {
    delete props.spec[change.location]?.[change.name]
    focusAddAfterRemoval()
  } else {
    parameter.required = true
    delete parameter.default
  }
}
function requireBody(required: boolean) {
  const defaultInput = [...(bodyContainer.value?.querySelectorAll('textarea:invalid') ?? [])].find(
    (element) => element.getAttribute('aria-label') === t('requestEditor.defaultValueJson'),
  )
  if (required && (props.spec.body?.default !== undefined || defaultInput)) {
    pending.value = { kind: 'requireBody' }
    return
  }
  props.spec.body_required = required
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

function reveal(event: Event) {
  if (!(event.target instanceof Element)) return
  const key = event.target.closest<HTMLElement>('[data-section]')?.dataset.section
  if (key) active.value = key as Location | 'body'
}
</script>

<template>
  <div
    ref="root"
    class="request-editor"
    @invalid.capture="reveal"
    @reveal-field.capture="reveal"
  >
    <div
      class="tabs"
      v-if="!bodyOnly"
    >
      <Button
        v-for="{ key, legend } in sections"
        :key="key"
        :type="active === key ? 'primary' : 'text'"
        :aria-pressed="active === key"
        @click="active = key"
        >{{ t(legend) }} · {{ parameterRows(key).length }}</Button
      >
      <Button
        v-if="bodyAllowed"
        :type="active === 'body' ? 'primary' : 'text'"
        :aria-pressed="active === 'body'"
        @click="active = 'body'"
        >{{ ui('请求体', 'Body') }}</Button
      >
    </div>
    <template v-if="!bodyOnly">
      <fieldset
        v-for="{ key, legend, name, add: addParameter } in sections"
        :key="key"
        v-show="active === key"
        :aria-label="t(legend)"
        :data-section="key"
      >
        <p
          v-if="key === 'path'"
          class="muted"
        >
          {{
            ui(
              '路径参数均为必填。请在路径中添加或删除 {参数名}。',
              'All path parameters are required. Edit {name} in the path to add or remove parameters.',
            )
          }}
        </p>
        <div
          v-if="parameterRows(key).length"
          class="rows"
        >
          <div
            class="header"
            :class="{ path: key === 'path' }"
          >
            <span>{{ t('common.name') }}</span
            ><span>{{ t('common.type') }}</span
            ><span v-if="key !== 'path'">{{ t('common.required') }}</span
            ><span>{{ t('common.description') }}</span
            ><span>{{ t('common.actions') }}</span>
          </div>
          <div
            v-for="record in parameterRows(key)"
            :key="record.id"
            :data-parameter-key="record.id"
          >
            <SchemaEditor
              v-model:selected="selected"
              parameter
              :path="key === 'path'"
              :label="record.name"
              :schema="record.parameter.schema"
              :types="key === 'query' ? queryTypes : scalars"
              :can-be-null="false"
            >
              <template #name>
                <code v-if="key === 'path'">{{ record.name }}</code>
                <Input
                  v-else
                  size="small"
                  :model-value="draftNames[record.id] ?? record.name"
                  :placeholder="t('requestEditor.parameterNameExample')"
                  :input-attrs="{ 'aria-label': t(name, { title }), required: true }"
                  @input="(_, event) => change(key, record.name, record.id, event)"
                  @change="(_, event) => change(key, record.name, record.id, event, true)"
                />
              </template>
              <template #required>
                <Checkbox
                  :model-value="record.parameter.required"
                  :aria-label="
                    t('requestEditor.requiredFor', {
                      title,
                      location: t(legend),
                      name: record.name,
                    })
                  "
                  @change="
                    (value) =>
                      requireParameter(key, record.name, record.parameter, record.id, !!value)
                  "
                />
              </template>
              <template #defaultValue>
                <JSONValue
                  v-if="publicInput && !record.parameter.required"
                  v-model="record.parameter.default"
                  :label="t('requestEditor.defaultValueJson')"
                />
              </template>
              <template #actions>
                <Button
                  v-if="key !== 'path'"
                  type="text"
                  size="mini"
                  :aria-label="
                    t('requestEditor.removeParameterFor', {
                      title,
                      location: t(legend),
                      name: record.name,
                    })
                  "
                  :title="t('requestEditor.removeParameter')"
                  @click="removeParameter(key, record.name, record.parameter, record.id, $event)"
                  ><template #icon><IconDelete /></template
                ></Button>
              </template>
            </SchemaEditor>
          </div>
        </div>
        <Button
          v-if="key !== 'path'"
          size="small"
          @click="add(key)"
          >＋ {{ t(addParameter) }}</Button
        >
      </fieldset>
    </template>
    <fieldset
      ref="bodyContainer"
      data-section="body"
      v-if="bodyAllowed"
      v-show="bodyOnly || active === 'body'"
    >
      <div class="body-options">
        <strong v-if="webhook">JSON · {{ t('requestEditor.requireBody') }}</strong>
        <template v-else>
          <div class="control-field">
            {{ t('raw.format')
            }}<Select
              :model-value="spec.format"
              :aria-label="title + ' ' + t('raw.format')"
              :options="[
                { value: 'none', label: t('raw.none') },
                { value: 'json', label: t('raw.contract') },
                { value: 'raw', label: t('raw.pass') },
              ]"
              @change="emit('format', $event as RequestSpec['format'], true)"
            />
          </div>
          <Checkbox
            v-if="spec.body"
            :model-value="!!spec.body_required"
            @change="(value) => requireBody(!!value)"
            >{{ t('requestEditor.requireBody') }}</Checkbox
          >
          <Button
            v-else-if="spec.format === 'json' && bodyAllowed"
            @click="emit('format', 'json', true)"
            >{{ t('requestEditor.defineBodySchema') }}</Button
          >
        </template>
      </div>
      <RawBodyEditor
        v-if="spec.format === 'raw' && spec.raw"
        :spec="spec.raw"
      />
      <SchemaEditor
        v-if="spec.body"
        v-model:selected="selected"
        :schema="spec.body"
        :label="ui('请求体', 'Body')"
        :public-body="publicInput"
        :optional-public-body="publicInput && !spec.body_required"
      />
    </fieldset>
  </div>
  <Modal
    v-if="pending"
    :title="t('requestEditor.discardTitle')"
    :submit="t('requestEditor.discardConfirm')"
    :busy="false"
    @close="pending = undefined"
    @submit="confirmChange"
  >
    <p v-if="pending.kind === 'requireBody'">{{ t('requestEditor.requireBodyWarning') }}</p>
    <p v-else>
      {{
        t(
          pending.kind === 'remove'
            ? 'requestEditor.removeWarning'
            : 'requestEditor.requireWarning',
          { name: pending.name },
        )
      }}
    </p>
  </Modal>
</template>

<style scoped>
.request-editor {
  container: request / inline-size;
  display: grid;
  gap: 14px;
  grid-template-columns: minmax(0, 1fr);
}
.request-editor > fieldset {
  border: 0;
  padding: 0;
  margin: 0;
  min-width: 0;
}
.tabs,
.body-options {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  align-items: center;
}
.body-options {
  margin-bottom: 16px;
}
.body-options .format-select {
  display: flex;
  align-items: center;
  gap: 12px;
  white-space: nowrap;
}
.body-options :deep(.arco-select) {
  width: 200px;
}
.rows {
  overflow-x: auto;
  margin-bottom: 10px;
}
.rows > div {
  min-width: 680px;
}
.header {
  display: grid;
  grid-template-columns: minmax(155px, 1fr) 136px 84px minmax(118px, 1.2fr) 120px;
  gap: 8px;
  align-items: center;
  min-height: 36px;
  font-size: 13px;
  color: var(--color-text-2);
  background: var(--color-fill-1);
  padding: 4px 8px;
}
.header.path {
  grid-template-columns: minmax(155px, 1.2fr) 118px minmax(118px, 1fr) 172px;
}
@container request (min-width:1100px) {
  .rows:has(.schema-editor .active) {
    padding-right: 390px;
  }
}
.header span:last-child,
.header:not(.path) span:nth-child(3) {
  text-align: center;
}
</style>
