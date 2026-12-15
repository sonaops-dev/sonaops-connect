<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { usePageData } from '../../../shared/src/pageData'
import { timestamp, permissionLabels } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import PermissionDialog from '../PermissionDialog.vue'
import type { APIRoute, Permission } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const { data, busy, error, refresh } = usePageData(
  async () => {
    const [permissions, apis] = await Promise.all([
      portal.list<Permission>('permissions'),
      portal.list<APIRoute>('catalog'),
    ])
    return { permissions, apis }
  },
  { permissions: [], apis: [] },
)
const permissions = computed(() => data.value.permissions)
const apis = computed(() => data.value.apis)
const applying = ref(false)
function permissionSaved() {
  applying.value = false
  void refresh()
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
      <Button type="primary" @click="applying = true">Request access</Button>
    </template>
    <section class="panel">
      <EmptyState
        v-if="!permissions.length"
        title="No API permissions yet"
        detail="Create an application and request access to the APIs it needs."
      />
      <div v-else class="table-wrap">
        <DataTable :rows="permissions" :columns="['Application', 'API', 'Status', 'Updated / Notes']">
          <template #default="{ row, column }">
            <template v-if="column === 0">{{ row.application_name || row.application_id }}</template>
            <template v-if="column === 1">{{ row.api_name || row.api_id }}</template>
            <template v-if="column === 2"
              ><span
                class="pill"
                :class="row.state === 'granted' ? 'good' : row.state === 'pending' ? 'warn' : ''"
                >{{ permissionLabels[row.state] }}</span
              ></template
            >
            <template v-if="column === 3"
              >{{ timestamp(row.updated_at) }}<small v-if="row.note">{{ row.note }}</small></template
            >
          </template>
        </DataTable>
      </div>
    </section>

    <template #dialogs>
      <PermissionDialog v-if="applying" :apis="apis" @close="applying = false" @saved="permissionSaved" />
    </template>
  </PageView>
</template>
