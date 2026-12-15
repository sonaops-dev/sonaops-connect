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
import { Plus } from '@lucide/vue'
import RouteForm from '../RouteForm.vue'
import { admin } from '../consoleAPI'
import type { Group, Upstream } from '../consoleAPI'
import type { APIRoute } from '../../../shared/src/api'

const { data, busy, error, refresh } = usePageData(
  async () => {
    const [apis, groups, upstreams] = await Promise.all([
      admin.list<APIRoute>('apis'),
      admin.list<Group>('groups'),
      admin.list<Upstream>('upstreams'),
    ])
    return { apis, groups, upstreams }
  },
  { apis: [], groups: [], upstreams: [] },
)
const apis = computed(() => data.value.apis)
const groups = computed(() => data.value.groups)
const upstreams = computed(() => data.value.upstreams)
const { busy: saving, error: actionError, run } = useAction()
const route = ref<APIRoute>()
const routeID = ref('')
const importDraft = ref<{ group_id: string; upstream_id: string; document: string }>()
function newRoute(): APIRoute {
  return {
    name: '',
    description: '',
    group_id: '',
    upstream_id: '',
    method: 'GET',
    path: '/openapi/',
    upstream_method: 'GET',
    upstream_path: '/',
    timeout_ms: 2000,
    rate_per_minute: 60,
    request: [],
    response: [],
    errors: [],
  }
}

function openRoute(row?: APIRoute) {
  actionError.value = ''
  routeID.value = row?.id ?? ''
  if (!row) {
    route.value = newRoute()
    return
  }
  const { id: _id, enabled: _enabled, published: _published, group: _group, target: _target, ...spec } = row
  const fields: APIRoute = JSON.parse(JSON.stringify(spec))
  route.value = {
    ...fields,
    request: fields.request ?? [],
    response: fields.response ?? [],
    errors: fields.errors ?? [],
  }
}
function openImport() {
  actionError.value = ''
  importDraft.value = { group_id: '', upstream_id: '', document: '' }
}
async function readDocument(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  const draft = importDraft.value
  if (!file || !draft) return
  if (file.size > 512 * 1024) {
    actionError.value = 'OpenAPI 文件大小请控制在 512 KB 以内。'
    return
  }
  draft.document = await file.text()
}
function saveRoute() {
  if (!route.value) return
  return run(async () => {
    const id = routeID.value
    await admin.send(id ? 'apis/' + id : 'apis', id ? 'PUT' : 'POST', route.value)
    route.value = undefined
    void refresh()
  }, '操作已完成')
}
function importRoutes() {
  if (!importDraft.value) return
  return run(async () => {
    await admin.send('import', 'POST', importDraft.value)
    importDraft.value = undefined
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
      <Button @click="openImport">导入 OpenAPI</Button
      ><Button type="primary" @click="openRoute()"><Plus :size="15" /> 新建 API</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="搜索当前列表" aria-label="搜索当前列表" />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="apis.filter((r) => matches([r.name, r.path, r.group])).length"
          :rows="apis.filter((r) => matches([r.name, r.path, r.group]))"
          :columns="['名称 / 路由', '分组', '发布与启用状态', '请求限流', '操作']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong
              ><small class="path"
                ><span class="pill">{{ r.method }}</span
                ><code>{{ r.path }}</code></small
              ></template
            >
            <template v-if="column === 1">{{ r.group || '—' }}</template>
            <template v-if="column === 2"
              ><span class="pill" :class="r.published ? 'good' : 'warn'">{{
                r.published ? '已发布' : '草稿'
              }}</span>
              <span class="pill" :class="r.enabled ? 'good' : ''">{{
                r.enabled ? '启用' : '停用'
              }}</span></template
            >
            <template v-if="column === 3">{{ r.rate_per_minute }} / 分钟</template>
            <template v-if="column === 4"
              ><div class="table-actions">
                <Button type="text" @click="openRoute(r)">编辑</Button
                ><Button type="text" @click="toggle(r.id, r.name, !!r.enabled)">{{
                  r.enabled ? '停用' : '启用'
                }}</Button>
              </div></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? '没有匹配的 API' : '尚未配置 API'"
          detail="新建 API 或从 OpenAPI 文档导入草稿。"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="route"
        :title="routeID ? '编辑 API' : '新建 API'"
        submit="保存草稿"
        :busy="saving"
        :error="actionError"
        wide
        @close="route = undefined"
        @submit="saveRoute"
      >
        <RouteForm :route="route" :groups="groups" :upstreams="upstreams" />
      </Modal>
      <Modal
        v-if="importDraft"
        title="导入 OpenAPI"
        submit="导入草稿"
        :busy="saving"
        :error="actionError"
        wide
        @close="importDraft = undefined"
        @submit="importRoutes"
      >
        <label
          >目标分组<select v-model="importDraft.group_id" required>
            <option value="" disabled>选择分组</option>
            <option v-for="r in groups" :key="r.id" :value="r.id">{{ r.name }}</option>
          </select></label
        >
        <label
          >目标上游<select v-model="importDraft.upstream_id" required>
            <option value="" disabled>选择上游</option>
            <option v-for="r in upstreams.filter((r) => r.enabled)" :key="r.id" :value="r.id">
              {{ r.name }}
            </option>
          </select></label
        >
        <label>选择文件<input type="file" accept=".yaml,.yml,.json" @change="readDocument" /></label>
        <label
          >OpenAPI 文档<textarea
            v-model="importDraft.document"
            rows="8"
            placeholder="粘贴 YAML 或 JSON"
            required
          ></textarea>
        </label> </Modal
      ><EnableDialog
        v-if="pendingStatus"
        entity="apis"
        :item="pendingStatus"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>
