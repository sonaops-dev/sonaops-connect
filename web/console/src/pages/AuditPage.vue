<script setup lang="ts">
import { vDialogFocus } from '../../../shared/src/dialogFocus'
import { t } from '../../../shared/src/locale'
import { ref, watch } from 'vue'
import { Button, Descriptions, DescriptionsItem, Drawer } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Audit } from '../consoleAPI'
const selected = ref<Audit>()
const {
  data: audits,
  busy,
  error,
  refresh,
  status,
} = usePageData(() => admin.list<Audit>('audit'), [])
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
    :title="props.heading.title"
    :description="props.heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <section class="panel">
      <div class="table-wrap">
        <DataTable
          v-if="audits.length"
          :rows="audits"
          :columns="[
            t('audit.time'),
            t('audit.actor'),
            t('audit.action'),
            t('audit.subject'),
            t('audit.request'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row: r, column, index }">
            <template v-if="column === 0">{{ timestamp(r.occurred_at) }}</template>
            <template v-if="column === 1">
              <strong>{{ r.operator_subject || r.actor }}</strong>
              <small v-if="r.operator_issuer">{{ r.operator_issuer }}</small>
              <small v-if="r.oauth_client_id">{{ r.oauth_client_id }}</small>
              <small v-if="r.credential_id"
                >{{ t('audit.credential') }} {{ r.credential_id }}</small
              >
            </template>
            <template v-if="column === 2"
              ><code>{{ r.action }}</code></template
            >
            <template v-if="column === 3">{{ r.subject }}</template>
            <template v-if="column === 4"
              ><code v-if="r.request_id">{{ r.request_id }}</code></template
            >
            <Button
              v-if="column === 5"
              type="text"
              :aria-label="
                t('audit.viewEventDetails', {
                  action: r.action,
                  subject: r.subject,
                  actor: r.operator_subject || r.actor,
                  time: timestamp(r.occurred_at),
                  request: r.request_id || '—',
                  row: index + 1,
                })
              "
              @click="selected = r"
              >{{ t('audit.viewDetails') }}</Button
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="t('audit.noAuditEventsYet')"
          :detail="t('audit.administrativeAndSecurityEventsWillAppearHere')"
        />
      </div>
    </section>
    <Drawer
      :visible="!!selected"
      :title="t('audit.auditEventDetails')"
      :width="'min(560px, 100vw)'"
      :footer="false"
      :closable="false"
      unmount-on-close
      @cancel="selected = undefined"
    >
      <section
        v-if="selected"
        v-dialog-focus
        tabindex="-1"
        role="dialog"
        aria-modal="true"
        :aria-label="t('audit.auditEventDetails')"
      >
        <Descriptions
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
            selected.subject || '—'
          }}</DescriptionsItem>
          <DescriptionsItem :label="t('audit.actor')">{{ selected.actor || '—' }}</DescriptionsItem>
          <DescriptionsItem :label="t('audit.actorType')">{{
            selected.actor_type || '—'
          }}</DescriptionsItem>
          <DescriptionsItem :label="t('audit.operatorSubject')">{{
            selected.operator_subject || '—'
          }}</DescriptionsItem>
          <DescriptionsItem :label="t('audit.operatorIssuer')">{{
            selected.operator_issuer || '—'
          }}</DescriptionsItem>
          <DescriptionsItem :label="t('audit.oauthClientId')">{{
            selected.oauth_client_id || '—'
          }}</DescriptionsItem>
          <DescriptionsItem :label="t('audit.credentialId')">{{
            selected.credential_id || '—'
          }}</DescriptionsItem>
          <DescriptionsItem :label="t('audit.requestId')"
            ><code>{{ selected.request_id || '—' }}</code></DescriptionsItem
          >
        </Descriptions>
        <div class="dialog-actions">
          <Button @click="selected = undefined">{{ t('common.close') }}</Button>
        </div>
      </section>
    </Drawer>
  </PageView>
</template>
<style scoped>
code {
  overflow-wrap: anywhere;
}
</style>
