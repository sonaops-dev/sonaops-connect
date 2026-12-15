<script setup lang="ts">
import { ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import CredentialsDialog from '../CredentialsDialog.vue'
import type { Application } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const {
  data: applications,
  busy,
  error,
  refresh,
} = usePageData(() => portal.list<Application>('applications'), [])
const { busy: saving, error: actionError, run } = useAction()
const draft = ref<{ id?: string; name: string; description: string; ip: string }>()
const credentialApp = ref<Application>()
function openApplication(application?: Application) {
  actionError.value = ''
  draft.value = {
    id: application?.id,
    name: application?.name ?? '',
    description: application?.description ?? '',
    ip: (application?.ip_allowlist ?? []).join('\n'),
  }
}
function showCredentials(application: Application) {
  credentialApp.value = application
}
function save() {
  const values = draft.value
  if (!values) return
  return run(async () => {
    const data = {
      name: values.name,
      description: values.description,
      ip_allowlist: values.ip.split(/[\s,]+/).filter(Boolean),
    }
    await portal.send('applications' + (values.id ? '/' + values.id : ''), values.id ? 'PATCH' : 'POST', data)
    draft.value = undefined
    void refresh()
  }, 'Changes saved')
}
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
      <Button type="primary" @click="openApplication()">Create application</Button>
    </template>
    <section class="panel">
      <EmptyState
        v-if="!applications.length"
        title="No applications yet"
        detail="Create an application to issue credentials, configure an IP allowlist, and request API access."
        ><Button type="primary" @click="openApplication()">Create application</Button></EmptyState
      >
      <div v-else class="table-wrap">
        <DataTable :rows="applications" :columns="['Application / AppKey', 'Status', 'IP allowlist', 'Created', 'Actions']">
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><strong>{{ row.name }}</strong
              ><small
                ><code>{{ row.id }}</code></small
              ><small v-if="row.description">{{ row.description }}</small></template
            >
            <template v-if="column === 1"
              ><span class="pill" :class="row.enabled ? 'good' : ''">{{
                row.enabled ? 'Enabled' : 'Disabled'
              }}</span></template
            >
            <template v-if="column === 2">{{
              row.ip_allowlist?.length ? row.ip_allowlist.join(', ') : 'Unrestricted'
            }}</template>
            <template v-if="column === 3">{{ timestamp(row.created_at) }}</template>
            <template v-if="column === 4"
              ><div class="table-actions">
                <Button type="text" @click="showCredentials(row)">Application credentials</Button
                ><Button type="text" @click="openApplication(row)">Edit</Button>
              </div></template
            >
          </template>
        </DataTable>
      </div>
    </section>

    <template #dialogs>
      <Modal
        v-if="draft"
        :title="draft.id ? 'Edit application' : 'Create application'"
        submit="Save application"
        :busy="saving"
        :error="actionError"
        @close="draft = undefined"
        @submit="save"
      >
        <label>Application name<input v-model="draft.name" required maxlength="120" /></label>
        <label>Application description<textarea v-model="draft.description" rows="3" maxlength="2000"></textarea></label>
        <label
          >IP allowlist<textarea v-model="draft.ip" rows="3" placeholder="One CIDR range per line"></textarea
          ><small>Leave blank to allow requests from any IP address.</small></label
        > </Modal
      ><CredentialsDialog
        v-if="credentialApp"
        :application="credentialApp"
        @close="credentialApp = undefined"
      />
    </template>
  </PageView>
</template>
