<script setup lang="ts">
import { ref } from 'vue'
import { Button, Input, Textarea } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Group } from '../consoleAPI'
const { data: groups, busy, error, refresh } = usePageData(() => admin.list<Group>('groups'), [])
const { busy: saving, error: actionError, run } = useAction()
const record = ref<Group>()
function openGroup(row?: Group) {
  actionError.value = ''
  record.value = row ? { ...row } : { id: '', name: '', description: '' }
}
function save() {
  const entry = record.value
  if (!entry) return
  return run(async () => {
    await admin.send(entry.id ? 'groups/' + entry.id : 'groups', entry.id ? 'PUT' : 'POST', {
      name: entry.name,
      key: entry.key || undefined,
      description: entry.description,
    })
    record.value = undefined
    void refresh()
  }, 'Changes saved')
}

const { search, matches } = useSearch()
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <template #actions>
      <Button type="primary" @click="openGroup()">New group</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <Input v-model="search" placeholder="Filter this list" :input-attrs="{ 'aria-label': 'Filter this list' }" allow-clear />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="groups.filter((r) => matches([r.name, r.description])).length"
          :rows="groups.filter((r) => matches([r.name, r.description]))"
          :columns="['Group name', 'Description', 'Actions']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong><small v-if="r.key"><code>{{ r.key }}</code></small></template
            >
            <template v-if="column === 1">{{ r.description || '—' }}</template>
            <template v-if="column === 2"><Button type="text" @click="openGroup(r)">Edit</Button></template>
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? 'No matching groups' : 'No API groups yet'"
          detail="Create an API group before assigning APIs to it."
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="record.id ? 'Edit API group' : 'New API group'"
        submit="Save"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <label>Name<Input v-model="record.name" :input-attrs="{ required: true }" :max-length="120" /></label>
        <label>Stable group key<Input v-model="record.key" :readonly="Boolean(record.id)" :max-length="80" placeholder="orders" /></label>
        <label>Description<Textarea v-model="record.description" :auto-size="{ minRows: 3 }" /></label>
      </Modal>
    </template>
  </PageView>
</template>
