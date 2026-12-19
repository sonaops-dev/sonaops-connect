<script setup lang="ts">
import DisplayMetadataField from '../../../shared/src/DisplayMetadataField.vue'
import {
  displayNameLimit,
  displayDescriptionLimit,
  displayTextIssue,
} from '../../../shared/src/displayText'
import ApplicationWebhooks from '../ApplicationWebhooks.vue'
import StatusText from '../../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../../shared/src/decision'
import CopyButton from '../../../shared/src/CopyButton.vue'
import NetworkList from '../../../shared/src/NetworkList.vue'
import PageRefreshNotice from '../../../shared/src/PageRefreshNotice.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import { t } from '../../../shared/src/locale'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Alert, Button, Form, FormItem, Input, TabPane, Tabs, Textarea } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import APISelection from '../../../shared/src/APISelection.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{
  heading: PageHeading
  createOnMount?: boolean
  selected?: string
  tab?: string | null
}>()
const emit = defineEmits<{ createOpened: []; selectionOpened: [] }>()
const pendingCreate = ref(!!props.createOnMount)
import CredentialsDialog from '../CredentialsDialog.vue'
import GovernanceEditor from '../../../shared/src/GovernanceEditor.vue'
import type { PublicAPI, Application, GovernanceLimits } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const { data, busy, error, status, refresh } = usePageData(
  async () => {
    const [applications, apis] = await Promise.all([
      portal.list<Application>('applications'),
      portal.list<PublicAPI>('catalog'),
    ])
    return { applications, apis }
  },
  { applications: [], apis: [] },
)
providePageVisibility(status, refresh)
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
const credentialButton = ref<InstanceType<typeof Button>>()
const restoreCredentialFocus = ref(false)
const createdApplication = ref<Application>()
const currentCreatedApplication = computed(() =>
  data.value.applications.find((item) => item.id === createdApplication.value?.id),
)
const credentialsDialog = ref<{ canLeave: () => Promise<boolean> }>()
const currentCredentialApp = computed(() =>
  data.value.applications.find((item) => item.id === credentialApp.value?.id),
)
const canManageCredentials = computed(
  () => status.value === 'ready' && !!currentCredentialApp.value,
)
const mayViewSnapshot = computed(() => ['ready', 'refreshing', 'stale'].includes(status.value))
const activeTab = ref('details')
const webhookPanel = ref<InstanceType<typeof ApplicationWebhooks>>()
const initialDraft = ref('')
const initialApplication = ref('')
const selectedApiBaseline = ref<Record<string, string>>({})
function apiSignature(id: string) {
  const api = data.value.apis.find((item) => item.id === id)
  return JSON.stringify(
    api ? [api.id, api.name, api.method, api.path, api.group_id, api.service_id] : null,
  )
}
watch(
  () => draft.value?.api_ids,
  (ids) => {
    const next: Record<string, string> = {}
    for (const id of ids ?? []) next[id] = selectedApiBaseline.value[id] ?? apiSignature(id)
    selectedApiBaseline.value = next
  },
  { deep: true, flush: 'sync' },
)
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== initialDraft.value)
async function canLeave() {
  if (saving.value || (webhookPanel.value && !(await webhookPanel.value.canLeave()))) return false
  return (
    (!credentialApp.value || ((await credentialsDialog.value?.canLeave()) ?? true)) &&
    (!dirty.value || (await confirmDiscard(t('applications.discardUnsavedApplicationChanges'))))
  )
}
defineExpose({ canLeave })
async function closeApplication() {
  if (!saving.value && !credentialApp.value && (await canLeave())) {
    restoreCredentialFocus.value = false
    draft.value = undefined
  }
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
  status,
  () => {
    if (!pendingCreate.value || status.value !== 'ready') return
    pendingCreate.value = false
    openApplication()
    emit('createOpened')
  },
  { immediate: true },
)
const editingApplication = computed(() =>
  data.value.applications.find((application) => application.id === draft.value?.id),
)
const draftConflict = computed(
  () =>
    !!draft.value &&
    (draft.value.api_ids.some((id) => selectedApiBaseline.value[id] !== apiSignature(id)) ||
      (!!draft.value.id && JSON.stringify(editingApplication.value) !== initialApplication.value)),
)
function openApplication(application?: Application) {
  if (status.value !== 'ready') return
  restoreCredentialFocus.value = false
  actionError.value = ''
  activeTab.value = 'details'
  selectedApiBaseline.value = {}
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
  initialApplication.value = JSON.stringify(application) ?? ''
}
const selectionMissing = ref(false)
watch(
  [status, () => props.selected],
  ([state, id]) => {
    if (state !== 'ready' || !id) return
    const app = data.value.applications.find((item) => item.id === id)
    selectionMissing.value = !app
    if (app) {
      openApplication(app)
      if (props.tab === 'scope' || props.tab === 'credentials' || props.tab === 'webhooks')
        activeTab.value = props.tab
    }
    emit('selectionOpened')
  },
  { immediate: true },
)
function showCredentials(application: Application) {
  if (status.value !== 'ready') return
  const current = data.value.applications.find((item) => item.id === application.id)
  if (current) credentialApp.value = current
}
function closeCredentials() {
  restoreCredentialFocus.value = !!draft.value
  credentialApp.value = undefined
}
function onDrawerOpen() {
  if (!restoreCredentialFocus.value) return
  restoreCredentialFocus.value = false
  credentialButton.value?.$el?.focus()
}
function openScope(application: Application) {
  if (status.value !== 'ready') return
  openApplication(application)
  activeTab.value = 'scope'
}
function editCreatedScope() {
  if (!currentCreatedApplication.value || status.value !== 'ready') return
  openApplication(currentCreatedApplication.value)
  activeTab.value = 'scope'
}
async function save() {
  if (activeTab.value === 'webhooks') return
  const values = draft.value
  if (!values || status.value !== 'ready' || draftConflict.value) return
  const nameIssue = displayTextIssue(values.name, displayNameLimit)
  const descriptionIssue = displayTextIssue(values.description, displayDescriptionLimit)
  if (!values.name.trim() || nameIssue || descriptionIssue) {
    activeTab.value = 'details'
    const field = !values.name.trim() || nameIssue ? 'name' : 'description'
    void nextTick(() => {
      document
        .querySelector<HTMLElement>(
          '#portal-application-form [data-metadata-field="' + field + '"]',
        )
        ?.focus()
    })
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
    layout="list"
    :title="props.heading.title"
    :load-status="status"
    :load-error="error"
    :reload="refresh"
    :reload-busy="busy"
    ><template #actions>
      <Button
        type="primary"
        :disabled="status !== 'ready'"
        @click="openApplication()"
        >{{ t('applications.createApplication') }}</Button
      >
    </template>
    <Alert
      v-if="selectionMissing"
      type="warning"
      closable
      @close="selectionMissing = false"
    >
      {{ t('workbench.missingApplication') }}
    </Alert>
    <Alert
      v-if="createdApplication"
      type="success"
      class="created-application"
      closable
      @close="createdApplication = undefined"
    >
      <p>{{ t('portalCreate.created', { name: createdApplication.name }) }}</p>
      <p v-if="!createdApplication.api_ids.length">{{ t('portalCreate.noScope') }}</p>
      <p v-if="status === 'ready' && !currentCreatedApplication">
        {{ t('portalCreate.missing') }}
      </p>
      <div class="action-row">
        <Button
          type="primary"
          :disabled="status !== 'ready' || !currentCreatedApplication"
          @click="showCredentials(createdApplication)"
          >{{ t('portalCreate.credentials') }}</Button
        >
        <Button
          v-if="!createdApplication.api_ids.length"
          :disabled="status !== 'ready' || !currentCreatedApplication"
          @click="editCreatedScope"
          >{{ t('portalCreate.editScope') }}</Button
        >
      </div>
    </Alert>
    <section class="panel list-surface">
      <Alert
        v-if="!data.apis.length"
        type="info"
        >{{ t('applications.noApisAreCurrentlyAvailableContactYourPlatform') }}</Alert
      >
      <EmptyState v-if="!data.applications.length" />
      <div
        v-else
        class="table-wrap"
      >
        <DataTable
          :action-column-width="180"
          :column-widths="[undefined, 140, 160, 160, 210]"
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
              ><span>{{ row.name }}</span>
            </template>
            <template v-if="column === 1"
              ><StatusText
                :status="row.enabled ? 'success' : 'normal'"
                :text="row.enabled ? t('common.enabled') : t('common.disabled')"
            /></template>
            <template v-if="column === 2">
              <Button
                v-if="row.api_ids.length"
                type="text"
                :disabled="status !== 'ready'"
                @click="openScope(row)"
              >
                {{ t('applications.apiCount', { count: row.api_ids.length }) }}
              </Button>
              <span v-else>-</span>
            </template>
            <template v-if="column === 3">{{
              row.ip_allowlist?.length
                ? t('applications.ipCount', { count: row.ip_allowlist.length })
                : t('common.unrestricted')
            }}</template>
            <template v-if="column === 4">{{ timestamp(row.created_at) }}</template>
            <template v-if="column === 5">
              <Button
                type="text"
                :disabled="status !== 'ready'"
                :aria-label="t('rowActions.applicationCredentials', { name: row.name, id: row.id })"
                @click="showCredentials(row)"
                >{{ t('rowActions.credentials') }}</Button
              ><Button
                type="text"
                :disabled="status !== 'ready'"
                :aria-label="t('rowActions.editApplication', { name: row.name, id: row.id })"
                @click="openApplication(row)"
                >{{ t('apIs.edit') }}</Button
              >
            </template>
          </template>
        </DataTable>
      </div>
    </section>

    <template #dialogs>
      <WorkspaceDrawer
        :visible="!!draft && mayViewSnapshot && !credentialApp"
        :unmount-on-close="false"
        :title="draft?.id ? t('applications.editApplication') : t('applications.createApplication')"
        :width="'min(640px, 100vw)'"
        @open="onDrawerOpen"
        :busy="saving"
        @cancel="closeApplication"
      >
        <template v-if="draft">
          <PageRefreshNotice :disabled="saving" />
          <div
            v-if="editingApplication"
            class="application-summary"
          >
            <span>{{ editingApplication.name }}</span>
            <StatusText
              :status="editingApplication.enabled ? 'success' : 'normal'"
              :text="editingApplication.enabled ? t('common.enabled') : t('common.disabled')"
            />
            <span class="muted"
              >{{ t('common.created') }} · {{ timestamp(editingApplication.created_at) }}</span
            >
            <CopyButton
              :value="editingApplication.id"
              :name="t('applications.applicationId')"
            />
          </div>
          <Form
            id="portal-application-form"
            :model="draft"
            layout="vertical"
            @submit="save"
          >
            <div :inert="saving || undefined">
              <Tabs v-model:active-key="activeTab">
                <TabPane
                  key="details"
                  :title="t('applications.details')"
                >
                  <DisplayMetadataField
                    :required="activeTab === 'details'"
                    :inactive="activeTab !== 'details'"
                    v-model="draft.name"
                    field="name"
                    :label="t('applications.applicationName')"
                    :placeholder="t('applications.nameExample')"
                    :limit="displayNameLimit"
                  />
                  <DisplayMetadataField
                    multiline
                    v-model="draft.description"
                    field="description"
                    :label="t('applications.applicationDescription')"
                    :placeholder="t('applications.descriptionExample')"
                    :limit="displayDescriptionLimit"
                  />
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
                    <NetworkList v-model="draft.ip" />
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
                    ref="credentialButton"
                    :disabled="!editingApplication || saving || status !== 'ready'"
                    @click="editingApplication && showCredentials(editingApplication)"
                    >{{ t('credentialsDialog.applicationCredentials') }}</Button
                  >
                </TabPane>
                <TabPane
                  v-if="editingApplication"
                  key="webhooks"
                  :title="t('wh.notifications')"
                >
                  <ApplicationWebhooks
                    v-if="activeTab === 'webhooks'"
                    ref="webhookPanel"
                    :key="editingApplication.id"
                    :application="editingApplication.id"
                    :disabled="status !== 'ready' || draftConflict"
                  />
                </TabPane>
              </Tabs>
            </div>
            <Alert
              v-if="status !== 'ready' || draftConflict"
              type="warning"
              >{{
                t(status !== 'ready' ? 'pageView.writeUnavailable' : 'pageView.recordChanged')
              }}</Alert
            >
            <Alert
              v-if="actionError"
              type="error"
              role="alert"
              >{{ actionError }}</Alert
            >
          </Form>
        </template>

        <template #actions
          ><Button
            v-if="activeTab !== 'webhooks'"
            type="primary"
            html-type="submit"
            form="portal-application-form"
            :loading="saving"
            :disabled="status !== 'ready' || draftConflict"
            >{{ t('managementClients.saveApplication') }}</Button
          ></template
        >
      </WorkspaceDrawer>
      <CredentialsDialog
        v-if="credentialApp"
        ref="credentialsDialog"
        :application="currentCredentialApp ?? credentialApp"
        :allow-mutations="canManageCredentials"
        :may-view-snapshot="mayViewSnapshot"
        @close="closeCredentials"
      />
    </template>
  </PageView>
</template>

<style scoped>
.application-summary {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 12px;
  overflow-wrap: anywhere;
  margin-bottom: 12px;
}
.created-application {
  margin-bottom: 20px;
}
.created-application :deep(.arco-alert-body) {
  min-width: 0;
}
.created-application p {
  margin: 0 0 10px;
  overflow-wrap: anywhere;
}
.created-application .action-row :deep(.arco-btn) {
  max-width: 100%;
  height: auto;
  min-height: 32px;
  white-space: normal;
}
.application-help {
  margin: 0 0 16px;
  color: var(--color-text-2);
}
</style>
