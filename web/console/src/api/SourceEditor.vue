<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import type { Source } from '../../../shared/src/api'
import ConversionEditor from './ConversionEditor.vue'
import JSONValue from './JSONValue.vue'

const props = defineProps<{ source: Source; part?: boolean; fieldList?: string }>()
const kinds: { id: Source['kind']; label: string }[] = [
  { id: 'public', label: 'Public request field' },
  { id: 'fixed', label: 'Fixed JSON value' },
  { id: 'context', label: 'Request context' },
  { id: 'credential', label: 'Upstream identity' },
  { id: 'concat', label: 'Concatenate' },
]
const context = ['application_id', 'developer_id', 'api_id', 'request_id', 'client_ip']

function switchKind(event: Event) {
  const kind = (event.target as HTMLSelectElement).value as Source['kind']
  delete props.source.ref
  delete props.source.value
  delete props.source.parts
  delete props.source.conversion
  props.source.kind = kind
  if (kind === 'fixed') props.source.value = ''
  if (kind === 'context') props.source.ref = context[0]
  if (kind === 'credential') props.source.ref = 'upstream_identity'
  if (kind === 'concat') props.source.parts = [{ kind: 'public' }, { kind: 'fixed', value: '' }]
}
</script>

<template>
  <div class="source-editor">
    <div class="form-grid">
      <label>
        Source
        <select :value="source.kind" aria-label="Binding source kind" @change="switchKind">
          <option v-for="kind in kinds.filter((kind) => !part || !['credential', 'concat'].includes(kind.id))" :key="kind.id" :value="kind.id">{{ kind.label }}</option>
        </select>
      </label>
      <label v-if="source.kind === 'public'">Public field<input v-model.trim="source.ref" :list="fieldList" aria-label="Binding source field" placeholder="query.id" required /></label>
      <JSONValue v-if="source.kind === 'fixed'" v-model="source.value" label="Fixed value (JSON)" :fallback="null" />
      <label v-if="source.kind === 'context'">
        Context value
        <select v-model="source.ref" required>
          <option v-for="field in context" :key="field" :value="field">{{ field }}</option>
        </select>
      </label>
      <p v-if="source.kind === 'credential'" class="muted">Bind the upstream identity to an allowed upstream header.</p>
      <ConversionEditor v-if="source.kind !== 'credential'" v-model="source.conversion" label="Source conversion" />
    </div>
    <div v-if="source.kind === 'concat' && source.parts" class="source-editor">
      <fieldset v-for="(item, index) in source.parts" :key="index">
        <legend>Part {{ index + 1 }}</legend>
        <SourceEditor :source="item" :field-list="fieldList" part />
        <Button type="text" status="danger" @click="source.parts.splice(index, 1)">Remove part</Button>
      </fieldset>
      <Button size="small" @click="source.parts.push({ kind: 'fixed', value: '' })">Add part</Button>
    </div>
  </div>
</template>

<style scoped>
.source-editor {
  display: grid;
  gap: 10px;
}
</style>
