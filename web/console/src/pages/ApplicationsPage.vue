<script setup lang="ts">
import DisplayMetadataField from '../../../shared/src/DisplayMetadataField.vue'
import { displayNameLimit, displayDescriptionLimit } from '../../../shared/src/displayText'
import GrantInventory from '../GrantInventory.vue'
import ApplicationAccess from '../ApplicationAccess.vue'
import { useConsoleAccess } from '../access'
import StatusText from '../../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../../shared/src/decision'
import CopyButton from '../../../shared/src/CopyButton.vue'
import NetworkList from '../../../shared/src/NetworkList.vue'
import PageRefreshNotice from '../../../shared/src/PageRefreshNotice.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import GovernanceEditor from '../../../shared/src/GovernanceEditor.vue'
import { t } from '../../../shared/src/locale'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Alert, Button, Form, FormItem, Input, Tag, Textarea } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const access = useConsoleAccess()
const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
import EnableDialog from '../EnableDialog.vue'
import { useEnable } from '../useEnable'
import type { Application, GovernanceLimits } from '../../../shared/src/api'
import { admin } from '../consoleAPI'
const {
  data: applications,
  busy,
  error,
  status,
  refresh,
} = usePageData(() => admin.list<Application & { developer_name?: string }>('applications'), [])
providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const record = ref<{
  governance?: GovernanceLimits
  id: string
  name: string
  description: string
  ip: string
  developer: string
  enabled: boolean
}>()
const initialRecord = ref('')
const originalRow = ref('')
const originalStatusRow = ref('')
const dirty = computed(() => !!record.value && JSON.stringify(record.value) !== initialRecord.value)
const ready = computed(() => status.value === 'ready')
const recordChanged = computed(() => {
  if (!record.value) return false
  const current = applications.value.find((item) => item.id === record.value!.id)
  return !current || JSON.stringify(current) !== originalRow.value
})
async function canLeave() {
  return (
    !saving.value &&
    (!dirty.value || (await confirmDiscard(t('applications.discardUnsavedApplicationChanges'))))
  )
}
defineExpose({ canLeave })
async function closeApplication() {
  if (!saving.value && (await canLeave())) record.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value || saving.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
function openApplication(row: Application & { developer_name?: string }) {
  if (!ready.value) return
  actionError.value = ''
  originalRow.value = JSON.stringify(row)
  record.value = {
    id: row.id,
    governance: row.governance ? JSON.parse(JSON.stringify(row.governance)) : undefined,
    name: row.name,
    description: row.description,
    ip: (row.ip_allowlist ?? []).join('\n'),
    developer: row.developer_name || t('applications.unknownDeveloper'),
    enabled: row.enabled,
  }
  initialRecord.value = JSON.stringify(record.value)
}
async function save() {
  const entry = record.value
  if (!entry || !ready.value || recordChanged.value) return
  if (!entry.name.trim()) {
    actionError.value = t('applications.enterAnApplicationName')
    return
  }
  return run(async () => {
    await admin.send('applications/' + entry.id, 'PATCH', {
      governance: entry.governance,
      name: entry.name.trim(),
      description: entry.description,
      ip_allowlist: entry.ip.split(/[\s,]+/).filter(Boolean),
    })
    record.value = undefined
    void refresh()
  }, t('enableDialog.changesSaved'))
}

const { pendingStatus, toggle, statusSaved } = useEnable(refresh)
const statusChanged = computed(() => {
  if (!pendingStatus.value) return false
  const current = applications.value.find((item) => item.id === pendingStatus.value!.id)
  return !current || JSON.stringify(current) !== originalStatusRow.value
})
function requestStatus(row: Application & { developer_name?: string }) {
  if (!ready.value) return
  originalStatusRow.value = JSON.stringify(row)
  toggle(row.id, row.name, row.enabled)
}

const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
const applicationId = computed(() => props.params.get('id') ?? '')
const developerId = computed(() => props.params.get('developer') ?? '')
const developerLabel = computed(
  () =>
    applications.value.find((row) => row.developer_id === developerId.value)?.developer_name ||
    t('applications.unknownDeveloper'),
)
const filtered = computed(() =>
  applications.value.filter(
    (row) =>
      (!applicationId.value || row.id === applicationId.value) &&
      (!developerId.value || row.developer_id === developerId.value) &&
      matches([row.name, row.id, row.developer_name]),
  ),
)
function resetFilters() {
  clearSearch()
  if (applicationId.value || developerId.value) location.hash = '#applications'
}
</script>

<template>
  <PageView
    layout="list"
    :title="props.heading.title"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <template #actions>
      <GrantInventory
        v-if="
          access.can('apis:read') &&
          access.can('logs:read') &&
          access.can('applications:read') &&
          access.can('developers:read')
        "
      />
    </template>
    <section class="panel list-surface">
      <SearchForm @search="applySearch">
        <Tag
          v-if="applicationId"
          closable
          @close="resetFilters"
          >{{ applicationId }}</Tag
        >
        <Tag
          v-if="developerId"
          closable
          @close="resetFilters"
          >{{ t('applications.developerFilter', { name: developerLabel }) }}</Tag
        >
        <template #query>
          <Input
            v-model="draftSearch"
            :placeholder="t('common.filterList')"
            :input-attrs="{ 'aria-label': t('common.filterList') }"
            allow-clear
          />
        </template>
      </SearchForm>
      <div class="table-wrap">
        <DataTable
          :action-column-width="176"
          :column-widths="[undefined, undefined, 140, 180]"
          v-if="filtered.length"
          :key="JSON.stringify([search, developerId, applicationId])"
          :rows="filtered"
          :columns="[
            t('applications.applicationAppkey'),
            t('developerDetails.developer'),
            t('common.status'),
            t('applications.ipAllowlist'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><span>{{ r.name }}</span></template
            >
            <template v-if="column === 1">{{
              r.developer_name || t('applications.unknownDeveloper')
            }}</template>
            <template v-if="column === 2"
              ><StatusText
                :status="r.enabled ? 'success' : 'normal'"
                :text="r.enabled ? t('common.enabled') : t('common.disabled')"
            /></template>
            <template v-if="column === 3">{{
              r.ip_allowlist?.length
                ? t('applications.ipCount', { count: r.ip_allowlist.length })
                : t('common.unrestricted')
            }}</template>
            <template v-if="column === 4">
              <Button
                type="text"
                :disabled="!ready"
                :aria-label="t('rowActions.editApplication', { name: r.name, id: r.id })"
                @click="openApplication(r)"
                >{{ t('apIs.edit') }}</Button
              ><Button
                type="text"
                :disabled="!ready"
                :aria-label="
                  t('rowActions.resource', {
                    action: t(r.enabled ? 'enableDialog.disable' : 'enableDialog.enable'),
                    name: r.name,
                    id: r.id,
                  })
                "
                @click="requestStatus(r)"
                >{{ r.enabled ? t('enableDialog.disable') : t('enableDialog.enable') }}</Button
              >
            </template>
          </template>
        </DataTable>
        <EmptyState v-else
          ><Button
            v-if="search || developerId || applicationId"
            @click="resetFilters"
            >{{ t('apiUx.clearFilters') }}</Button
          ></EmptyState
        >
      </div>
    </section>
    <template #dialogs>
      <WorkspaceDrawer
        :visible="!!record && ['ready', 'refreshing', 'stale'].includes(status)"
        :title="t('applications.editApplication')"
        :width="'min(640px, 100vw)'"
        :unmount-on-close="false"
        :busy="saving"
        @cancel="closeApplication"
      >
        <template v-if="record">
          <PageRefreshNotice :disabled="saving" />
          <div class="application-summary">
            <span class="muted">{{ t('developerDetails.developer') }}</span>
            <span>{{ record.developer }}</span>
            <StatusText
              :status="record.enabled ? 'success' : 'normal'"
              :text="record.enabled ? t('common.enabled') : t('common.disabled')"
            />
            <CopyButton
              :name="t('applications.applicationId')"
              :value="record.id"
            />
          </div>
          <ApplicationAccess
            :key="record.id"
            :application="record.id"
            v-if="
              ready &&
              access.can('applications:read', 'application', record.id) &&
              access.can('developers:read') &&
              access.can('services:read') &&
              access.can('apis:read')
            "
          />
          <Form
            id="console-application-form"
            class="application-form"
            :model="record"
            layout="vertical"
            @submit="save"
          >
            <DisplayMetadataField
              required
              v-model="record.name"
              field="name"
              :label="t('common.name')"
              :placeholder="t('applications.nameExample')"
              :limit="displayNameLimit"
            />
            <DisplayMetadataField
              multiline
              v-model="record.description"
              field="description"
              :label="t('common.description')"
              :placeholder="t('applications.descriptionExample')"
              :limit="displayDescriptionLimit"
            />
            <h3>{{ t('applications.security') }}</h3>
            <FormItem
              :label="t('applications.ipAllowlist')"
              :help="t('applications.leaveBlankToAllowRequestsFromAnySource')"
            >
              <NetworkList v-model="record.ip" />
            </FormItem>
            <GovernanceEditor v-model="record.governance" />
            <Alert
              v-if="!ready || recordChanged"
              type="warning"
              role="status"
              >{{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}</Alert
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
            type="primary"
            html-type="submit"
            form="console-application-form"
            :disabled="!ready || recordChanged"
            :loading="saving"
            >{{ t('common.save') }}</Button
          ></template
        >
      </WorkspaceDrawer>
      <EnableDialog
        v-if="pendingStatus"
        entity="applications"
        :item="pendingStatus"
        :blocked="!ready || statusChanged"
        :changed="ready && statusChanged"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>

<style scoped>
.application-summary {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
  overflow-wrap: anywhere;
}
.application-summary .copy-button {
  margin-inline-start: auto;
}
.application-form {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
}
.application-form :deep(.arco-form-item) {
  margin: 0;
}
.application-form h3 {
  padding-top: 20px;
  border-block-start: 1px solid var(--line);
}
</style>
