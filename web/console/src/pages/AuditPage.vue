<script setup lang="ts">
import { descriptionText } from '../../../shared/src/typography'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import { locale, t, type MessageKey } from '../../../shared/src/locale'
import { computed, ref, watch } from 'vue'
import { Select, Button, Descriptions, DescriptionsItem } from '@arco-design/web-vue'
import ListToolbar from '../../../shared/src/ListToolbar.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
const emit = defineEmits<{ navigate: [name: string] }>()
const upstream = computed(() => props.params.get('upstream_id') || '')
import { admin } from '../consoleAPI'
import type { Audit } from '../consoleAPI'
const selected = ref<Audit>()
const actionLabels: Record<string, MessageKey> = {
  'api.created': 'audit.createdApi',
  'api.updated': 'audit.updatedApi',
  'application.created': 'audit.createdApplication',
  'application.updated': 'audit.updatedApplication',
  'developer.created': 'audit.createdDeveloper',
  'developer.updated': 'audit.updatedDeveloper',
  'schema.published': 'audit.publishedSchema',
  'upstream.metadata_updated': 'audit.updatedUpstreamMetadata',
  'upstream.configuration_updated': 'audit.savedUpstreamConfiguration',
  'upstream.tested': 'audit.testedUpstreamConnection',
  'upstream.applied': 'audit.appliedUpstreamConfiguration',
  'upstream.restored-draft': 'audit.restoredPendingUpstreamConfiguration',
  'management.resource_permissions.updated': 'audit.updatedPermissions',
}
function displayAction(action: string) {
  return Object.hasOwn(actionLabels, action) ? t(actionLabels[action]!) : action
}
const {
  data: audits,
  busy,
  error,
  refresh,
  status,
} = usePageData(
  () =>
    admin.list<Audit>(
      upstream.value ? 'audit?' + new URLSearchParams({ upstream_id: upstream.value }) : 'audit',
    ),
  [],
)
const action = ref('')
watch(upstream, () => {
  action.value = ''
  selected.value = undefined
  audits.value = []
  void refresh()
})
const options = computed(() =>
  Array.from(new Set(audits.value.map((a) => a.action)), (value) => ({
    value,
    label: displayAction(value),
  })),
)
const rows = computed(() =>
  action.value ? audits.value.filter((a) => a.action === action.value) : audits.value,
)
providePageVisibility(status, refresh)
watch(
  status,
  (value) => {
    if (value === 'unauthenticated' || value === 'forbidden') selected.value = undefined
  },
  { flush: 'sync' },
)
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
    <section class="panel list-surface">
      <ListToolbar>
        <Button
          v-if="upstream"
          @click="emit('navigate', 'audit')"
          >{{
            locale === 'zh-CN' ? '仅此上游 · 清除筛选' : 'This upstream only · Clear filter'
          }}</Button
        >
        <Select
          v-model="action"
          allow-search
          allow-clear
          :options="options"
          :aria-label="t('audit.action')"
          :placeholder="t('audit.action')"
          class="list-toolbar__field"
        />
      </ListToolbar>
      <div class="table-wrap">
        <DataTable
          :action-column-width="132"
          v-if="rows.length"
          :key="action"
          :rows="rows"
          :columns="[
            t('audit.time'),
            t('audit.actor'),
            t('audit.action'),
            t('audit.subject'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row: r, column, index }">
            <template v-if="column === 0">{{ timestamp(r.occurred_at) }}</template>
            <template v-if="column === 1">
              <span>{{ r.operator_subject || r.actor }}</span>
            </template>
            <template v-if="column === 2">{{ displayAction(r.action) }}</template>
            <template v-if="column === 3">{{ r.subject_name || '-' }}</template>
            <Button
              v-if="column === 4"
              type="text"
              :aria-label="
                t('audit.viewEventDetails', {
                  action: displayAction(r.action),
                  subject: r.subject_name || r.subject,
                  actor: r.operator_subject || r.actor,
                  time: timestamp(r.occurred_at),
                  request: r.request_id || '-',
                  row: index + 1,
                })
              "
              @click="selected = r"
              >{{ t('audit.viewDetails') }}</Button
            >
          </template>
        </DataTable>
        <EmptyState v-else />
      </div>
    </section>
    <WorkspaceDrawer
      :visible="!!selected"
      :title="t('audit.auditEventDetails')"
      :width="'min(560px, 100vw)'"
      unmount-on-close
      @cancel="selected = undefined"
    >
      <Descriptions
        v-bind="descriptionText"
        v-if="selected"
        :column="1"
        bordered
      >
        <DescriptionsItem :label="t('audit.time')">{{
          timestamp(selected.occurred_at)
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.action')"
          ><code>{{ selected.action }}</code></DescriptionsItem
        >
        <DescriptionsItem :label="t('audit.subject')">{{
          selected.subject || '-'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.actor')">{{ selected.actor || '-' }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.actorType')">{{
          selected.actor_type || '-'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.operatorSubject')">{{
          selected.operator_subject || '-'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.operatorIssuer')">{{
          selected.operator_issuer || '-'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.oauthClientId')">{{
          selected.oauth_client_id || '-'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.credentialId')">{{
          selected.credential_id || '-'
        }}</DescriptionsItem>
        <DescriptionsItem :label="t('audit.requestId')"
          ><code>{{ selected.request_id || '-' }}</code></DescriptionsItem
        >
      </Descriptions>
    </WorkspaceDrawer>
  </PageView>
</template>
<style scoped>
code {
  overflow-wrap: anywhere;
}
</style>
