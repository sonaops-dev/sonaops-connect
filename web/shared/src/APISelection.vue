<script setup lang="ts">
import { t } from './locale'
import { computed, ref } from 'vue'
import { Checkbox, CheckboxGroup, Input, Select, Button } from '@arco-design/web-vue'
import type { APIIdentity } from './api'

const props = defineProps<{
  apis: APIIdentity[]
  legend: string
  empty: string
  disabled?: boolean
}>()
const selection = defineModel<string[]>({ required: true })
const filter = ref('')
const group = ref('')
const upstream = ref('')
const groups = computed(() => [
  ...new Map(
    props.apis
      .filter((a) => a.group_id)
      .map((a) => [a.group_id, { value: a.group_id, label: a.group || a.group_id }]),
  ).values(),
])
const upstreams = computed(() => [
  ...new Map(
    props.apis
      .filter((a) => a.upstream_id)
      .map((a) => [a.upstream_id!, { value: a.upstream_id!, label: a.upstream || a.upstream_id! }]),
  ).values(),
])
function selectVisible(include: boolean) {
  const ids = new Set(options.value.map((a) => a.id))
  selection.value = include
    ? [...new Set([...selection.value, ...ids])]
    : selection.value.filter((id) => !ids.has(id))
}
const options = computed(() => {
  const search = filter.value.toLowerCase().trim()
  const available = props.apis.flatMap((api) =>
    api.id &&
    (!group.value || api.group_id === group.value) &&
    (!upstream.value || api.upstream_id === upstream.value)
      ? [{ id: api.id, name: api.name, path: api.method + ' ' + api.path, unavailable: false }]
      : [],
  )
  const listed = new Set(props.apis.map((api) => api.id))
  const retained = selection.value
    .filter((id) => !listed.has(id))
    .map((id) => ({ id, name: t('apiSelection.unavailableApi'), path: id, unavailable: true }))
  return [...available, ...retained].filter((api) =>
    (api.name + ' ' + api.path).toLowerCase().includes(search),
  )
})
</script>

<template>
  <fieldset class="api-selection">
    <legend>{{ legend }}</legend>
    <label v-if="apis.length > 5"
      >{{ t('apiSelection.filterApis')
      }}<Input
        v-model="filter"
        :disabled="disabled"
        :placeholder="t('apiSelection.searchByApiNameOrPath')"
        allow-clear
    /></label>
    <div class="form-grid">
      <Select
        v-if="groups.length"
        v-model="group"
        :disabled="disabled"
        allow-clear
        :placeholder="t('selection.group')"
        :options="groups"
        :aria-label="t('selection.group')"
      />
      <Select
        v-if="upstreams.length"
        v-model="upstream"
        :disabled="disabled"
        allow-clear
        :placeholder="t('selection.upstream')"
        :options="upstreams"
        :aria-label="t('selection.upstream')"
      />
    </div>
    <div class="action-row">
      <Button
        size="small"
        :disabled="disabled"
        @click="selectVisible(true)"
        >{{ t('selection.addVisible') }}</Button
      >
      <Button
        size="small"
        :disabled="disabled"
        @click="selectVisible(false)"
        >{{ t('selection.removeVisible') }}</Button
      >
      <span role="status">{{ t('selection.count') }} {{ selection.length }}</span>
    </div>
    <CheckboxGroup
      v-if="options.length"
      v-model="selection"
      :disabled="disabled"
      class="api-options"
    >
      <Checkbox
        v-for="api in options"
        :key="api.id"
        :value="api.id"
        :aria-label="
          api.unavailable ? `${api.name} ${api.path}` : `${api.name} ${api.path} (${api.id})`
        "
        class="api-option"
      >
        <span
          >{{ api.name }} <small>{{ api.path }}</small></span
        >
      </Checkbox>
    </CheckboxGroup>
    <small v-else>{{
      filter || group || upstream ? t('apiSelection.noMatchingApis') : empty
    }}</small>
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
.api-option:has(:deep(input:focus-visible)) {
  outline: 2px solid var(--api-selection-focus, #006a70);
  outline-offset: 2px;
  border-radius: 4px;
}
:global(body[arco-theme='dark']) {
  --api-selection-focus: #9de0d8;
}
.api-option small {
  margin-inline-start: 4px;
  overflow-wrap: anywhere;
}
</style>
