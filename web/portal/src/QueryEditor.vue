<script setup lang="ts">
import { RadioGroup, Radio, Button, Input, Checkbox } from '@arco-design/web-vue'
import { IconClose } from '@arco-design/web-vue/es/icon'
import { ref, watch } from 'vue'
import type { Parameter } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
const props = defineProps<{ fields?: Record<string, Parameter> }>()
const query = defineModel<string>({ required: true })
const mode = ref('table')
let id = 0
function parse(value: string) {
  const rows = Array.from(new URLSearchParams(value), ([name, value]) => ({
    name,
    value,
    enabled: true,
    id: ++id,
    declared: false,
  }))
  for (const name of Object.keys(props.fields ?? {})) {
    const match = rows.find((row) => row.name === name)
    if (match) match.declared = true
    else
      rows.push({
        name,
        value: '',
        enabled: !!props.fields?.[name]?.required,
        id: ++id,
        declared: true,
      })
  }
  return rows
}
const rows = ref(parse(query.value))
let last = query.value
watch([query, () => props.fields], ([value, fields], [, oldFields]) => {
  if (value !== last || fields !== oldFields) rows.value = parse(value)
  last = value
})
function remove(index: number) {
  rows.value.splice(index, 1)
  sync()
}
function sync() {
  const params = new URLSearchParams()
  for (const row of rows.value) if (row.enabled && row.name) params.append(row.name, row.value)
  last = params.toString()
  query.value = last
}
</script>
<template>
  <div class="query-editor">
    <div class="query-heading">
      <span>{{ t('debugPanel.queryParameters') }}</span>
      <RadioGroup
        v-model="mode"
        type="button"
        size="small"
        :aria-label="t('debugPanel.queryParameters')"
      >
        <Radio value="table">{{ t('query.table') }}</Radio
        ><Radio value="raw">{{ t('query.raw') }}</Radio>
      </RadioGroup>
    </div>
    <Input
      v-if="mode === 'raw'"
      v-model="query"
      placeholder="key=value&limit=10"
      :input-attrs="{ 'aria-label': t('debugPanel.queryParameters') }"
    />
    <template v-else>
      <div
        v-for="(row, i) in rows"
        :key="row.id"
        class="query-row"
      >
        <Checkbox
          v-model="row.enabled"
          :aria-label="t('debugPanel.queryParameters') + ' ' + row.name"
          :disabled="!!fields?.[row.name]?.required && row.declared"
          @change="sync"
        />
        <Input
          v-model="row.name"
          :readonly="row.declared"
          :placeholder="t('common.name')"
          :input-attrs="{ 'aria-label': t('common.name') }"
          @input="sync"
        />
        <Input
          v-model="row.value"
          :disabled="!row.enabled"
          :placeholder="
            [
              fields?.[row.name]?.schema?.type || t('projectionEditor.value'),
              fields?.[row.name]?.required ? t('common.required') : '',
            ].join(' ')
          "
          :input-attrs="{ 'aria-label': row.name || t('projectionEditor.value') }"
          @input="sync"
        />
        <Button
          v-if="!row.declared"
          type="text"
          @click="remove(i)"
          :aria-label="t('common.remove')"
          ><IconClose
        /></Button>
      </div>
      <Button
        type="text"
        @click="rows.push({ id: ++id, name: '', value: '', enabled: true, declared: false })"
        >+ {{ t('requestEditor.addQuery') }}</Button
      >
    </template>
  </div>
</template>
<style scoped>
.query-editor {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  margin-bottom: 16px;
}
.query-heading {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.query-editor > button {
  justify-self: start;
}
.query-row {
  display: grid;
  align-items: center;
  grid-template-columns: auto minmax(0, 1fr) minmax(0, 1.4fr) 32px;
  gap: 8px;
}
</style>
