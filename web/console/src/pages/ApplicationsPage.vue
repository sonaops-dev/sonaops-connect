<script setup lang="ts">
import PageRefreshNotice from '../../../shared/src/PageRefreshNotice.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import GovernanceEditor from '../../../shared/src/GovernanceEditor.vue'
import { t } from '../../../shared/src/locale'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  Alert,
  Button,
  Descriptions,
  DescriptionsItem,
  Divider,
  Form,
  FormItem,
  Input,
  Badge,
  Tag,
  Textarea,
} from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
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
function canLeave() {
  return (
    !saving.value &&
    (!dirty.value || window.confirm(t('applications.discardUnsavedApplicationChanges')))
  )
}
defineExpose({ canLeave })
function closeApplication() {
  if (!saving.value && canLeave()) record.value = undefined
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
    developer: row.developer_name || row.developer_id,
    enabled: row.enabled,
  }
  initialRecord.value = JSON.stringify(record.value)
}
function save() {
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
const developerId = computed(() => props.params.get('developer') ?? '')
const developerLabel = computed(
  () =>
    applications.value.find((row) => row.developer_id === developerId.value)?.developer_name ||
    developerId.value,
)
const filtered = computed(() =>
  applications.value.filter(
    (row) =>
      (!developerId.value || row.developer_id === developerId.value) &&
      matches([row.name, row.id, row.developer_name]),
  ),
)
function resetFilters() {
  clearSearch()
  if (developerId.value) location.hash = '#applications'
}
</script>

<template>
  <PageView
    layout="list"
    :title="props.heading.title"
    :description="props.heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="status === 'initial-error' ? refresh : undefined"
  >
    <section class="panel list-surface">
      <SearchForm
        :reload="refresh"
        :reload-busy="busy"
        @search="applySearch"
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
          :key="JSON.stringify([search, developerId])"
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
              ><Badge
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
            v-if="search || developerId"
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
          <Descriptions
            :column="1"
            size="small"
            class="application-summary"
          >
            <DescriptionsItem :label="t('applications.applicationId')"
              ><code>{{ record.id }}</code></DescriptionsItem
            >
            <DescriptionsItem :label="t('developerDetails.developer')">{{
              record.developer
            }}</DescriptionsItem>
            <DescriptionsItem :label="t('common.status')"
              ><Badge
                :status="record.enabled ? 'success' : 'normal'"
                :text="record.enabled ? t('common.enabled') : t('common.disabled')"
            /></DescriptionsItem>
          </Descriptions>
          <Form
            id="console-application-form"
            :model="record"
            layout="vertical"
            @submit="save"
          >
            <h3>{{ t('applications.details') }}</h3>
            <FormItem
              :label="t('common.name')"
              required
              ><Input
                v-model="record.name"
                :placeholder="t('applications.nameExample')"
                :input-attrs="{ 'aria-label': t('common.name'), required: true }"
                :max-length="120"
            /></FormItem>
            <FormItem :label="t('common.description')"
              ><Textarea
                v-model="record.description"
                :placeholder="t('applications.descriptionExample')"
                :auto-size="{ minRows: 3 }"
                :textarea-attrs="{ 'aria-label': t('common.description') }"
            /></FormItem>
            <Divider />
            <h3>{{ t('applications.security') }}</h3>
            <FormItem
              :label="t('applications.ipAllowlist')"
              :help="t('applications.leaveBlankToAllowRequestsFromAnySource')"
            >
              <Textarea
                v-model="record.ip"
                :auto-size="{ minRows: 3 }"
                :placeholder="t('applications.oneCidrRangePerLine')"
                :textarea-attrs="{ 'aria-label': t('applications.ipAllowlist') }"
              />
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
  margin-bottom: 20px;
}
h3 {
  margin: 0 0 16px;
  font-size: 16px;
}
</style>
