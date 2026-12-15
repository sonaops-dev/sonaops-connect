<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { timestamp, permissionLabels } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import type { APIRoute, Application, Permission } from '../../../shared/src/api'
import { admin } from '../consoleAPI'
const { data, busy, error, refresh } = usePageData(
  async () => {
    const [permissions, applications, apis] = await Promise.all([
      admin.list<Permission>('permissions'),
      admin.list<Application>('applications'),
      admin.list<APIRoute>('apis'),
    ])
    return { permissions, applications, apis }
  },
  { permissions: [], applications: [], apis: [] },
)
const permissions = computed(() => data.value.permissions)
const applications = computed(() => data.value.applications)
const apis = computed(() => data.value.apis)
const { busy: saving, error: actionError, run } = useAction()
const record = ref<{ application_id: string; api_id: string; state: string; note: string; subject: string }>()
function openPermission(state: string, row?: Permission) {
  actionError.value = ''
  record.value = {
    application_id: row?.application_id ?? '',
    api_id: row?.api_id ?? '',
    state,
    note: '',
    subject: row ? (row.application_name || row.application_id) + ' / ' + (row.api_name || row.api_id) : '',
  }
}
function save() {
  if (!record.value) return
  const { subject: _, ...payload } = record.value
  return run(async () => {
    await admin.send('permissions', 'POST', payload)
    record.value = undefined
    void refresh()
  }, 'Changes saved')
}

const { search, matches } = useSearch()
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
      <Button type="primary" @click="openPermission('granted')">Grant access</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="Filter this list" aria-label="Filter this list" />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="
            permissions.filter((r) =>
              matches([r.application_name, r.api_name, permissionLabels[r.state], r.note]),
            ).length
          "
          :rows="
            permissions.filter((r) =>
              matches([r.application_name, r.api_name, permissionLabels[r.state], r.note]),
            )
          "
          :columns="['Application', 'API', 'Status', 'Updated / Notes', 'Actions']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0">{{ r.application_name || r.application_id }}</template>
            <template v-if="column === 1">{{ r.api_name || r.api_id }}</template>
            <template v-if="column === 2"
              ><span
                class="pill"
                :class="r.state === 'granted' ? 'good' : r.state === 'pending' ? 'warn' : ''"
                >{{ permissionLabels[r.state] }}</span
              ></template
            >
            <template v-if="column === 3"
              >{{ timestamp(r.updated_at) }}<small v-if="r.note">{{ r.note }}</small></template
            >
            <template v-if="column === 4"
              ><div class="table-actions">
                <Button v-if="r.state !== 'granted'" type="text" @click="openPermission('granted', r)"
                  >Grant</Button
                ><Button
                  v-if="r.state === 'pending'"
                  type="text"
                  status="danger"
                  @click="openPermission('rejected', r)"
                  >Reject</Button
                ><Button
                  v-if="r.state === 'granted'"
                  type="text"
                  status="danger"
                  @click="openPermission('revoked', r)"
                  >Revoke</Button
                >
              </div></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? 'No matching permissions' : 'No application permissions yet'"
          detail="Developers can request access in the portal. Administrators can grant it directly."
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="
          record.state === 'granted'
            ? 'Grant API access'
            : record.state === 'rejected'
              ? 'Reject request'
              : 'Revoke API access'
        "
        submit="Confirm"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <template v-if="!record.subject">
          <label
            >Application<select v-model="record.application_id" required>
              <option value="" disabled>Select application</option>
              <option v-for="r in applications.filter((r) => r.enabled)" :key="r.id" :value="r.id">
                {{ r.name }}
              </option>
            </select></label
          >
          <label
            >API<select v-model="record.api_id" required>
              <option value="" disabled>Select API</option>
              <option v-for="r in apis.filter((r) => r.enabled)" :key="r.id" :value="r.id">
                {{ r.name }}
              </option>
            </select></label
          >
        </template>
        <p v-else>{{ record.subject }}</p>
        <label>Decision notes<textarea v-model="record.note" rows="3" maxlength="500"></textarea></label>
      </Modal>
    </template>
  </PageView>
</template>
