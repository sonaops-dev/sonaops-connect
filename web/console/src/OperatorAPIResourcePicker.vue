<script setup lang="ts">
import { t } from '../../shared/src/locale'
import RemoteAPISelect from '../../shared/src/RemoteAPISelect.vue'
import { admin } from './consoleAPI'

const selected = defineModel<string>({ required: true })
function load(search: string, cursor?: string) {
  return admin.apiPage({ search, cursor })
}
const lookup = async (id: string) => (await admin.apiPage({ selected_ids: [id] })).items[0]
</script>

<template>
  <RemoteAPISelect
    v-model="selected"
    :label="t('operators.resource')"
    :load="load"
    :lookup="lookup"
  />
</template>
