<script setup lang="ts">
import { computed, ref } from 'vue'
import { Select } from '@arco-design/web-vue'
import { admin } from './consoleAPI'
import { useConsoleAccess } from './access'
import { t } from '../../shared/src/locale'
import { usePageData, type PageHeading } from '../../shared/src/pageData'
import { endpointState, type EventEndpoint } from '../../shared/src/webhook'
import WebhookDeliveries from '../../shared/src/WebhookDeliveries.vue'
import DataTable from '../../shared/src/DataTable.vue'
import PageView from '../../shared/src/PageView.vue'
defineProps<{ heading: PageHeading; history: boolean }>()
const access = useConsoleAccess()
const { data, status, refresh, error } = usePageData(
  () => admin.list<EventEndpoint>('event-endpoints'),
  [],
)
const id = ref('')
const selected = computed(() => data.value.find((row) => row.id === id.value))
const deliveries = ref<InstanceType<typeof WebhookDeliveries>>()
defineExpose({ canLeave: async () => !deliveries.value?.isBusy() })
</script>
<template>
  <PageView
    :title="heading.title"
    :load-status="status"
    :load-error="error"
    :reload="refresh"
    :reload-disabled="deliveries?.isBusy()"
  >
    <template v-if="history">
      <div class="control-field">
        <span>{{ t('wh.event-endpoints') }}</span>
        <Select
          :aria-label="t('wh.event-endpoints')"
          v-model="id"
          allow-search
          :placeholder="t('wh.event-endpoints')"
          :options="data.map((e) => ({ label: e.application_id + ' · ' + e.url, value: e.id }))"
          :disabled="deliveries?.isBusy()"
        />
      </div>
      <WebhookDeliveries
        v-if="selected"
        ref="deliveries"
        :key="selected.id"
        :api="admin"
        :endpoint="selected"
        :replay="
          status === 'ready' && access.can('events:replay', 'application', selected.application_id)
        "
      />
    </template>
    <DataTable
      v-else
      :rows="data"
      :columns="[
        t('webhookDelivery.url'),
        t('applications.applicationId'),
        t('wh.developer'),
        t('wh.revision'),
        t('common.status'),
        t('wh.event-types'),
      ]"
    >
      <template #default="{ row, column }">
        <code v-if="column === 0">{{ row.url }}</code>
        <code v-if="column === 1">{{ row.application_id }}</code>
        <code v-if="column === 2">{{ row.developer_id }}</code>
        <span v-if="column === 3">{{ row.revision }}</span>
        <span v-if="column === 4">{{ t(endpointState(row)) }}</span>
        <span v-if="column === 5">{{ row.event_type_ids.length }}</span>
      </template></DataTable
    >
  </PageView>
</template>
