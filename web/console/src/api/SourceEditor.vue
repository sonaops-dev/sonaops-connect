<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../../shared/src/locale'
import { Button, Input, Select } from '@arco-design/web-vue'
import type { Source } from '../../../shared/src/api'
import ExpressionEditor from './ExpressionEditor.vue'
import ConversionEditor from './ConversionEditor.vue'
import JSONValue from './JSONValue.vue'

const props = defineProps<{ source: Source; part?: boolean; fieldList?: string }>()
const kinds = computed<{ id: Source['kind']; label: string }[]>(() => [
  { id: 'public', label: t('sourceEditor.publicRequestField') },
  { id: 'fixed', label: t('sourceEditor.fixedJsonValue') },
  { id: 'context', label: t('sourceEditor.requestContext') },
  { id: 'credential', label: t('sourceEditor.upstreamIdentity') },
  { id: 'concat', label: t('sourceEditor.concatenate') },
  { id: 'expression', label: 'CEL' },
])
const context = ['application_id', 'developer_id', 'api_id', 'request_id', 'client_ip']

function switchKind(kind: Source['kind']) {
  delete props.source.expression
  delete props.source.ref
  delete props.source.value
  delete props.source.parts
  delete props.source.conversion
  props.source.kind = kind
  if (kind === 'expression') props.source.expression = {code:'',inputs:{}}
  if (kind === 'fixed') props.source.value = ''
  if (kind === 'context') props.source.ref = context[0]
  if (kind === 'credential') props.source.ref = 'upstream_identity'
  if (kind === 'concat') props.source.parts = [{ kind: 'public' }, { kind: 'fixed', value: '' }]
}
</script>

<template>
  <div class="source-editor">
    <div class="form-grid">
      <div style="display: grid; gap: 6px; font-size: 13px"><span>{{ t('sourceEditor.source') }}</span><Select :model-value="source.kind" :aria-label="t('sourceEditor.bindingSourceKind')" :options="kinds.filter(kind => !part || !['credential', 'concat'].includes(kind.id)).map(kind => ({label: kind.label, value: kind.id}))" @change="value => switchKind(value as Source['kind'])" /></div>
      <label v-if="source.kind === 'public'">{{ t('sourceEditor.publicField') }}<Input v-model.trim="source.ref" :input-attrs="{ list: fieldList, 'aria-label': t('sourceEditor.bindingSourceField'), required: true }" placeholder="query.id" /></label>
      <JSONValue v-if="source.kind === 'fixed'" v-model="source.value" :label="t('sourceEditor.fixedValueJson')" :fallback="null" />
      <div v-if="source.kind === 'context'" style="display: grid; gap: 6px; font-size: 13px"><span>{{ t('sourceEditor.contextValue') }}</span><Select v-model="source.ref" :aria-label="t('sourceEditor.contextValue')" :placeholder="t('sourceEditor.selectAContextValue')" :options="context" /></div>
      <p v-if="source.kind === 'credential'" class="muted">{{ t('sourceEditor.bindTheUpstreamIdentityToAnAllowedUpstream') }}</p>
      <ExpressionEditor v-if="source.kind === 'expression' && source.expression" v-model="source.expression" />
      <ConversionEditor v-if="!['credential','expression'].includes(source.kind)" v-model="source.conversion" :label="t('sourceEditor.sourceConversion')" />
    </div>
    <div v-if="source.kind === 'concat' && source.parts" class="source-editor">
      <fieldset v-for="(item, index) in source.parts" :key="index">
        <legend>{{ t('sourceEditor.part') }} {{ index + 1 }}</legend>
        <SourceEditor :source="item" :field-list="fieldList" part />
        <Button type="text" status="danger" @click="source.parts.splice(index, 1)">{{ t('sourceEditor.removePart') }}</Button>
      </fieldset>
      <Button size="small" @click="source.parts.push({ kind: 'fixed', value: '' })">{{ t('sourceEditor.addPart') }}</Button>
    </div>
  </div>
</template>

<style scoped>
.source-editor {
  display: grid;
  gap: 10px;
}
</style>
