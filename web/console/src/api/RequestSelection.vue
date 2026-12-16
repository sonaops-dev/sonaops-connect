<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { Checkbox } from '@arco-design/web-vue'
import { computed } from 'vue'
import type { APIRoute, RequestSpec, Schema } from '../../../shared/src/api'
import { requestPaths } from './editor'

const props = defineProps<{
  route: APIRoute
  candidate: { request: RequestSpec; bindings: APIRoute['bindings'] }
}>()
const locationKeys = { path: 'path', query: 'query', header: 'headers' } as const
const fields = computed(() => requestPaths(props.candidate.request))
const declared = computed(() => new Set(requestPaths(props.route.public_request)))
const selected = computed(() => fields.value.filter((field) => declared.value.has(field)))

function hasPublicSource(source: APIRoute['bindings'][number]['source'], field: string): boolean {
  return source.kind === 'public' ? source.ref === field : (source.parts?.some((part) => hasPublicSource(part, field)) ?? false)
}

function updateBody(
  current: Schema | undefined, original: Schema, parts: string[], include: boolean,
): Schema | undefined {
  const [name, ...rest] = parts
  if (!name) return include ? JSON.parse(JSON.stringify(original)) : undefined
  const child = original.properties?.[name]
  if (!child) return current
  const updated = updateBody(current?.properties?.[name], child, rest, include)
  const properties = { ...current?.properties }
  if (updated) properties[name] = updated
  else delete properties[name]
  if (!Object.keys(properties).length) return undefined

  const schema = { ...original, default: undefined, ...current, properties }
  const required = (current?.required ?? []).filter((key) => key !== name)
  if (updated && original.required?.includes(name)) required.push(name)
  return { ...schema, required }
}

function toggle(field: string, include: boolean) {
  const [location, ...parts] = field.split('.')
  const request = props.route.public_request
  const original = props.candidate.request
  if (location === 'body' && original.body) {
    const firstField = !request.body
    request.body = updateBody(request.body, original.body, parts, include)
    request.format = request.body ? 'json' : 'none'
    if (!request.body) delete request.body_required
    else if (firstField) request.body_required = original.body_required
  } else {
    const key = locationKeys[location as keyof typeof locationKeys]
    const name = parts.join('.')
    const parameter = original[key]?.[name]
    if (!parameter) return
    const parameters = { ...request[key] }
    if (include) parameters[name] = JSON.parse(JSON.stringify(parameter))
    else delete parameters[name]
    request[key] = parameters
  }

  if (!include) {
    props.route.bindings = props.route.bindings.filter(({ source }) => !hasPublicSource(source, field))
    return
  }
  const targets = new Set(props.route.bindings.map(({ target }) => target))
  for (const binding of props.candidate.bindings) {
    if (hasPublicSource(binding.source, field) && !targets.has(binding.target)) {
      props.route.bindings.push(JSON.parse(JSON.stringify(binding)))
    }
  }
}
</script>

<template>
  <div v-if="fields.length" class="selection">
    <fieldset>
      <legend>{{ t('requestSelection.importedRequestFields') }}</legend>
      <Checkbox v-for="field in fields" :key="field" class="field-option" :model-value="declared.has(field)" :aria-label="t('requestSelection.include', { field })" @change="value => toggle(field, !!value)"><code>{{ field }}</code></Checkbox>
    </fieldset>
    <fieldset>
      <legend>{{ t('requestSelection.publicRequestFieldsFromImport') }}</legend>
      <p v-if="!selected.length">{{ t('requestSelection.chooseTheRequestFieldsThatCallersMaySend') }}</p>
      <ul v-else>
        <li v-for="field in selected" :key="field"><code>{{ field }}</code></li>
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
.field-option {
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
