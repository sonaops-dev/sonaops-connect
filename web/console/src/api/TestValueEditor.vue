<script setup lang="ts">
import { computed, useId } from 'vue'
import { Button, Checkbox, Input, InputNumber, Select } from '@arco-design/web-vue'
import type { Schema } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { objectValue, sampleValue, schemaKind } from './testSchemaTools'

const props = defineProps<{
  schema: Schema
  label: string
  required?: boolean
  disabled?: boolean
  initialValue?: unknown
}>()
const value = defineModel<unknown>()
const uid = useId()
const field = computed(() => 'test-value-' + uid)
const kind = computed(() => schemaKind(props.schema))
const present = computed(() => value.value !== undefined)
const object = computed(() => (objectValue(value.value) ? value.value : {}))
const array = computed(() => (Array.isArray(value.value) ? value.value : []))
const enumOptions = computed(() =>
  (props.schema.enum ?? []).map((item, index) => ({
    label:
      item === true
        ? t('testRequest.yes')
        : item === false
          ? t('testRequest.no')
          : JSON.stringify(item),
    value: index,
  })),
)
const enumIndex = computed(() => {
  const found = (props.schema.enum ?? []).findIndex(
    (item) => JSON.stringify(item) === JSON.stringify(value.value),
  )
  return found < 0 ? undefined : found
})
function seed() {
  return props.initialValue ?? sampleValue(props.schema)
}

function toggle(enabled: boolean) {
  value.value = enabled ? seed() : undefined
}

function setObject(key: string, entry: unknown) {
  const next = { ...object.value }
  if (entry !== undefined) {
    value.value = { ...next, [key]: entry }
    return
  }
  delete next[key]
  value.value = next
}

function setArray(index: number, entry: unknown) {
  const next = [...array.value]
  next[index] = entry
  value.value = next
}

function removeItem(index: number) {
  value.value = array.value.filter((_entry, position) => position !== index)
}
</script>

<template>
  <div class="test-value">
    <Checkbox
      v-if="!required && !schema.reference"
      :model-value="present"
      :disabled="disabled"
      @change="(checked) => toggle(!!checked)"
    >
      {{ t('testRequest.includeField', { field: label }) }}
    </Checkbox>

    <template v-if="required || present || schema.reference">
      <label
        v-if="required || schema.reference"
        :for="field"
        >{{ label }}</label
      >
      <small v-if="schema.description">{{ schema.description }}</small>

      <template v-if="schema.reference">
        <pre
          v-if="value !== undefined"
          class="code-block"
          >{{ JSON.stringify(value, null, 2) }}</pre
        >
        <small class="muted">{{ t('testRequest.unresolvedSchema') }}</small>
      </template>

      <template v-else>
        <Checkbox
          v-if="Array.isArray(schema.type) && !enumOptions.length"
          :model-value="value === null"
          :disabled="disabled"
          @change="(checked) => (value = checked ? null : seed())"
        >
          {{ t('testRequest.useNull') }}
        </Checkbox>
        <template v-if="value !== null || enumOptions.length">
          <Select
            v-if="enumOptions.length"
            :model-value="enumIndex"
            :disabled="disabled"
            :options="enumOptions"
            :aria-label="label"
            :placeholder="t('forms.enterValue', { field: label })"
            @change="(index) => (value = schema.enum?.[Number(index)])"
          />
          <fieldset
            v-else-if="kind === 'object'"
            class="value-children"
          >
            <legend class="visually-hidden">{{ label }}</legend>
            <TestValueEditor
              v-for="(child, name) in schema.properties"
              :key="name"
              :label="String(name)"
              :schema="child"
              :model-value="Object.hasOwn(object, name) ? object[name] : undefined"
              :required="schema.required?.includes(String(name))"
              :disabled="disabled"
              @update:model-value="setObject(String(name), $event)"
            />
            <Button
              v-if="value === undefined && !schema.required?.length"
              :disabled="disabled"
              size="small"
              @click="value = {}"
            >
              {{ t('testRequest.useEmptyObject') }}
            </Button>
          </fieldset>
          <fieldset
            v-else-if="kind === 'array' && schema.items"
            class="value-children"
          >
            <legend class="visually-hidden">{{ label }}</legend>
            <div
              v-for="(entry, index) in array"
              :key="index"
              class="array-entry"
            >
              <TestValueEditor
                :schema="schema.items"
                :label="t('testRequest.arrayItem', { number: index + 1 })"
                :model-value="entry"
                :disabled="disabled"
                required
                @update:model-value="setArray(index, $event)"
              />
              <Button
                :disabled="disabled"
                :aria-label="t('testRequest.removeItem', { number: index + 1 })"
                size="small"
                @click="removeItem(index)"
              >
                {{ t('common.remove') }}
              </Button>
            </div>
            <Button
              :disabled="disabled || array.length >= (schema.maxItems ?? 256)"
              size="small"
              @click="value = [...array, sampleValue(schema.items)]"
            >
              {{ t('testRequest.addItem') }}
            </Button>
            <Button
              v-if="value === undefined && !schema.minItems"
              :disabled="disabled"
              size="small"
              @click="value = []"
            >
              {{ t('testRequest.useEmptyArray') }}
            </Button>
          </fieldset>
          <Select
            v-else-if="kind === 'boolean'"
            :model-value="typeof value === 'boolean' ? Number(value) : undefined"
            :aria-label="label"
            :disabled="disabled"
            :options="[
              { value: 1, label: t('testRequest.yes') },
              { value: 0, label: t('testRequest.no') },
            ]"
            :placeholder="t('forms.enterValue', { field: label })"
            @change="(selected) => (value = Number(selected) === 1)"
          />
          <InputNumber
            v-else-if="kind === 'integer' || kind === 'number'"
            :model-value="typeof value === 'number' ? value : undefined"
            :input-attrs="{ id: field, 'aria-label': label }"
            :disabled="disabled"
            :precision="kind === 'integer' ? 0 : undefined"
            :placeholder="t('forms.enterNumber')"
            @update:model-value="(entry) => (value = entry ?? undefined)"
          />
          <Button
            v-else-if="kind === 'null'"
            :disabled="disabled"
            @click="value = null"
          >
            {{ t('testRequest.useNull') }}
          </Button>
          <Input
            v-else
            :model-value="typeof value === 'string' ? value : ''"
            :input-attrs="{ id: field, 'aria-label': label }"
            :disabled="disabled"
            :placeholder="t('forms.enterText')"
            @update:model-value="(text) => (value = text)"
          />
        </template>
      </template>
    </template>
  </div>
</template>

<style scoped>
.test-value {
  display: grid;
  gap: 6px;
  min-width: 0;
}

.value-children {
  border: 0;
  border-inline-start: 1px solid var(--color-border-2);
  display: grid;
  gap: 12px;
  min-width: 0;
  padding: 0 0 0 12px;
  margin: 0;
}

.array-entry {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 8px;
  align-items: start;
}

.value-children > button {
  justify-self: start;
}
</style>
