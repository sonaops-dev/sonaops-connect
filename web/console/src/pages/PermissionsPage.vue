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
  }, '操作已完成')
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
      <Button type="primary" @click="openPermission('granted')">直接授权</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="搜索当前列表" aria-label="搜索当前列表" />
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
          :columns="['应用', 'API', '状态', '更新时间 / 备注', '操作']"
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
                  >授权</Button
                ><Button
                  v-if="r.state === 'pending'"
                  type="text"
                  status="danger"
                  @click="openPermission('rejected', r)"
                  >拒绝</Button
                ><Button
                  v-if="r.state === 'granted'"
                  type="text"
                  status="danger"
                  @click="openPermission('revoked', r)"
                  >撤销</Button
                >
              </div></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? '没有匹配的授权记录' : '尚无应用授权记录'"
          detail="开发者可在门户申请，管理员也可直接授权。"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="
          record.state === 'granted'
            ? '授予 API 权限'
            : record.state === 'rejected'
              ? '拒绝申请'
              : '撤销 API 权限'
        "
        submit="确认"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <template v-if="!record.subject">
          <label
            >应用<select v-model="record.application_id" required>
              <option value="" disabled>选择应用</option>
              <option v-for="r in applications.filter((r) => r.enabled)" :key="r.id" :value="r.id">
                {{ r.name }}
              </option>
            </select></label
          >
          <label
            >API<select v-model="record.api_id" required>
              <option value="" disabled>选择 API</option>
              <option v-for="r in apis.filter((r) => r.enabled)" :key="r.id" :value="r.id">
                {{ r.name }}
              </option>
            </select></label
          >
        </template>
        <p v-else>{{ record.subject }}</p>
        <label>审批备注<textarea v-model="record.note" rows="3" maxlength="500"></textarea></label>
      </Modal>
    </template>
  </PageView>
</template>
