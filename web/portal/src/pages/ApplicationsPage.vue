<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Alert, Button, Descriptions, DescriptionsItem, Drawer, Form, FormItem, Input, TabPane, Tabs, Tag, Textarea } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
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
const activeTab = ref('details')
const initialDraft = ref('')
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== initialDraft.value)
function canLeave() { return !dirty.value || window.confirm('Discard unsaved application changes?') }
defineExpose({ canLeave })
function closeApplication() { if (!credentialApp.value && canLeave()) draft.value = undefined }
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value) { event.preventDefault(); event.returnValue = '' }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
const editingApplication = computed(() => data.value.applications.find((application) => application.id === draft.value?.id))
function openApplication(application?: Application) {
  actionError.value = ''
  activeTab.value = 'details'
  draft.value = {
    id: application?.id,
    name: application?.name ?? '',
    description: application?.description ?? '',
    ip: (application?.ip_allowlist ?? []).join('\n'),
    api_ids: [...(application?.api_ids ?? [])],
  }
  initialDraft.value = JSON.stringify(draft.value)
}
function showCredentials(application: Application) {
  credentialApp.value = application
}
function save() {
  const values = draft.value
  if (!values) return
  if (!values.name.trim()) {
    activeTab.value = 'details'
    actionError.value = 'Enter an application name.'
    return
  }
  return run(async () => {
    const data = {
      name: values.name.trim(),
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
      <Alert v-if="!data.apis.length" type="info">No APIs are currently available. Contact your platform administrator to grant access.</Alert>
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
              ><Tag :color="row.enabled ? 'green' : 'gray'">{{ row.enabled ? 'Enabled' : 'Disabled' }}</Tag></template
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
      <Drawer
        :visible="!!draft"
        :title="draft?.id ? 'Edit application' : 'Create application'"
        :width="'min(640px, 100vw)'"
        :footer="false"
        :mask-closable="false"
        :closable="!saving && !credentialApp"
        :esc-to-close="!saving && !credentialApp"
        unmount-on-close
        @cancel="closeApplication"
      >
        <section v-if="draft" role="dialog" aria-modal="true" :aria-label="draft.id ? 'Edit application' : 'Create application'">
        <Form :model="draft" layout="vertical" @submit="save">
          <Tabs v-model:active-key="activeTab" lazy-load>
            <TabPane key="details" title="Details">
              <Descriptions v-if="editingApplication" :column="1" size="small" class="application-summary">
                <DescriptionsItem label="Application ID"><code>{{ editingApplication.id }}</code></DescriptionsItem>
                <DescriptionsItem label="Status"><Tag :color="editingApplication.enabled ? 'green' : 'gray'">{{ editingApplication.enabled ? 'Enabled' : 'Disabled' }}</Tag></DescriptionsItem>
                <DescriptionsItem label="Created">{{ timestamp(editingApplication.created_at) }}</DescriptionsItem>
              </Descriptions>
              <FormItem label="Application name" required>
                <Input v-model="draft.name" :max-length="120" :input-attrs="{ 'aria-label': 'Application name', required: activeTab === 'details' }" />
              </FormItem>
              <FormItem label="Application description">
                <Textarea v-model="draft.description" :auto-size="{ minRows: 3 }" :max-length="2000" :textarea-attrs="{ 'aria-label': 'Application description' }" />
              </FormItem>
            </TabPane>
            <TabPane key="scope" title="API scope">
              <p class="application-help">Select the APIs this application can call. Its scope is limited to APIs available to your account.</p>
              <APISelection v-model="draft.api_ids" :apis="data.apis" legend="Application API scope" empty="Your developer account has no available APIs." />
            </TabPane>
            <TabPane key="security" title="Security">
              <FormItem label="IP allowlist" help="Leave blank to allow requests from any source IP address.">
                <Textarea v-model="draft.ip" :auto-size="{ minRows: 4 }" placeholder="One CIDR range per line" :textarea-attrs="{ 'aria-label': 'IP allowlist' }" />
              </FormItem>
            </TabPane>
            <TabPane v-if="draft.id" key="credentials" title="Credentials">
              <p class="application-help">Create and revoke application credentials. Revoking a credential invalidates its access tokens.</p>
              <Button :disabled="!editingApplication || saving" @click="editingApplication && showCredentials(editingApplication)">Application credentials</Button>
            </TabPane>
          </Tabs>
          <Alert v-if="actionError" type="error" role="alert">{{ actionError }}</Alert>
          <div class="application-actions"><Button :disabled="saving" @click="closeApplication">Cancel</Button><Button type="primary" html-type="submit" :loading="saving">Save application</Button></div>
        </Form>
        </section>
      </Drawer>
      <CredentialsDialog v-if="credentialApp" :application="credentialApp" @close="credentialApp = undefined" />
    </template>
  </PageView>
</template>

<style scoped>
.application-summary { margin-bottom: 20px; }
.application-help { margin: 0 0 16px; color: var(--color-text-2); }
.application-actions { display: flex; gap: 8px; justify-content: flex-end; border-top: 1px solid var(--color-border-2); margin-top: 24px; padding-top: 16px; }
</style>
