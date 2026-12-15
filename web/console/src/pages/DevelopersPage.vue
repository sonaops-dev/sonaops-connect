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
import { admin } from '../consoleAPI'
import type { Developer } from '../consoleAPI'
const { data: developers, busy, error, refresh } = usePageData(() => admin.list<Developer>('developers'), [])
const { busy: saving, error: actionError, run } = useAction()
const record = ref<{ name: string; email: string; kind: string }>()
const reinvite = ref<Developer>()
const secret = ref('')
function openDeveloper() {
  actionError.value = ''
  record.value = { name: '', email: '', kind: 'individual' }
}
function openInvite(row: Developer) {
  actionError.value = ''
  reinvite.value = row
}
function save() {
  const entry = record.value
  const existing = reinvite.value
  if (!entry && !existing) return
  return run(async () => {
    const invite = existing
      ? await admin.send<{ invite_token: string }>('developers/' + existing.id + '/invite', 'POST')
      : await admin.send<{ invite_token: string }>('developers', 'POST', entry)
    record.value = undefined
    reinvite.value = undefined
    secret.value = invite.invite_token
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
      <Button type="primary" @click="openDeveloper">邀请开发者</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="搜索当前列表" aria-label="搜索当前列表" />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="developers.filter((r) => matches([r.name, r.email])).length"
          :rows="developers.filter((r) => matches([r.name, r.email]))"
          :columns="['名称 / 邮箱', '类型', '状态', '操作']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong
              ><small>{{ r.email }}</small></template
            >
            <template v-if="column === 1">{{ r.kind === 'organization' ? '组织' : '个人' }}</template>
            <template v-if="column === 2"
              ><span class="pill" :class="r.enabled ? 'good' : ''">{{
                r.enabled ? '启用' : '停用'
              }}</span></template
            >
            <template v-if="column === 3"
              ><div class="table-actions">
                <Button v-if="r.invite_pending && r.enabled" type="text" @click="openInvite(r)"
                  >重新邀请</Button
                ><Button type="text" @click="toggle(r.id, r.name, r.enabled)">{{
                  r.enabled ? '停用' : '启用'
                }}</Button>
              </div></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? '没有匹配的开发者' : '尚无开发者'"
          detail="邀请个人或组织在开发者门户注册。"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="'邀请开发者'"
        submit="生成邀请"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <label>名称<input v-model="record.name" required maxlength="120" /></label>
        <label>邮箱<input v-model="record.email" required type="email" /></label>
        <label
          >类型<select v-model="record.kind">
            <option value="individual">个人</option>
            <option value="organization">组织</option>
          </select></label
        > </Modal
      ><Modal
        v-if="reinvite"
        :title="'重新签发邀请'"
        submit="生成邀请"
        :busy="saving"
        :error="actionError"
        @close="reinvite = undefined"
        @submit="save"
      >
        <p>
          为 <strong>{{ reinvite.email }}</strong> 生成新令牌。接受邀请后，开发者将使用原账号登录。
        </p>
      </Modal>
      <Modal v-if="secret" title="开发者邀请令牌" :busy="false" @close="secret = ''">
        <div class="secret-values">
          <p>仅在本次显示。通过可信渠道交给对应开发者，在门户选择「我有邀请令牌」完成注册。</p>
          <code class="code-block">{{ secret }}</code>
        </div> </Modal
      ><EnableDialog
        v-if="pendingStatus"
        entity="developers"
        :item="pendingStatus"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>
