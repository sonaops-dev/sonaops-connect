<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { Checkbox } from '@arco-design/web-vue'
import { computed, ref } from 'vue'
import type { Projection, Schema } from '../../../shared/src/api'

interface ResponseFields {
  schema: Schema
  mapping: Projection
}

const props = defineProps<{ candidate: ResponseFields }>()
const emit = defineEmits<{ select: [fields: ResponseFields | undefined] }>()
const checked = ref<string[]>([])

function properties(schema: Schema) {
  return Object.entries(schema.properties ?? {})
}

function childPath(parent: string, name: string) {
  return parent ? parent + '.' + name : name
}

function schemaFields(schema: Schema, path = ''): { path: string; schema: Schema }[] {
  const children = properties(schema)
  if (children.length)
    return children.flatMap(([name, field]) => schemaFields(field, childPath(path, name)))
  if (schema.items) return schemaFields(schema.items, path + '[]')
  return [{ path, schema }]
}

const fields = computed(() => schemaFields(props.candidate.schema))
const selected = computed(() => fields.value.filter((field) => checked.value.includes(field.path)))

function filterFields(
  schema: Schema,
  mapping: Projection,
  path: string,
  included: Set<string>,
): ResponseFields | undefined {
  const children = properties(schema)
  if (children.length) {
    const valid = children.flatMap(([name, child]) => {
      const projected = mapping.properties?.[name]
      const selected = projected && filterFields(child, projected, childPath(path, name), included)
      return selected ? [{ name, ...selected }] : []
    })
    if (!valid.length) return
    const names = new Set(valid.map(({ name }) => name))
    return {
      schema: {
        ...schema,
        properties: Object.fromEntries(valid.map((field) => [field.name, field.schema])),
        required: schema.required?.filter((name) => names.has(name)),
      },
      mapping: {
        ...mapping,
        properties: Object.fromEntries(valid.map((field) => [field.name, field.mapping])),
      },
    }
  }
  if (schema.items && mapping.items) {
    const items = filterFields(schema.items, mapping.items, path + '[]', included)
    return (
      items && {
        schema: { ...schema, items: items.schema },
        mapping: { ...mapping, items: items.mapping },
      }
    )
  }
  return included.has(path) ? { schema, mapping } : undefined
}

function toggle(path: string, checkedValue: boolean) {
  const included = new Set(checked.value)
  if (checkedValue) included.add(path)
  else included.delete(path)
  checked.value = [...included]
  const { schema, mapping } = props.candidate
  const projection = filterFields(schema, mapping, '', included)
  emit('select', projection && JSON.parse(JSON.stringify(projection)))
}
</script>

<template>
  <div class="selection">
    <fieldset>
      <legend>{{ t('responseSelection.importedServiceResponseFields') }}</legend>
      <Checkbox
        v-for="field in fields"
        :key="field.path"
        class="field-option"
        :model-value="checked.includes(field.path)"
        :aria-label="
          t('responseSelection.expose', {
            field: field.path || t('responseSelection.rootResponse'),
          })
        "
        @change="(value) => toggle(field.path, !!value)"
        ><code>{{ field.path || '$' }}</code></Checkbox
      >
    </fieldset>
    <fieldset>
      <legend>{{ t('responseSelection.publicResponseData') }}</legend>
      <p v-if="!selected.length">
        {{ t('responseSelection.noImportedFieldsSelectedSuccessReturnsANull') }}
      </p>
      <ul v-else>
        <li
          v-for="field in selected"
          :key="field.path"
        >
          <code>{{
            field.path.startsWith('[')
              ? 'data' + field.path
              : field.path
                ? 'data.' + field.path
                : 'data'
          }}</code>
          <small>{{
            Array.isArray(field.schema.type) ? field.schema.type.join(' | ') : field.schema.type
          }}</small>
        </li>
      </ul>
    </fieldset>
  </div>
</template>

<style scoped>
.selection {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.field-option,
.selection li {
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 8px;
  padding-block: 4px;
}
.selection code {
  overflow-wrap: anywhere;
}
.selection ul {
  list-style: none;
  padding: 0;
  margin: 0;
}
@media (max-width: 640px) {
  .selection {
    grid-template-columns: 1fr;
  }
}
</style>
