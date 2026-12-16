<script setup lang="ts">
import type { Expression, Schema } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { Button, Input, Select, Textarea } from '@arco-design/web-vue'
const expression = defineModel<Expression>({ required: true })
function add() {
  let n = 1
  while (expression.value.inputs['value' + n]) n++
  expression.value.inputs['value' + n] = { ref: '', schema: { type: 'string' } }
}
function rename(key: string, event: Event) {
  const name = (event.target as HTMLInputElement).value.trim()
  if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name) || (name !== key && expression.value.inputs[name])) return
  expression.value.inputs = Object.fromEntries(Object.entries(expression.value.inputs).map(([k,v])=>[k===key?name:k,v]))
}
</script>
<template>
  <fieldset class="expression-editor">
    <legend>CEL</legend>
    <label>{{ t('expression.code') }}<Textarea v-model="expression.code" placeholder="pageSize * (page - 1)" :textarea-attrs="{spellcheck:false}" /></label>
    <p class="muted">{{ t('expression.help') }}</p>
    <div v-for="(input, alias) in expression.inputs" :key="alias" class="form-grid">
      <label>{{ t('expression.alias') }}<Input :model-value="alias" @change="value => rename(alias, {target:{value}} as unknown as Event)" /></label>
      <label>{{ t('expression.field') }}<Input v-model="input.ref" placeholder="body.page" /></label>
      <Select v-model="input.schema.type" :options="['string','integer','number','boolean']" :aria-label="t('expression.type')" />
      <Button status="danger" type="text" @click="delete expression.inputs[alias]">{{ t('common.remove') }}</Button>
    </div>
    <Button @click="add">{{ t('expression.add') }}</Button>
  </fieldset>
</template>
<style scoped>.expression-editor {display:grid;gap:10px}</style>
