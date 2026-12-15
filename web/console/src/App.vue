<script setup lang="ts">
import {
  Activity,
  ArrowRight,
  BookOpen,
  Boxes,
  Cable,
  ClipboardCheck,
  Database,
  GitBranch,
  LayoutDashboard,
  Plus,
  RefreshCw,
  Settings,
  ShieldCheck,
  Users,
} from '@lucide/vue'
import { Button, Message } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import AppFrame from '../../shared/src/AppFrame.vue'
import Gate from '../../shared/src/Gate.vue'
import DataTable from '../../shared/src/DataTable.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import Modal from '../../shared/src/Modal.vue'
import CallLogs from '../../shared/src/CallLogs.vue'
import RouteForm from './RouteForm.vue'
import { APIError, message, permissionLabels, request, timestamp } from '../../shared/src/api'
import type { APIRoute, Application, Overview, Permission } from '../../shared/src/api'
import { useWorkspace } from '../../shared/src/useWorkspace'

const navigation = [
  { name: 'overview', title: '概览', icon: LayoutDashboard, group: '工作台' },
  { name: 'apis', title: 'API 管理', icon: BookOpen, group: '接口配置' },
  { name: 'groups', title: 'API 分组', icon: Boxes, group: '接口配置' },
  { name: 'upstreams', title: '上游服务', icon: Cable, group: '接口配置' },
  { name: 'versions', title: '发布版本', icon: GitBranch, group: '接口配置' },
  { name: 'developers', title: '开发者', icon: Users, group: '访问管理' },
  { name: 'applications', title: '应用管理', icon: Database, group: '访问管理' },
  { name: 'permissions', title: '权限审批', icon: ShieldCheck, group: '访问管理' },
  { name: 'logs', title: '调用日志', icon: Activity, group: '平台运维' },
  { name: 'audit', title: '审计记录', icon: ClipboardCheck, group: '平台运维' },
  { name: 'settings', title: '系统设置', icon: Settings, group: '平台运维' },
]
const details: Record<string, string> = {
  overview: '掌握发布状态、应用接入和请求指标。',
  apis: '定义公开路由、请求与响应映射及错误语义。',
  groups: '按用途组织 API，便于在开发者门户查找。',
  upstreams: '从部署时允许的目标中注册上游，由网关发起受信调用。',
  versions: '发布配置快照或恢复历史版本。权限审批与撤销独立生效。',
  developers: '邀请个人或组织接入平台，管理开发者状态。',
  applications: '查看开发者应用并管理访问状态和 IP 白名单。',
  permissions: '审批应用的 API 访问请求，或直接授权。',
  logs: '按应用、API 和响应状态查询脱敏调用记录。',
  audit: '查看权限、凭证和配置操作的审计轨迹。',
  settings: '更新门户显示信息和日志保留策略。',
}

interface Group {
  id: string
  name: string
  description: string
}
interface Upstream {
  id: string
  name: string
  target: string
  enabled: boolean
}
interface Developer {
  id: string
  name: string
  email: string
  kind: string
  enabled: boolean
  invite_token?: string
  invite_pending: boolean
  created_at: string
}
interface Version {
  id: number
  active: boolean
  actor: string
  note: string
  route_count: number
  created_at: string
}
interface Audit {
  actor: string
  action: string
  subject: string
  occurred_at: string
}
interface SettingsData {
  title: string
  support_email: string
  retention_days: number
}
type DialogKind =
  | 'group'
  | 'upstream'
  | 'developer'
  | 'application'
  | 'route'
  | 'import'
  | 'publish'
  | 'rollback'
  | 'permission'
  | 'toggle'
  | 'invite'
  | 'secret'
interface Dialog {
  kind: DialogKind
  title: string
  action?: string
  id?: string | number
  path?: string
  verb?: string
  payload?: unknown
  state?: string
  subject?: string
}
const { page, session, loading, bootstrap, error, prefix, setPage, logout } = useWorkspace(
  navigation.map((item) => item.name),
  'console',
)
const title = computed(() => navigation.find((item) => item.name === page.value)?.title)
const overview = ref<Overview>()
const groups = ref<Group[]>([])
const upstreams = ref<Upstream[]>([])
const developers = ref<Developer[]>([])
const applications = ref<(Application & { developer_name?: string })[]>([])
const apis = ref<APIRoute[]>([])
const permissions = ref<Permission[]>([])
const versions = ref<Version[]>([])
const audits = ref<Audit[]>([])
const targets = ref<string[]>([])
const setting = ref<SettingsData>({ title: '', support_email: '', retention_days: 30 })
const pageBusy = ref(false)
const mutationBusy = ref(false)
const dialogError = ref('')
const search = ref('')
const dialog = ref<Dialog>()
const draft = ref({
  name: '',
  description: '',
  email: '',
  kind: 'individual',
  target: '',
  note: '',
  group_id: '',
  upstream_id: '',
  document: '',
  application_id: '',
  api_id: '',
  ip: '',
})
const route = ref<APIRoute>(newRoute())
const secret = ref('')
const apiMethods = (api: APIRoute) => ({
  ...api,
  request: api.request ?? [],
  response: api.response ?? [],
  errors: api.errors ?? [],
})
const matches = (values: unknown[]) =>
  values.some((value) =>
    String(value ?? '')
      .toLocaleLowerCase()
      .includes(search.value.trim().toLocaleLowerCase()),
  )
let query = 0
const get = <T,>(name: string) => request<T>(prefix.value + '/' + name)
const list = async <T,>(name: string) => (await get<T[]>(name)) ?? []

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

async function refresh() {
  if (!session.value) return
  const ticket = ++query
  pageBusy.value = true
  error.value = ''
  const current = page.value
  try {
    switch (current) {
      case 'overview':
        overview.value = await get('overview')
        break
      case 'groups':
        groups.value = await list('groups')
        break
      case 'upstreams':
        ;[upstreams.value, targets.value] = await Promise.all([
          list<Upstream>('upstreams'),
          list<string>('targets'),
        ])
        break
      case 'developers':
        developers.value = await list('developers')
        break
      case 'applications':
        applications.value = await list('applications')
        break
      case 'apis':
        ;[apis.value, groups.value, upstreams.value] = await Promise.all([
          list<APIRoute>('apis'),
          list<Group>('groups'),
          list<Upstream>('upstreams'),
        ])
        break
      case 'permissions':
        ;[permissions.value, applications.value, apis.value] = await Promise.all([
          list<Permission>('permissions'),
          list<Application>('applications'),
          list<APIRoute>('apis'),
        ])
        break
      case 'versions':
        versions.value = await list('versions')
        break
      case 'audit':
        audits.value = await list('audit')
        break
      case 'settings':
        setting.value = await get('settings')
        break
    }
  } catch (err) {
    if (ticket === query)
      error.value = err instanceof APIError && err.status === 401 ? '会话已过期，请重新登录。' : message(err)
  } finally {
    if (ticket === query) pageBusy.value = false
  }
}
watch([page, session], () => {
  search.value = ''
  closeDialog()
  void refresh()
})

function open(options: Dialog) {
  draft.value = {
    name: '',
    description: '',
    email: '',
    kind: 'individual',
    target: '',
    note: '',
    group_id: '',
    upstream_id: '',
    document: '',
    application_id: '',
    api_id: '',
    ip: '',
  }
  dialogError.value = ''
  dialog.value = options
}

function openGroup(row?: Group) {
  open({ kind: 'group', title: row ? '编辑 API 分组' : '新建 API 分组', action: '保存', id: row?.id })
  if (row) Object.assign(draft.value, { name: row.name, description: row.description })
}

function openRoute(row?: APIRoute) {
  open({ kind: 'route', title: row ? '编辑 API' : '新建 API', action: '保存草稿', id: row?.id })
  if (!row) {
    route.value = newRoute()
    return
  }
  const { id: _id, enabled: _enabled, published: _published, group: _group, target: _target, ...spec } = row
  route.value = apiMethods(JSON.parse(JSON.stringify(spec)))
}

function openApplication(row: Application) {
  open({ kind: 'application', title: '编辑应用', action: '保存', id: row.id })
  Object.assign(draft.value, {
    name: row.name,
    description: row.description,
    ip: (row.ip_allowlist ?? []).join('\n'),
  })
}

function toggle(path: string, id: string | undefined, name: string, enabled: boolean) {
  if (!id) return
  open({
    kind: 'toggle',
    title: enabled ? '停用 ' + name : '启用 ' + name,
    action: enabled ? '停用' : '启用',
    payload: { enabled: !enabled },
    path: path + '/' + id,
    verb: 'PATCH',
    subject: name,
  })
}

function openPermission(state: string, row?: Permission) {
  open({
    kind: 'permission',
    title: state === 'granted' ? '授予 API 权限' : state === 'rejected' ? '拒绝申请' : '撤销 API 权限',
    action: '确认',
    state,
    subject: row ? (row.application_name || row.application_id) + ' / ' + (row.api_name || row.api_id) : '',
  })
  if (row) Object.assign(draft.value, { application_id: row.application_id, api_id: row.api_id })
}

function closeDialog() {
  if (mutationBusy.value) return
  dialog.value = undefined
  secret.value = ''
}

async function mutate() {
  const active = dialog.value
  if (!active || mutationBusy.value) return
  const values = draft.value
  mutationBusy.value = true
  dialogError.value = ''
  const send = <T,>(path: string, method: string, payload?: unknown) =>
    request<T>(prefix.value + '/' + path, method, payload)
  try {
    let invite: { invite_token?: string } | undefined
    switch (active.kind) {
      case 'group':
        await send(active.id ? 'groups/' + active.id : 'groups', active.id ? 'PUT' : 'POST', {
          name: values.name,
          description: values.description,
        })
        break
      case 'upstream':
        await send('upstreams', 'POST', { name: values.name, target: values.target })
        break
      case 'developer':
        invite = await send('developers', 'POST', {
          name: values.name,
          email: values.email,
          kind: values.kind,
        })
        break
      case 'invite':
        invite = await send('developers/' + active.id + '/invite', 'POST')
        break
      case 'application':
        await send('applications/' + active.id, 'PATCH', {
          name: values.name,
          description: values.description,
          ip_allowlist: values.ip.split(/[\s,]+/).filter(Boolean),
        })
        break
      case 'route':
        await send(active.id ? 'apis/' + active.id : 'apis', active.id ? 'PUT' : 'POST', route.value)
        break
      case 'import':
        await send('import', 'POST', {
          group_id: values.group_id,
          upstream_id: values.upstream_id,
          document: values.document,
        })
        break
      case 'publish':
        await send('publish', 'POST', { note: values.note })
        break
      case 'rollback':
        await send('versions/' + active.id + '/rollback', 'POST', { note: values.note })
        break
      case 'permission':
        await send('permissions', 'POST', {
          application_id: values.application_id,
          api_id: values.api_id,
          state: active.state,
          note: values.note,
        })
        break
      case 'toggle':
        await send(active.path ?? '', active.verb ?? '', active.payload)
        break
    }
    dialog.value = undefined
    Message.success('操作已完成')
    if (invite?.invite_token) {
      secret.value = invite.invite_token
      dialog.value = { kind: 'secret', title: '开发者邀请令牌' }
    }
    void refresh()
  } catch (err) {
    dialogError.value = message(err)
  } finally {
    mutationBusy.value = false
  }
}

async function readDocument(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return
  if (file.size > 512 * 1024) {
    dialogError.value = 'OpenAPI 文件大小请控制在 512 KB 以内。'
    return
  }
  draft.value.document = await file.text()
}
async function saveSettings() {
  mutationBusy.value = true
  error.value = ''
  try {
    await request(prefix.value + '/settings', 'PATCH', setting.value)
    Message.success('设置已保存')
  } catch (err) {
    error.value = message(err)
  } finally {
    mutationBusy.value = false
  }
}
const metrics = computed(() => [
  { title: '已发布 API', count: overview.value?.apis, icon: BookOpen },
  { title: '开发者应用', count: overview.value?.applications, icon: Boxes },
  { title: '待审批申请', count: overview.value?.pending, icon: ShieldCheck },
  { title: '调用记录', count: overview.value?.calls, icon: Activity },
])
</script>

<template>
  <div v-if="loading" class="loading" role="status">正在连接运营后台…</div>
  <Gate v-else-if="!session" mode="console" :bootstrap="bootstrap" :error="error" />
  <AppFrame
    v-else
    mode="console"
    :page="page"
    :session="session"
    :navigation="navigation"
    @page="setPage"
    @logout="logout"
  >
    <div class="page-title">
      <div>
        <h1>{{ title }}</h1>
        <p>{{ details[page] }}</p>
      </div>
      <div class="action-row">
        <Button v-if="page !== 'logs'" aria-label="刷新" :loading="pageBusy" @click="refresh"
          ><RefreshCw :size="14"
        /></Button>
        <Button
          v-if="page === 'apis'"
          @click="open({ kind: 'import', title: '导入 OpenAPI', action: '导入草稿' })"
          >导入 OpenAPI</Button
        >
        <Button v-if="page === 'apis'" type="primary" @click="openRoute()"
          ><Plus :size="15" /> 新建 API</Button
        >
        <Button v-if="page === 'groups'" type="primary" @click="openGroup()">新建分组</Button>
        <Button
          v-if="page === 'upstreams'"
          type="primary"
          @click="open({ kind: 'upstream', title: '注册上游', action: '注册' })"
          >注册上游</Button
        >
        <Button
          v-if="page === 'developers'"
          type="primary"
          @click="open({ kind: 'developer', title: '邀请开发者', action: '生成邀请' })"
          >邀请开发者</Button
        >
        <Button v-if="page === 'permissions'" type="primary" @click="openPermission('granted')"
          >直接授权</Button
        >
        <Button
          v-if="page === 'versions'"
          type="primary"
          @click="open({ kind: 'publish', title: '发布 API 版本', action: '发布版本' })"
          >发布版本</Button
        >
      </div>
    </div>
    <p v-if="error" class="error-notice" role="alert">
      {{ error }} <a v-if="error.includes('会话已过期')" href="/auth/login">登录</a>
    </p>
    <div v-if="pageBusy" class="loading" role="status">正在加载…</div>
    <template v-else-if="page === 'overview'">
      <div class="dashboard-banner">
        <div>
          <h2>
            {{
              overview?.active_version
                ? '当前发布版本 #' + overview.active_version
                : '配置开放平台的第一个 API'
            }}
          </h2>
          <p>注册上游，配置 API，发布后为开发者应用授权。</p>
        </div>
        <a href="#apis" @click.prevent="setPage('apis')">进入 API 管理 <ArrowRight :size="16" /></a>
      </div>
      <div class="metrics">
        <div v-for="metric in metrics" :key="metric.title" class="metric">
          <div>{{ metric.title }} <component :is="metric.icon" :size="17" /></div>
          <strong>{{ metric.count ?? '—' }}</strong>
        </div>
      </div>
      <section class="panel">
        <div class="panel-title">
          <h2>接入步骤</h2>
          <p>调用错误 {{ overview?.errors ?? '—' }} · 开发者 {{ overview?.developers ?? '—' }}</p>
        </div>
        <div class="steps">
          <div class="step">
            <Cable :size="18" /><a href="#upstreams" @click.prevent="setPage('upstreams')">注册上游</a>
            <p>选择部署中已允许的目标。</p>
          </div>
          <div class="step">
            <GitBranch :size="18" /><a href="#versions" @click.prevent="setPage('versions')">发布版本</a>
            <p>将 API 草稿变为网关可加载的版本。</p>
          </div>
          <div class="step">
            <ShieldCheck :size="18" /><a href="#permissions" @click.prevent="setPage('permissions')"
              >管理应用权限</a
            >
            <p>审批申请或为指定应用授权。</p>
          </div>
        </div>
      </section>
    </template>
    <CallLogs v-else-if="page === 'logs'" :endpoint="prefix + '/logs'" />
    <section v-else-if="page === 'settings'" class="panel padded">
      <form class="dialog-form settings-form" @submit.prevent="saveSettings">
        <label>平台名称<input v-model="setting.title" required maxlength="120" /></label>
        <label>支持邮箱<input v-model="setting.support_email" type="email" /></label>
        <label
          >日志保留天数<input
            v-model.number="setting.retention_days"
            type="number"
            min="1"
            max="365"
            required
        /></label>
        <div><Button type="primary" html-type="submit" :loading="mutationBusy">保存设置</Button></div>
      </form>
    </section>
    <section v-else class="panel">
      <div
        v-if="['apis', 'groups', 'upstreams', 'developers', 'applications', 'permissions'].includes(page)"
        class="toolbar"
      >
        <input v-model="search" type="search" placeholder="搜索当前列表" aria-label="搜索当前列表" />
      </div>
      <div v-if="page === 'apis'" class="table-wrap">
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
                ><Button type="text" @click="toggle('apis', r.id, r.name, !!r.enabled)">{{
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
      <div v-else-if="page === 'groups'" class="table-wrap">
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
      <div v-else-if="page === 'upstreams'" class="table-wrap">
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
              ><Button type="text" @click="toggle('upstreams', r.id, r.name, r.enabled)">{{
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
      <div v-else-if="page === 'developers'" class="table-wrap">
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
                <Button
                  v-if="r.invite_pending && r.enabled"
                  type="text"
                  @click="
                    open({
                      kind: 'invite',
                      title: '重新签发邀请',
                      action: '生成邀请',
                      id: r.id,
                      subject: r.email,
                    })
                  "
                  >重新邀请</Button
                ><Button type="text" @click="toggle('developers', r.id, r.name, r.enabled)">{{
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
      <div v-else-if="page === 'applications'" class="table-wrap">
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
                ><Button type="text" @click="toggle('applications', r.id, r.name, r.enabled)">{{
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
      <div v-else-if="page === 'permissions'" class="table-wrap">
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
      <div v-else-if="page === 'versions'" class="table-wrap">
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
              ><Button
                v-if="!r.active"
                type="text"
                @click="
                  open({ kind: 'rollback', title: '回滚至版本 #' + r.id, action: '确认回滚', id: r.id })
                "
                >回滚至此版本</Button
              ></template
            >
          </template>
        </DataTable>
        <EmptyState v-else title="尚无发布版本" detail="完成草稿配置后发布，网关将使用该版本处理请求。" />
      </div>
      <div v-else-if="page === 'audit'" class="table-wrap">
        <DataTable v-if="audits.length" :rows="audits" :columns="['时间', '操作者', '操作', '对象']">
          <template #default="{ row: r, index: i, column }">
            <template v-if="column === 0">{{ timestamp(r.occurred_at) }}</template>
            <template v-if="column === 1">{{ r.actor }}</template>
            <template v-if="column === 2"
              ><code>{{ r.action }}</code></template
            >
            <template v-if="column === 3">{{ r.subject }}</template>
          </template>
        </DataTable>
        <EmptyState v-else title="尚无审计记录" detail="平台产生管理与安全操作后，可在此查询。" />
      </div>
    </section>

    <Modal
      v-if="dialog"
      :title="dialog.title"
      :busy="mutationBusy"
      :error="dialogError"
      :submit="dialog.action"
      :wide="dialog.kind === 'route' || dialog.kind === 'import'"
      @close="closeDialog"
      @submit="mutate"
    >
      <template v-if="dialog.kind === 'group' || dialog.kind === 'application'">
        <label>名称<input v-model="draft.name" required maxlength="120" /></label>
        <label>说明<textarea v-model="draft.description" rows="3"></textarea></label>
        <label v-if="dialog.kind === 'application'"
          >IP 白名单<textarea v-model="draft.ip" rows="3" placeholder="每行一个 CIDR"></textarea
          ><small>留空时允许所有来源 IP。</small></label
        >
      </template>
      <template v-else-if="dialog.kind === 'upstream'">
        <label>上游名称<input v-model="draft.name" required maxlength="120" /></label>
        <label
          >部署目标<select v-model="draft.target" required>
            <option value="" disabled>选择目标</option>
            <option v-for="target in targets" :key="target">{{ target }}</option></select
          ><small v-if="!targets.length">部署配置尚未注册可选上游。</small></label
        >
      </template>
      <template v-else-if="dialog.kind === 'developer'">
        <label>名称<input v-model="draft.name" required maxlength="120" /></label>
        <label>邮箱<input v-model="draft.email" required type="email" /></label>
        <label
          >类型<select v-model="draft.kind">
            <option value="individual">个人</option>
            <option value="organization">组织</option>
          </select></label
        >
      </template>
      <RouteForm v-else-if="dialog.kind === 'route'" :route="route" :groups="groups" :upstreams="upstreams" />
      <template v-else-if="dialog.kind === 'import'">
        <label
          >目标分组<select v-model="draft.group_id" required>
            <option value="" disabled>选择分组</option>
            <option v-for="r in groups" :key="r.id" :value="r.id">{{ r.name }}</option>
          </select></label
        >
        <label
          >目标上游<select v-model="draft.upstream_id" required>
            <option value="" disabled>选择上游</option>
            <option v-for="r in upstreams.filter((r) => r.enabled)" :key="r.id" :value="r.id">
              {{ r.name }}
            </option>
          </select></label
        >
        <label>选择文件<input type="file" accept=".yaml,.yml,.json" @change="readDocument" /></label>
        <label
          >OpenAPI 文档<textarea
            v-model="draft.document"
            rows="8"
            placeholder="粘贴 YAML 或 JSON"
            required
          ></textarea>
        </label>
      </template>
      <template v-else-if="dialog.kind === 'publish' || dialog.kind === 'rollback'">
        <p class="muted">
          {{
            dialog.kind === 'publish'
              ? '以当前启用的草稿创建发布快照。'
              : '恢复此版本的路由与映射，已撤销的应用授权仍保持撤销。'
          }}
        </p>
        <label>操作备注<textarea v-model="draft.note" rows="3" maxlength="500"></textarea></label>
      </template>
      <template v-else-if="dialog.kind === 'permission'">
        <template v-if="!dialog.subject">
          <label
            >应用<select v-model="draft.application_id" required>
              <option value="" disabled>选择应用</option>
              <option v-for="r in applications.filter((r) => r.enabled)" :key="r.id" :value="r.id">
                {{ r.name }}
              </option>
            </select></label
          >
          <label
            >API<select v-model="draft.api_id" required>
              <option value="" disabled>选择 API</option>
              <option v-for="r in apis.filter((r) => r.enabled)" :key="r.id" :value="r.id">
                {{ r.name }}
              </option>
            </select></label
          >
        </template>
        <p v-else>{{ dialog.subject }}</p>
        <label>审批备注<textarea v-model="draft.note" rows="3" maxlength="500"></textarea></label>
      </template>
      <p v-else-if="dialog.kind === 'toggle'">
        确认更新 <strong>{{ dialog.subject }}</strong> 的启用状态。
      </p>
      <p v-else-if="dialog.kind === 'invite'">
        为 <strong>{{ dialog.subject }}</strong> 生成新令牌。接受邀请后，开发者将使用原账号登录。
      </p>
      <div v-else class="secret-values">
        <p>仅在本次显示。通过可信渠道交给对应开发者，在门户选择「我有邀请令牌」完成注册。</p>
        <code class="code-block">{{ secret }}</code>
      </div>
    </Modal>
  </AppFrame>
</template>

<style scoped>
.settings-form {
  max-width: 480px;
}
</style>
