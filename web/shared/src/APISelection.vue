<script setup lang="ts">
import { t } from './locale'
import { computed, ref } from 'vue'
import { Checkbox, CheckboxGroup, Input } from '@arco-design/web-vue'
import type { APIIdentity } from './api'

const props = defineProps<{ apis: APIIdentity[]; legend: string; empty: string }>()
const selection = defineModel<string[]>({ required: true })
const filter = ref('')
const options = computed(() => {
  const search = filter.value.toLowerCase().trim()
  const available = props.apis.flatMap((api) =>
    api.id ? [{ id: api.id, name: api.name, path: api.method + ' ' + api.path }] : [],
  )
  const listed = new Set(available.map((api) => api.id))
  const retained = selection.value.filter((id) => !listed.has(id)).map((id) => ({ id, name: t('apiSelection.unavailableApi'), path: id }))
  return [...available, ...retained].filter((api) => (api.name + ' ' + api.path).toLowerCase().includes(search))
})
</script>

<template>
  <fieldset class="api-selection">
    <legend>{{ legend }}</legend>
    <label v-if="apis.length > 5">{{ t('apiSelection.filterApis') }}<Input v-model="filter" :placeholder="t('apiSelection.searchByApiNameOrPath')" allow-clear /></label>
    <CheckboxGroup v-if="options.length" v-model="selection" class="api-options">
      <Checkbox v-for="api in options" :key="api.id" :value="api.id" :aria-label="api.name" class="api-option">
        <span>{{ api.name }} <small>{{ api.path }}</small></span>
      </Checkbox>
    </CheckboxGroup>
    <small v-else>{{ filter ? t('apiSelection.noMatchingApis') : empty }}</small>
  </fieldset>
</template>

<style scoped>
.api-selection {
  display: grid;
  gap: 8px;
}
.api-options {
  max-height: 240px;
  overflow: auto;
}
.api-option {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-block: 4px;
}
.api-option input {
  width: auto;
  flex-shrink: 0;
}
.api-option small {
  margin-inline-start: 4px;
  overflow-wrap: anywhere;
}
</style>
