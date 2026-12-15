<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { ref } from 'vue'
import type { Application } from '../../shared/src/api'
import { request, timestamp } from '../../shared/src/api'
import { useAction, usePageData } from '../../shared/src/pageData'
import Modal from '../../shared/src/Modal.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import DataTable from '../../shared/src/DataTable.vue'

interface Credential {
  id: string
  created_at: string
  revoked_at?: string
}
interface Issued {
  app_key: string
  app_secret: string
  credential_id: string
}

const props = defineProps<{ application: Application }>()
const emit = defineEmits<{ close: [] }>()
const base = '/auth/apps/' + props.application.id + '/credentials'
const {
  data: credentials,
  busy: credentialsLoading,
  error: listError,
  refresh,
} = usePageData(async () => (await request<Credential[]>(base)) ?? [], [])
const { busy: mutationBusy, error, run } = useAction()
const issued = ref<Issued>()
const pending = ref<Credential>()
function createCredential() {
  issued.value = undefined
  return run(async () => {
    issued.value = await request<Issued>(base, 'POST')
    await refresh()
  })
}
function confirmRevoke(row: Credential) {
  issued.value = undefined
  error.value = ''
  pending.value = row
}
function revoke() {
  const entry = pending.value
  if (!entry) return
  return run(async () => {
    await request(base + '/' + entry.id, 'DELETE')
    pending.value = undefined
    await refresh()
  }, '凭证已撤销')
}
</script>

<template>
  <Modal
    v-if="pending"
    title="撤销应用凭证"
    submit="确认撤销"
    :busy="mutationBusy"
    :error="error"
    @close="pending = undefined"
    @submit="revoke"
  >
    <p>
      凭证 <code>{{ pending.id }}</code> 撤销后，使用它签出的现有令牌将失去访问权限。
    </p>
  </Modal>
  <Modal v-else title="应用凭证" :busy="mutationBusy" :error="error || listError" wide @close="emit('close')">
    <div class="action-row">
      <strong>{{ application.name }}</strong><Button
        type="primary"
        :disabled="
          credentialsLoading ||
          mutationBusy ||
          !application.enabled ||
          credentials.filter((row) => !row.revoked_at).length >= 2
        "
        @click="createCredential()"
        >生成新凭证</Button
      >
    </div>
    <p>系统允许同时使用两套有效凭证。切换后可撤销旧凭证。</p>
    <div v-if="issued" class="secret-values">
      <p><strong>AppSecret 仅在这里显示一次。</strong></p>
      <label
        >AppKey<code class="code-block">{{ issued.app_key }}</code></label
      ><label
        >AppSecret<code class="code-block">{{ issued.app_secret }}</code></label
      ><Button @click="issued = undefined">我已保存，移除显示</Button>
    </div>
    <p v-if="credentialsLoading" class="loading" role="status">正在加载凭证…</p>
    <EmptyState v-else-if="!credentials.length" title="暂无应用凭证" />
    <div v-else class="table-wrap">
      <DataTable :rows="credentials" :columns="['凭证 ID', '创建时间', '状态', '操作']">
        <template #default="{ row, column }">
          <template v-if="column === 0"
            ><code>{{ row.id }}</code></template
          >
          <template v-if="column === 1">{{ timestamp(row.created_at) }}</template>
          <template v-if="column === 2"
            ><span class="pill" :class="row.revoked_at ? '' : 'good'">{{
              row.revoked_at ? '已撤销' : '有效'
            }}</span></template
          >
          <template v-if="column === 3"
            ><Button v-if="!row.revoked_at" type="text" status="danger" @click="confirmRevoke(row)"
              >撤销</Button
            ></template
          >
        </template>
      </DataTable>
    </div>
  </Modal>
</template>
