<script setup lang="ts">
import { t } from '../../shared/src/locale'
import RemoteAPISelect from '../../shared/src/RemoteAPISelect.vue'
import { admin, type APIListItem } from './consoleAPI'

const selected = defineModel<string>({ required: true })
function load(search: string, cursor?: string) {
  const params = new URLSearchParams({ search })
  if (cursor) params.set('cursor', cursor)
  return admin.apiPage(params)
}
const lookup = (id: string) => admin.get<APIListItem>('apis/' + id)
</script>

<template>
  <RemoteAPISelect
    v-model="selected"
    :label="t('operators.resource')"
    :load="load"
    :lookup="lookup"
  />
</template>
