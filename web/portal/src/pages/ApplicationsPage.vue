<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import APISelection from '../../../shared/src/APISelection.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import CredentialsDialog from '../CredentialsDialog.vue'
import type { PublicAPI, Application } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const {
  data,
  busy,
  error,
  refresh,
} = usePageData(async () => {
  const [applications, apis] = await Promise.all([portal.list<Application>('applications'), portal.list<PublicAPI>('catalog')])
  return { applications, apis }
}, { applications: [], apis: [] })
const apiNames = computed(() => new Map(data.value.apis.map((api) => [api.id, api.name])))
const { busy: saving, error: actionError, run } = useAction()
const draft = ref<{ id?: string; name: string; description: string; ip: string; api_ids: string[] }>()
const credentialApp = ref<Application>()
function openApplication(application?: Application) {
  actionError.value = ''
  draft.value = {
    id: application?.id,
    name: application?.name ?? '',
    description: application?.description ?? '',
    ip: (application?.ip_allowlist ?? []).join('\n'),
    api_ids: [...(application?.api_ids ?? [])],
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
      api_ids: values.api_ids,
    }
    await portal.send('applications' + (values.id ? '/' + values.id : ''), values.id ? 'PUT' : 'POST', data)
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
      <div v-if="!data.apis.length" class="panel-title" role="status">
        <p>No APIs are currently available. Contact your platform administrator to grant access.</p>
      </div>
      <EmptyState
        v-if="!data.applications.length"
        title="No applications yet"
        detail="Create an application to issue credentials, choose available APIs, and configure an IP allowlist."
        ><Button type="primary" @click="openApplication()">Create application</Button></EmptyState
      >
      <div v-else class="table-wrap">
        <DataTable :rows="data.applications" :columns="['Application', 'Status', 'Selected APIs', 'IP allowlist', 'Created', 'Actions']">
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
            <template v-if="column === 2">{{ row.api_ids.map((id) => apiNames.get(id)).filter(Boolean).join(', ') || '—' }}</template>
            <template v-if="column === 3">{{
              row.ip_allowlist?.length ? row.ip_allowlist.join(', ') : 'Unrestricted'
            }}</template>
            <template v-if="column === 4">{{ timestamp(row.created_at) }}</template>
            <template v-if="column === 5"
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
        wide
        @close="draft = undefined"
        @submit="save"
      >
        <label>Application name<input v-model="draft.name" required maxlength="120" /></label>
        <label>Application description<textarea v-model="draft.description" rows="3" maxlength="2000"></textarea></label>
        <details class="advanced-settings">
          <summary>Advanced settings</summary>
          <label>
            IP allowlist
            <textarea v-model="draft.ip" rows="3" placeholder="One CIDR range per line" />
            <small>Leave blank to allow requests from any source IP address.</small>
          </label>
        </details>
        <APISelection v-model="draft.api_ids" :apis="data.apis" legend="Application API scope" empty="Your developer account has no available APIs." />
      </Modal
      ><CredentialsDialog
        v-if="credentialApp"
        :application="credentialApp"
        @close="credentialApp = undefined"
      />
    </template>
  </PageView>
</template>
