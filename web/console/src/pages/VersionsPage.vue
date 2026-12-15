<script setup lang="ts">
import { ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Version } from '../consoleAPI'
const { data: versions, busy, error, refresh } = usePageData(() => admin.list<Version>('versions'), [])
const { busy: saving, error: actionError, run } = useAction()
const record = ref<{ id?: number; note: string }>()
function openRelease(id?: number) {
  actionError.value = ''
  record.value = { id, note: '' }
}
function save() {
  const entry = record.value
  if (!entry) return
  return run(async () => {
    await admin.send(entry.id ? 'versions/' + entry.id + '/rollback' : 'publish', 'POST', {
      note: entry.note,
    })
    record.value = undefined
    void refresh()
  }, '操作已完成')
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
      <Button type="primary" @click="openRelease()">发布版本</Button>
    </template>
    <section class="panel">
      <div class="table-wrap">
        <DataTable
          v-if="versions.length"
          :rows="versions"
          :columns="['版本', '时间 / 备注', '发布人', '路由', '状态', '操作']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>#{{ r.id }}</strong></template
            >
            <template v-if="column === 1"
              >{{ timestamp(r.created_at) }}<small>{{ r.note || '—' }}</small></template
            >
            <template v-if="column === 2">{{ r.actor }}</template>
            <template v-if="column === 3">{{ r.route_count }}</template>
            <template v-if="column === 4"
              ><span class="pill" :class="r.active ? 'good' : ''">{{
                r.active ? '当前版本' : '历史版本'
              }}</span></template
            >
            <template v-if="column === 5"
              ><Button v-if="!r.active" type="text" @click="openRelease(r.id)">回滚至此版本</Button></template
            >
          </template>
        </DataTable>
        <EmptyState v-else title="尚无发布版本" detail="完成草稿配置后发布，网关将使用该版本处理请求。" />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="record.id ? '回滚至版本 #' + record.id : '发布 API 版本'"
        :submit="record.id ? '确认回滚' : '发布版本'"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <p class="muted">
          {{
            record.id
              ? '恢复此版本的路由与映射，已撤销的应用授权仍保持撤销。'
              : '以当前启用的草稿创建发布快照。'
          }}
        </p>
        <label>操作备注<textarea v-model="record.note" rows="3" maxlength="500"></textarea></label>
      </Modal>
    </template>
  </PageView>
</template>
