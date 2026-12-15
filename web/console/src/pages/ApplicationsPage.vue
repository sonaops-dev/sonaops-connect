<script setup lang="ts">
import { ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import EnableDialog from '../EnableDialog.vue'
import { useEnable } from '../useEnable'
import type { Application } from '../../../shared/src/api'
import { admin } from '../consoleAPI'
const {
  data: applications,
  busy,
  error,
  refresh,
} = usePageData(() => admin.list<Application & { developer_name?: string }>('applications'), [])
const { busy: saving, error: actionError, run } = useAction()
const record = ref<{ id: string; name: string; description: string; ip: string }>()
function openApplication(row: Application) {
  actionError.value = ''
  record.value = {
    id: row.id,
    name: row.name,
    description: row.description,
    ip: (row.ip_allowlist ?? []).join('\n'),
  }
}
function save() {
  const entry = record.value
  if (!entry) return
  return run(async () => {
    await admin.send('applications/' + entry.id, 'PATCH', {
      name: entry.name,
      description: entry.description,
      ip_allowlist: entry.ip.split(/[\s,]+/).filter(Boolean),
    })
    record.value = undefined
    void refresh()
  }, '操作已完成')
}

const { pendingStatus, toggle, statusSaved } = useEnable(refresh)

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
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="搜索当前列表" aria-label="搜索当前列表" />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="applications.filter((r) => matches([r.name, r.id, r.developer_name])).length"
          :rows="applications.filter((r) => matches([r.name, r.id, r.developer_name]))"
          :columns="['应用 / AppKey', '开发者', '状态', 'IP 白名单', '操作']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong
              ><small
                ><code>{{ r.id }}</code></small
              ></template
            >
            <template v-if="column === 1">{{ r.developer_name || r.developer_id }}</template>
            <template v-if="column === 2"
              ><span class="pill" :class="r.enabled ? 'good' : ''">{{
                r.enabled ? '启用' : '停用'
              }}</span></template
            >
            <template v-if="column === 3">{{
              r.ip_allowlist?.length ? r.ip_allowlist.join(', ') : '无限制'
            }}</template>
            <template v-if="column === 4"
              ><div class="table-actions">
                <Button type="text" @click="openApplication(r)">编辑</Button
                ><Button type="text" @click="toggle(r.id, r.name, r.enabled)">{{
                  r.enabled ? '停用' : '启用'
                }}</Button>
              </div></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? '没有匹配的应用' : '尚无应用'"
          detail="开发者登录门户后即可创建应用。"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="'编辑应用'"
        submit="保存"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <label>名称<input v-model="record.name" required maxlength="120" /></label>
        <label>说明<textarea v-model="record.description" rows="3"></textarea></label>
        <label
          >IP 白名单<textarea v-model="record.ip" rows="3" placeholder="每行一个 CIDR"></textarea
          ><small>留空时允许所有来源 IP。</small></label
        > </Modal
      ><EnableDialog
        v-if="pendingStatus"
        entity="applications"
        :item="pendingStatus"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>
