<script setup lang="ts">
import { computed, ref } from 'vue'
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
import { admin } from '../consoleAPI'
import type { Upstream } from '../consoleAPI'

const { data, busy, error, refresh } = usePageData(
  async () => {
    const [upstreams, targets] = await Promise.all([
      admin.list<Upstream>('upstreams'),
      admin.list<string>('targets'),
    ])
    return { upstreams, targets }
  },
  { upstreams: [], targets: [] },
)
const upstreams = computed(() => data.value.upstreams)
const targets = computed(() => data.value.targets)
const { busy: saving, error: actionError, run } = useAction()
const record = ref<{ name: string; target: string }>()
function open() {
  actionError.value = ''
  record.value = { name: '', target: '' }
}
function save() {
  const entry = record.value
  if (!entry) return
  return run(async () => {
    await admin.send('upstreams', 'POST', entry)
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
    <template #actions>
      <Button type="primary" @click="open">注册上游</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="搜索当前列表" aria-label="搜索当前列表" />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="upstreams.filter((r) => matches([r.name, r.target])).length"
          :rows="upstreams.filter((r) => matches([r.name, r.target]))"
          :columns="['上游名称', '部署目标', '状态', '操作']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong></template
            >
            <template v-if="column === 1"
              ><code>{{ r.target }}</code></template
            >
            <template v-if="column === 2"
              ><span class="pill" :class="r.enabled ? 'good' : ''">{{
                r.enabled ? '启用' : '停用'
              }}</span></template
            >
            <template v-if="column === 3"
              ><Button type="text" @click="toggle(r.id, r.name, r.enabled)">{{
                r.enabled ? '停用' : '启用'
              }}</Button></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? '没有匹配的上游' : '尚未注册上游'"
          :detail="targets.length ? '从已允许的部署目标中选择一个上游。' : '请先在部署配置中添加上游目标。'"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="'注册上游'"
        submit="注册"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <label>上游名称<input v-model="record.name" required maxlength="120" /></label>
        <label
          >部署目标<select v-model="record.target" required>
            <option value="" disabled>选择目标</option>
            <option v-for="target in targets" :key="target">{{ target }}</option></select
          ><small v-if="!targets.length">部署配置尚未注册可选上游。</small></label
        > </Modal
      ><EnableDialog
        v-if="pendingStatus"
        entity="upstreams"
        :item="pendingStatus"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>
