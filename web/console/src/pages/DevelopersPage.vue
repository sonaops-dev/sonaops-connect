<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button, Card, FormItem, Input, Tag } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import APISelection from '../../../shared/src/APISelection.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute } from '../../../shared/src/api'
import type { PageHeading } from '../../../shared/src/pageData'
import DeveloperForm from '../DeveloperForm.vue'
import DeveloperDetails from '../DeveloperDetails.vue'
import TemporaryLoginDialog from '../TemporaryLogin.vue'
import { admin } from '../consoleAPI'
import type { Developer, DeveloperProfile, TemporaryLogin } from '../consoleAPI'

defineProps<{ heading: PageHeading }>()
const { data, busy, error, refresh } = usePageData(async () => {
  const [developers, apis] = await Promise.all([admin.list<Developer>('developers'), admin.list<APIRoute>('apis')])
  return { developers, apis }
}, { developers: [], apis: [] })
const { search, matches } = useSearch()
const filtered = computed(() => data.value.developers.filter((developer) => matches([developer.name, developer.email])))
const selection = ref('')
const draft = ref<DeveloperProfile & { email: string; api_ids: string[] }>()
const login = ref<TemporaryLogin>()
const { busy: saving, error: actionError, run } = useAction()

function openDeveloper() {
  actionError.value = ''
  draft.value = { name: '', email: '', kind: 'individual', contact: '', phone: '', note: '', api_ids: [] }
}

function create() {
  if (!draft.value) return
  return run(async () => {
    login.value = await admin.send('developers', 'POST', draft.value)
    draft.value = undefined
    await refresh()
  }, 'Developer created')
}
</script>

<template>
  <DeveloperDetails
    v-if="selection"
    :id="selection"
    :apis="data.apis"
    @back="selection = ''; refresh()"
  />
  <PageView v-else :title="heading.title" :description="heading.description" :busy="busy" :error="error" :reload="refresh">
    <template #actions><Button type="primary" @click="openDeveloper">Create developer</Button></template>
    <Card title="Developers" :body-style="{ padding: 0 }">
      <div v-if="data.developers.length" class="toolbar">
        <Input v-model="search" placeholder="Filter this list" :input-attrs="{ 'aria-label': 'Filter this list' }" allow-clear />
      </div>
      <DataTable v-if="filtered.length" :rows="filtered" :columns="['Name / Email', 'Type', 'Status', 'APIs', 'Applications', 'Actions']">
        <template #default="{ row, column }">
          <template v-if="column === 0"><strong>{{ row.name }}</strong><small>{{ row.email }}</small></template>
          <template v-if="column === 1">{{ row.kind === 'organization' ? 'Organization' : 'Individual' }}</template>
          <div v-if="column === 2" class="action-row">
            <Tag :color="row.enabled ? 'green' : 'red'">{{ row.enabled ? 'Developer enabled' : 'Developer disabled' }}</Tag>
            <Tag v-if="!row.account_enabled" color="red">Login disabled</Tag>
            <Tag v-else-if="row.must_change_password" color="orange">Temporary password</Tag>
          </div>
          <template v-if="column === 3">{{ row.api_ids.length }}</template>
          <template v-if="column === 4">{{ row.application_count }}</template>
          <Button v-if="column === 5" type="text" @click="selection = row.id">Manage developer</Button>
        </template>
      </DataTable>
      <EmptyState
        v-else
        :title="search ? 'No matching developers' : 'No developers yet'"
        :detail="search ? 'Try a different name or email.' : 'Create a developer identity and choose the APIs available to its applications.'"
      />
    </Card>
    <template #dialogs>
      <Modal
        v-if="draft"
        title="Create developer"
        submit="Create and generate password"
        :busy="saving"
        :error="actionError"
        wide
        @close="draft = undefined"
        @submit="create"
      >
        <DeveloperForm :profile="draft" />
        <FormItem label="Sign-in email" required><Input v-model.trim="draft.email" :input-attrs="{ type: 'email', autocomplete: 'off', required: true, 'aria-label': 'Sign-in email' }" /></FormItem>
        <APISelection v-model="draft.api_ids" :apis="data.apis" legend="Direct API grants" empty="Create APIs before assigning grants." />
      </Modal>
      <TemporaryLoginDialog v-if="login" :login="login" @close="login = undefined" />
    </template>
  </PageView>
</template>
