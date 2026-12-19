<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button, Radio, RadioGroup, Textarea } from '@arco-design/web-vue'
import type { RequestSpec, Schema } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import TestValueEditor from './TestValueEditor.vue'
import { useTestSchemaCatalog } from './testSchemaCatalog'
import {
  fillRequestExample,
  fromWireValue,
  locations,
  objectValue,
  parameterName,
  parseTestInput,
  toWireValue,
  validateTestInput,
  type Location,
  type TestInput,
} from './testSchemaTools'

const props = defineProps<{
  request: RequestSpec
  disabled?: boolean
  schemaCatalog?: Map<string, Schema>
}>()
const authored = defineModel<string | null>({ required: true })
const view = ref<'form' | 'json'>('form')
const error = ref('')
const resolve = useTestSchemaCatalog(
  () => [
    ...locations.flatMap((location) =>
      Object.values(props.request[location] ?? {}).map((item) => item.schema),
    ),
    ...(props.request.body ? [props.request.body] : []),
  ],
  () => props.schemaCatalog,
)
const request = computed<RequestSpec>(() => ({
  ...props.request,
  ...Object.fromEntries(
    locations.map((location) => [
      location,
      Object.fromEntries(
        Object.entries(props.request[location] ?? {}).map(([name, field]) => [
          name,
          { ...field, schema: resolve(field.schema) },
        ]),
      ),
    ]),
  ),
  body: props.request.body ? resolve(props.request.body) : undefined,
}))
const example = computed(() => fillRequestExample(request.value, {}, true))
const usingExample = computed(
  () => authored.value === null && Object.keys(example.value).length > 0,
)
const input = computed(() => authored.value ?? JSON.stringify(example.value, null, 2))
const groups = computed(() =>
  [
    { key: 'path' as const, label: t('requestEditor.pathLegend') },
    { key: 'query' as const, label: t('requestEditor.queryLegend') },
    { key: 'headers' as const, label: t('requestEditor.headerLegend') },
  ].filter(({ key }) => Object.keys(request.value[key] ?? {}).length),
)
const hasFields = computed(() => !!groups.value.length || !!request.value.body)
const form = computed<TestInput>(() => {
  try {
    return parseTestInput(input.value)
  } catch {
    return {}
  }
})

function validate() {
  try {
    const parsed = parseTestInput(input.value)
    validateTestInput(request.value, parsed)
    error.value = ''
    return parsed
  } catch (issue) {
    error.value = (issue as Error).message
    throw issue
  }
}
defineExpose({ validate, requestText: input })

function changeView(next: string | number | boolean) {
  if (next === 'form') {
    try {
      parseTestInput(input.value)
    } catch (issue) {
      error.value = (issue as Error).message
      return
    }
  }
  view.value = next === 'json' ? 'json' : 'form'
  error.value = ''
}

function formValues(location: Location) {
  const value = form.value[location]
  return objectValue(value) ? value : {}
}

function parameterValue(location: Location, name: string, schema: Schema) {
  const values = formValues(location)
  const key = parameterName(location, values, name)
  return fromWireValue(schema, Object.hasOwn(values, key) ? values[key] : undefined)
}

function updateParameter(location: Location, name: string, value: unknown) {
  const values = { ...formValues(location) }
  const field = parameterName(location, values, name)
  const next = { ...form.value }
  if (value === undefined) delete values[field]
  if (value !== undefined) next[location] = { ...values, [field]: toWireValue(location, value) }
  else if (Object.keys(values).length) next[location] = values
  else delete next[location]
  update(JSON.stringify(next, null, 2))
}

function updateBody(value: unknown) {
  const next = { ...form.value }
  if (value === undefined) delete next.body
  else next.body = value
  update(JSON.stringify(next, null, 2))
}

const undo = ref<{ previous: string | null }>()
function resetRequest() {
  if (undo.value) {
    authored.value = undo.value.previous
    undo.value = undefined
  } else {
    undo.value = { previous: authored.value }
    authored.value = '{}'
  }
  error.value = ''
}
function update(text: string) {
  undo.value = undefined
  authored.value = text === JSON.stringify(example.value, null, 2) ? null : text
  error.value = ''
}

function fillExample() {
  try {
    update(JSON.stringify(fillRequestExample(request.value, parseTestInput(input.value)), null, 2))
  } catch (issue) {
    error.value = (issue as Error).message
  }
}
</script>

<template>
  <div class="request-test-editor">
    <div class="action-row request-tools">
      <RadioGroup
        :model-value="view"
        type="button"
        :disabled="disabled"
        @change="changeView"
      >
        <Radio value="form">{{ t('testRequest.form') }}</Radio>
        <Radio value="json">{{ t('testRequest.advancedJson') }}</Radio>
      </RadioGroup>
      <Button
        v-if="hasFields"
        :disabled="disabled"
        size="small"
        @click="fillExample"
      >
        {{ t('testRequest.fillMissing') }}
      </Button>
      <Button
        v-if="undo || input.trim() !== '{}'"
        :disabled="disabled"
        size="small"
        @click="resetRequest"
      >
        {{ t(undo ? 'testRequest.undo' : 'testRequest.reset') }}
      </Button>
    </div>

    <small
      v-if="usingExample"
      class="muted"
      >{{ t('testRequest.usingExample') }}</small
    >
    <template v-if="view === 'form'">
      <p
        v-if="request.format === 'json' && !request.body"
        class="muted"
      >
        {{ t('bodyMode.testJson') }}
      </p>
      <p
        v-else-if="!hasFields"
        class="muted"
      >
        {{ t('testRequest.noFields') }}
      </p>
      <fieldset
        v-for="group in groups"
        :key="group.key"
        class="request-fields"
      >
        <legend>{{ group.label }}</legend>
        <TestValueEditor
          v-for="(item, name) in request[group.key]"
          :key="name"
          :label="String(name)"
          :schema="item.schema"
          :initial-value="item.default"
          :required="item.required"
          :disabled="disabled"
          :model-value="parameterValue(group.key, String(name), item.schema)"
          @update:model-value="updateParameter(group.key, String(name), $event)"
        />
      </fieldset>
      <fieldset
        v-if="request.format === 'json' && request.body"
        class="request-fields"
      >
        <legend>{{ t('requestEditor.jsonBody') }}</legend>
        <TestValueEditor
          :schema="request.body"
          :label="t('testRequest.body')"
          :required="request.body_required"
          :disabled="disabled"
          :model-value="form.body"
          @update:model-value="updateBody"
        />
      </fieldset>
    </template>
    <label v-else>
      {{ t('testWorkbench.publicInputJson') }}
      <Textarea
        :model-value="input"
        :disabled="disabled"
        placeholder='{"path":{},"query":{},"headers":{}}'
        :textarea-attrs="{
          'aria-label': t('testWorkbench.publicInputJson'),
          rows: 6,
          spellcheck: false,
        }"
        @update:model-value="update"
      />
      <small>{{ t('testWorkbench.usePathQueryHeadersAndBodyKeysQuery') }}</small>
    </label>

    <p
      v-if="error"
      class="error-notice"
      role="alert"
    >
      {{ error }}
    </p>
  </div>
</template>

<style scoped>
.request-test-editor {
  min-width: 0;
  display: grid;
  gap: 12px;
}
.request-tools {
  flex-wrap: wrap;
}
.request-fields {
  display: grid;
  gap: 12px;
  margin: 0;
  min-width: 0;
  border: 1px solid var(--color-border-2);
  padding: 10px 12px 12px;
  border-radius: 4px;
}
.request-fields legend {
  padding: 0 4px;
}
</style>
