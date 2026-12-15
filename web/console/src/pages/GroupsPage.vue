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
import { admin } from '../consoleAPI'
import type { Group } from '../consoleAPI'
const { data: groups, busy, error, refresh } = usePageData(() => admin.list<Group>('groups'), [])
const { busy: saving, error: actionError, run } = useAction()
const record = ref<Group>()
function openGroup(row?: Group) {
  actionError.value = ''
  record.value = row ? { ...row } : { id: '', name: '', description: '' }
}
function save() {
  const entry = record.value
  if (!entry) return
  return run(async () => {
    await admin.send(entry.id ? 'groups/' + entry.id : 'groups', entry.id ? 'PUT' : 'POST', {
      name: entry.name,
      description: entry.description,
    })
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
      <Button type="primary" @click="openGroup()">新建分组</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="搜索当前列表" aria-label="搜索当前列表" />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="groups.filter((r) => matches([r.name, r.description])).length"
          :rows="groups.filter((r) => matches([r.name, r.description]))"
          :columns="['分组名称', '说明', '操作']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong></template
            >
            <template v-if="column === 1">{{ r.description || '—' }}</template>
            <template v-if="column === 2"><Button type="text" @click="openGroup(r)">编辑</Button></template>
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? '没有匹配的分组' : '尚无 API 分组'"
          detail="创建分组后可在新建 API 时选择。"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="record.id ? '编辑 API 分组' : '新建 API 分组'"
        submit="保存"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <label>名称<input v-model="record.name" required maxlength="120" /></label>
        <label>说明<textarea v-model="record.description" rows="3"></textarea></label>
      </Modal>
    </template>
  </PageView>
</template>
