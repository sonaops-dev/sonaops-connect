<script setup lang="ts">
import { ref } from 'vue'
import { Button, Descriptions, DescriptionsItem, Drawer } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { usePageData } from '../../../shared/src/pageData'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Audit } from '../consoleAPI'
const selected = ref<Audit>()
const { data: audits, busy, error, refresh } = usePageData(() => admin.list<Audit>('audit'), [])
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <section class="panel">
      <div class="table-wrap">
        <DataTable v-if="audits.length" :rows="audits" :columns="['Time', 'Actor', 'Action', 'Subject', 'Request', 'Actions']">
          <template #default="{ row: r, column }">
            <template v-if="column === 0">{{ timestamp(r.occurred_at) }}</template>
            <template v-if="column === 1">
              <strong>{{ r.operator_subject || r.actor }}</strong>
              <small v-if="r.operator_issuer">{{ r.operator_issuer }}</small>
              <small v-if="r.oauth_client_id">{{ r.oauth_client_id }}</small>
              <small v-if="r.credential_id">Credential {{ r.credential_id }}</small>
            </template>
            <template v-if="column === 2"
              ><code>{{ r.action }}</code></template
            >
            <template v-if="column === 3">{{ r.subject }}</template>
            <template v-if="column === 4"><code v-if="r.request_id">{{ r.request_id }}</code></template>
            <Button v-if="column === 5" type="text" @click="selected = r">View details</Button>
          </template>
        </DataTable>
        <EmptyState v-else title="No audit events yet" detail="Administrative and security events will appear here." />
      </div>
    </section>
    <Drawer :visible="!!selected" title="Audit event details" :width="'min(560px, 100vw)'" :footer="false" unmount-on-close @cancel="selected = undefined">
      <Descriptions v-if="selected" :column="1" bordered>
        <DescriptionsItem label="Time">{{ timestamp(selected.occurred_at) }}</DescriptionsItem>
        <DescriptionsItem label="Action"><code>{{ selected.action }}</code></DescriptionsItem>
        <DescriptionsItem label="Subject">{{ selected.subject || '—' }}</DescriptionsItem>
        <DescriptionsItem label="Actor">{{ selected.actor || '—' }}</DescriptionsItem>
        <DescriptionsItem label="Actor type">{{ selected.actor_type || '—' }}</DescriptionsItem>
        <DescriptionsItem label="Operator subject">{{ selected.operator_subject || '—' }}</DescriptionsItem>
        <DescriptionsItem label="Operator issuer">{{ selected.operator_issuer || '—' }}</DescriptionsItem>
        <DescriptionsItem label="OAuth client ID">{{ selected.oauth_client_id || '—' }}</DescriptionsItem>
        <DescriptionsItem label="Credential ID">{{ selected.credential_id || '—' }}</DescriptionsItem>
        <DescriptionsItem label="Request ID"><code>{{ selected.request_id || '—' }}</code></DescriptionsItem>
      </Descriptions>
    </Drawer>
  </PageView>
</template>
<style scoped>
code { overflow-wrap: anywhere; }
</style>
