<script setup lang="ts">
import { vDialogFocus } from '../../../shared/src/dialogFocus'
import { t } from '../../../shared/src/locale'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  Alert,
  Button,
  Descriptions,
  DescriptionsItem,
  Drawer,
  Form,
  FormItem,
  Input,
  TabPane,
  Tabs,
  Tag,
  Textarea,
} from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import APISelection from '../../../shared/src/APISelection.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; createOnMount?: boolean }>()
const emit = defineEmits<{ createOpened: [] }>()
const pendingCreate = ref(!!props.createOnMount)
import CredentialsDialog from '../CredentialsDialog.vue'
import GovernanceEditor from '../../../shared/src/GovernanceEditor.vue'
import type { PublicAPI, Application, GovernanceLimits } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const loaded = ref(false)
const { data, busy, error, refresh } = usePageData(
  async () => {
    const [applications, apis] = await Promise.all([
      portal.list<Application>('applications'),
      portal.list<PublicAPI>('catalog'),
    ])
    loaded.value = true
    return { applications, apis }
  },
  { applications: [], apis: [] },
)
const apiNames = computed(() => new Map(data.value.apis.map((api) => [api.id, api.name])))
const { busy: saving, error: actionError, run } = useAction()
const draft = ref<{
  governance?: GovernanceLimits
  id?: string
  name: string
  description: string
  ip: string
  api_ids: string[]
}>()
const credentialApp = ref<Application>()
const createdApplication = ref<Application>()
const credentialsDialog = ref<{ canLeave: () => boolean }>()
const activeTab = ref('details')
const initialDraft = ref('')
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== initialDraft.value)
function canLeave() {
  if (saving.value) return false
  return (
    (!credentialApp.value || (credentialsDialog.value?.canLeave() ?? true)) &&
    (!dirty.value || window.confirm(t('applications.discardUnsavedApplicationChanges')))
  )
}
defineExpose({ canLeave })
function closeApplication() {
  if (!saving.value && !credentialApp.value && canLeave()) draft.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value || saving.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => {
  window.addEventListener('beforeunload', beforeUnload)
})
onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', beforeUnload)
  if (pendingCreate.value) emit('createOpened')
})
watch(
  [loaded, busy, error],
  () => {
    if (!pendingCreate.value || !loaded.value || busy.value || error.value) return
    pendingCreate.value = false
    openApplication()
    emit('createOpened')
  },
  { immediate: true },
)
const editingApplication = computed(() =>
  data.value.applications.find((application) => application.id === draft.value?.id),
)
function openApplication(application?: Application) {
  actionError.value = ''
  activeTab.value = 'details'
  draft.value = {
    id: application?.id,
    governance: application?.governance
      ? JSON.parse(JSON.stringify(application.governance))
      : undefined,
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
function editCreatedScope() {
  if (!createdApplication.value) return
  openApplication(
    data.value.applications.find((item) => item.id === createdApplication.value?.id) ??
      createdApplication.value,
  )
  activeTab.value = 'scope'
}
function save() {
  const values = draft.value
  if (!values) return
  if (!values.name.trim()) {
    activeTab.value = 'details'
    actionError.value = t('applications.enterAnApplicationName')
    return
  }
  return run(async () => {
    const payload = {
      governance: values.governance,
      name: values.name.trim(),
      description: values.description,
      ip_allowlist: values.ip.split(/[\s,]+/).filter(Boolean),
      api_ids: values.api_ids,
    }
    const saved = await portal.send<Application>(
      'applications' + (values.id ? '/' + values.id : ''),
      values.id ? 'PUT' : 'POST',
      payload,
    )
    data.value = {
      ...data.value,
      applications: [saved, ...data.value.applications.filter((item) => item.id !== saved.id)],
    }
    if (!values.id || createdApplication.value?.id === saved.id) createdApplication.value = saved
    draft.value = undefined
    void refresh()
  }, t('enableDialog.changesSaved'))
}
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy && !loaded"
    :load-error="loaded ? undefined : error"
    :error="loaded ? error : undefined"
    :reload="refresh"
    :reload-busy="busy"
  >
    <template #actions>
      <Button
        type="primary"
        @click="openApplication()"
        >{{ t('applications.createApplication') }}</Button
      >
    </template>
    <Alert
      v-if="createdApplication"
      type="success"
      class="created-application"
      closable
      @close="createdApplication = undefined"
    >
      <p>{{ t('portalCreate.created', { name: createdApplication.name }) }}</p>
      <p v-if="!createdApplication.api_ids.length">{{ t('portalCreate.noScope') }}</p>
      <div class="action-row">
        <Button
          type="primary"
          @click="showCredentials(createdApplication)"
          >{{ t('portalCreate.credentials') }}</Button
        >
        <Button
          v-if="!createdApplication.api_ids.length"
          @click="editCreatedScope"
          >{{ t('portalCreate.editScope') }}</Button
        >
      </div>
    </Alert>
    <section class="panel">
      <Alert
        v-if="!data.apis.length"
        type="info"
        >{{ t('applications.noApisAreCurrentlyAvailableContactYourPlatform') }}</Alert
      >
      <EmptyState
        v-if="!data.applications.length"
        :title="t('developerDetails.noApplicationsYet')"
        :detail="t('applications.createAnApplicationToIssueCredentialsChooseAvailable')"
        ><Button
          type="primary"
          @click="openApplication()"
          >{{ t('applications.createApplication') }}</Button
        ></EmptyState
      >
      <div
        v-else
        class="table-wrap"
      >
        <DataTable
          :rows="data.applications"
          :columns="[
            t('common.application'),
            t('common.status'),
            t('developerDetails.selectedApis'),
            t('applications.ipAllowlist'),
            t('common.created'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><strong>{{ row.name }}</strong
              ><small
                ><code>{{ row.id }}</code></small
              ><small v-if="row.description">{{ row.description }}</small></template
            >
            <template v-if="column === 1"
              ><Tag :color="row.enabled ? 'green' : 'gray'">{{
                row.enabled ? t('common.enabled') : t('common.disabled')
              }}</Tag></template
            >
            <template v-if="column === 2">
              <ul
                v-if="row.api_ids.length"
                class="application-apis"
              >
                <li
                  v-for="id in row.api_ids"
                  :key="id"
                >
                  <template v-if="apiNames.has(id)">{{ apiNames.get(id) }}</template>
                  <template v-else
                    >{{ t('apiSelection.unavailableApi') }} <code>{{ id }}</code></template
                  >
                </li>
              </ul>
              <span v-else>—</span>
            </template>
            <template v-if="column === 3">{{
              row.ip_allowlist?.length ? row.ip_allowlist.join(', ') : t('common.unrestricted')
            }}</template>
            <template v-if="column === 4">{{ timestamp(row.created_at) }}</template>
            <template v-if="column === 5"
              ><div class="table-actions">
                <Button
                  type="text"
                  :aria-label="
                    t('rowActions.applicationCredentials', { name: row.name, id: row.id })
                  "
                  @click="showCredentials(row)"
                  >{{ t('credentialsDialog.applicationCredentials') }}</Button
                ><Button
                  type="text"
                  :aria-label="t('rowActions.editApplication', { name: row.name, id: row.id })"
                  @click="openApplication(row)"
                  >{{ t('apIs.edit') }}</Button
                >
              </div></template
            >
          </template>
        </DataTable>
      </div>
    </section>

    <template #dialogs>
      <Drawer
        :visible="!!draft"
        :title="draft?.id ? t('applications.editApplication') : t('applications.createApplication')"
        :width="'min(640px, 100vw)'"
        :footer="false"
        :mask-closable="false"
        :closable="!saving && !credentialApp"
        :esc-to-close="!saving && !credentialApp"
        unmount-on-close
        @cancel="closeApplication"
      >
        <section
          v-dialog-focus
          tabindex="-1"
          v-if="draft"
          role="dialog"
          aria-modal="true"
          :aria-label="
            draft.id ? t('applications.editApplication') : t('applications.createApplication')
          "
        >
          <Form
            :model="draft"
            layout="vertical"
            @submit="save"
          >
            <div :inert="saving || undefined">
              <Tabs
                v-model:active-key="activeTab"
                lazy-load
              >
                <TabPane
                  key="details"
                  :title="t('applications.details')"
                >
                  <Descriptions
                    v-if="editingApplication"
                    :column="1"
                    size="small"
                    class="application-summary"
                  >
                    <DescriptionsItem :label="t('applications.applicationId')"
                      ><code>{{ editingApplication.id }}</code></DescriptionsItem
                    >
                    <DescriptionsItem :label="t('common.status')"
                      ><Tag :color="editingApplication.enabled ? 'green' : 'gray'">{{
                        editingApplication.enabled ? t('common.enabled') : t('common.disabled')
                      }}</Tag></DescriptionsItem
                    >
                    <DescriptionsItem :label="t('common.created')">{{
                      timestamp(editingApplication.created_at)
                    }}</DescriptionsItem>
                  </Descriptions>
                  <FormItem
                    :label="t('applications.applicationName')"
                    required
                  >
                    <Input
                      v-model="draft.name"
                      :placeholder="t('applications.nameExample')"
                      :max-length="120"
                      :input-attrs="{
                        'aria-label': t('applications.applicationName'),
                        required: activeTab === 'details',
                      }"
                    />
                  </FormItem>
                  <FormItem :label="t('applications.applicationDescription')">
                    <Textarea
                      v-model="draft.description"
                      :placeholder="t('applications.descriptionExample')"
                      :auto-size="{ minRows: 3 }"
                      :max-length="2000"
                      :textarea-attrs="{ 'aria-label': t('applications.applicationDescription') }"
                    />
                  </FormItem>
                </TabPane>
                <TabPane
                  key="scope"
                  :title="t('applications.apiScope')"
                >
                  <p class="application-help">
                    {{ t('applications.selectTheApisThisApplicationCanCallIts') }}
                  </p>
                  <APISelection
                    v-model="draft.api_ids"
                    :apis="data.apis"
                    :legend="t('applications.applicationApiScope')"
                    :empty="t('applications.yourDeveloperAccountHasNoAvailableApis')"
                  />
                </TabPane>
                <TabPane
                  key="security"
                  :title="t('applications.security')"
                >
                  <FormItem
                    :label="t('applications.ipAllowlist')"
                    :help="t('applications.leaveBlankToAllowRequestsFromAnySource')"
                  >
                    <Textarea
                      v-model="draft.ip"
                      :auto-size="{ minRows: 4 }"
                      :placeholder="t('applications.oneCidrRangePerLine')"
                      :textarea-attrs="{ 'aria-label': t('applications.ipAllowlist') }"
                    />
                  </FormItem>
                  <GovernanceEditor v-model="draft.governance" />
                </TabPane>
                <TabPane
                  v-if="draft.id"
                  key="credentials"
                  :title="t('managementClients.credentials')"
                >
                  <p class="application-help">
                    {{ t('applications.createAndRevokeApplicationCredentialsRevokingACredential') }}
                  </p>
                  <Button
                    :disabled="!editingApplication || saving"
                    @click="editingApplication && showCredentials(editingApplication)"
                    >{{ t('credentialsDialog.applicationCredentials') }}</Button
                  >
                </TabPane>
              </Tabs>
            </div>
            <Alert
              v-if="actionError"
              type="error"
              role="alert"
              >{{ actionError }}</Alert
            >
            <div class="application-actions">
              <Button
                :disabled="saving"
                @click="closeApplication"
                >{{ t('common.cancel') }}</Button
              ><Button
                type="primary"
                html-type="submit"
                :loading="saving"
                >{{ t('managementClients.saveApplication') }}</Button
              >
            </div>
          </Form>
        </section>
      </Drawer>
      <CredentialsDialog
        v-if="credentialApp"
        ref="credentialsDialog"
        :application="credentialApp"
        @close="credentialApp = undefined"
      />
    </template>
  </PageView>
</template>

<style scoped>
.application-summary {
  margin-bottom: 20px;
}
.application-apis {
  margin: 0;
  padding-inline-start: 18px;
}
.application-apis code {
  overflow-wrap: anywhere;
}
.created-application {
  margin-bottom: 20px;
}
.created-application p {
  margin: 0 0 10px;
}
.application-help {
  margin: 0 0 16px;
  color: var(--color-text-2);
}
.application-actions {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  border-top: 1px solid var(--color-border-2);
  margin-top: 24px;
  padding-top: 16px;
}
</style>
