<script setup lang="ts">
import {
  Activity,
  ArrowRight,
  BookOpen,
  Boxes,
  Braces,
  Cable,
  CircleHelp,
  KeyRound,
  LayoutDashboard,
  RefreshCw,
  ShieldCheck,
} from '@lucide/vue'
import { Button, Message } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import AppFrame from '../../shared/src/AppFrame.vue'
import Gate from '../../shared/src/Gate.vue'
import DataTable from '../../shared/src/DataTable.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import Modal from '../../shared/src/Modal.vue'
import CallLogs from '../../shared/src/CallLogs.vue'
import DebugPanel from './DebugPanel.vue'
import { APIError, message, permissionLabels, request, timestamp } from '../../shared/src/api'
import type { APIRoute, Application, Overview, Permission } from '../../shared/src/api'
import { useWorkspace } from '../../shared/src/useWorkspace'

const navigation = [
  { name: 'overview', title: '概览', icon: LayoutDashboard, group: '工作台' },
  { name: 'catalog', title: 'API 文档', icon: BookOpen, group: '接口与调试' },
  { name: 'debug', title: '在线调试', icon: Braces, group: '接口与调试' },
  { name: 'applications', title: '我的应用', icon: Boxes, group: '应用接入' },
  { name: 'permissions', title: '授权记录', icon: ShieldCheck, group: '应用接入' },
  { name: 'logs', title: '调用日志', icon: Activity, group: '应用接入' },
  { name: 'help', title: '接入指南', icon: CircleHelp, group: '开发者工具' },
]
const details: Record<string, string> = {
  overview: '查看你的应用、授权进度和调用记录。',
  catalog: '浏览已发布接口及其请求参数和响应结构，下载 OpenAPI 文档。',
  debug: '使用短期应用令牌调用已发布的 API，查看真实网关响应。',
  applications: '创建应用，管理应用凭证和调用 IP。',
  permissions: '按应用查看接口授权和审批结果。',
  logs: '查询你名下应用的脱敏请求日志。',
  help: '使用 OAuth 2.0 Client Credentials 获取令牌并调用接口。',
}
const { page, session, loading, bootstrap, error, prefix, setPage, logout } = useWorkspace(
  navigation.map((item) => item.name),
  'portal',
)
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
type Dialog =
  | { kind: 'app'; application?: Application }
  | { kind: 'credential'; application: Application }
  | { kind: 'revoke'; application: Application; credential: Credential }
  | { kind: 'permission'; api?: APIRoute }

const title = computed(() => navigation.find((item) => item.name === page.value)?.title)
const overview = ref<Overview>()
const applications = ref<Application[]>([])
const apis = ref<APIRoute[]>([])
const permissions = ref<Permission[]>([])
const settings = ref<{ title?: string; support_email?: string }>({})
const tokenEndpoint = ref('')
const search = ref('')
const pageBusy = ref(false)
const dialog = ref<Dialog>()
const draft = ref({ name: '', description: '', ip: '', api: '', app: '', note: '' })
const credentials = ref<Credential[]>([])
const issued = ref<Issued>()
const credentialsLoading = ref(false)
const mutationBusy = ref(false)
const dialogError = ref('')
const selectedApi = ref<APIRoute>()
const debugSelection = ref('')
let query = 0
let credentialQuery = 0
const get = <T,>(name: string) => request<T>(prefix.value + '/' + name)
const list = async <T,>(name: string) => (await get<T[]>(name)) ?? []
const matching = computed(() =>
  apis.value.filter((api) =>
    [api.name, api.path, api.group].some((value) =>
      value?.toLocaleLowerCase().includes(search.value.trim().toLocaleLowerCase()),
    ),
  ),
)
const metrics = computed(() => [
  { title: '我的应用', count: overview.value?.applications, icon: Boxes },
  { title: '已发布 API', count: overview.value?.apis, icon: BookOpen },
  { title: '待审批申请', count: overview.value?.pending, icon: ShieldCheck },
  { title: '调用记录', count: overview.value?.calls, icon: Activity },
])
const command = computed(
  () =>
    "curl --user 'APP_KEY:APP_SECRET' \\\n  --data 'grant_type=client_credentials' \\\n  '" +
    (tokenEndpoint.value || 'https://api.example.com/oauth/token') +
    "'",
)
const titles = computed(() => {
  switch (dialog.value?.kind) {
    case 'app':
      return dialog.value.application ? '编辑应用' : '创建应用'
    case 'credential':
      return '应用凭证'
    case 'revoke':
      return '撤销应用凭证'
    case 'permission':
      return '申请 API 权限'
    default:
      return ''
  }
})
const actions = computed(() => {
  switch (dialog.value?.kind) {
    case 'app':
      return '保存应用'
    case 'revoke':
      return '确认撤销'
    case 'permission':
      return '提交申请'
    default:
      return undefined
  }
})

async function refresh() {
  if (!session.value) return
  const current = page.value
  const ticket = ++query
  pageBusy.value = true
  error.value = ''
  try {
    switch (current) {
      case 'overview':
        overview.value = await get('overview')
        break
      case 'applications':
        applications.value = await list('applications')
        break
      case 'debug':
      case 'catalog':
        apis.value = await list('catalog')
        break
      case 'permissions':
        ;[permissions.value, applications.value, apis.value] = await Promise.all([
          list<Permission>('permissions'),
          list<Application>('applications'),
          list<APIRoute>('catalog'),
        ])
        break
      case 'help':
        settings.value = await get('settings')
        const discovery = await request<{ token_endpoint?: string }>(
          '/.well-known/openid-configuration',
        ).catch(() => null)
        tokenEndpoint.value = discovery?.token_endpoint ?? ''
        break
    }
  } catch (err) {
    if (ticket === query)
      error.value = err instanceof APIError && err.status === 401 ? '会话已过期，请重新登录。' : message(err)
  } finally {
    if (ticket === query) pageBusy.value = false
  }
}
function close() {
  if (mutationBusy.value) return
  credentialQuery++
  dialog.value = undefined
  issued.value = undefined
}
watch([page, session], () => {
  close()
  search.value = ''
  selectedApi.value = undefined
  void refresh()
})

function openApplication(application?: Application) {
  close()
  draft.value = {
    name: application?.name ?? '',
    description: application?.description ?? '',
    ip: (application?.ip_allowlist ?? []).join('\n'),
    api: '',
    app: '',
    note: '',
  }
  dialogError.value = ''
  dialog.value = { kind: 'app', application }
}
async function openPermission(api?: APIRoute) {
  close()
  dialogError.value = ''
  if (api) {
    try {
      applications.value = await list('applications')
    } catch (err) {
      error.value = message(err)
      return
    }
  }
  draft.value = { name: '', description: '', ip: '', api: api?.id ?? '', app: '', note: '' }
  selectedApi.value = undefined
  dialog.value = { kind: 'permission', api }
}

async function showCredentials(application: Application, keepIssued = false) {
  if (!keepIssued) issued.value = undefined
  dialogError.value = ''
  credentialsLoading.value = true
  credentials.value = []
  dialog.value = { kind: 'credential', application }
  const ticket = ++credentialQuery
  try {
    const rows = (await request<Credential[]>('/auth/apps/' + application.id + '/credentials')) ?? []
    if (ticket === credentialQuery) credentials.value = rows
  } catch (err) {
    if (ticket === credentialQuery) dialogError.value = message(err)
  } finally {
    if (ticket === credentialQuery) credentialsLoading.value = false
  }
}
function confirmRevoke(application: Application, credential: Credential) {
  issued.value = undefined
  dialog.value = { kind: 'revoke', application, credential }
}

async function createCredential(application: Application) {
  if (mutationBusy.value) return
  mutationBusy.value = true
  dialogError.value = ''
  issued.value = undefined
  try {
    issued.value = await request('/auth/apps/' + application.id + '/credentials', 'POST')
    await showCredentials(application, true)
  } catch (err) {
    dialogError.value = message(err)
  } finally {
    mutationBusy.value = false
  }
}

async function mutate() {
  const active = dialog.value
  if (!active || mutationBusy.value) return
  mutationBusy.value = true
  dialogError.value = ''
  const values = draft.value
  try {
    if (active.kind === 'app') {
      const data = {
        name: values.name,
        description: values.description,
        ip_allowlist: values.ip.split(/[\s,]+/).filter(Boolean),
      }
      await request(
        prefix.value + '/applications' + (active.application ? '/' + active.application.id : ''),
        active.application ? 'PATCH' : 'POST',
        data,
      )
    } else if (active.kind === 'permission') {
      await request(prefix.value + '/permissions', 'POST', {
        application_id: values.app,
        api_id: values.api,
        note: values.note,
      })
    } else if (active.kind === 'revoke') {
      await request('/auth/apps/' + active.application.id + '/credentials/' + active.credential.id, 'DELETE')
      await showCredentials(active.application)
      Message.success('凭证已撤销')
      return
    }
    dialog.value = undefined
    Message.success('操作已完成')
    void refresh()
  } catch (err) {
    dialogError.value = message(err)
  } finally {
    mutationBusy.value = false
  }
}

function debug(api: APIRoute) {
  debugSelection.value = api.id ?? ''
  setPage('debug')
}
</script>

<template>
  <div v-if="loading" class="loading" role="status">正在连接开发者门户…</div>
  <Gate v-else-if="!session" mode="portal" :bootstrap="bootstrap" :error="error" />
  <AppFrame
    v-else
    mode="portal"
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
        <Button
          v-if="!['logs', 'debug'].includes(page)"
          aria-label="刷新"
          :loading="pageBusy"
          @click="refresh"
          ><RefreshCw :size="14"
        /></Button>
        <Button v-if="page === 'applications'" type="primary" @click="openApplication()">创建应用</Button>
        <Button v-if="page === 'permissions'" type="primary" @click="openPermission()">申请权限</Button>
        <a
          v-if="page === 'catalog' && apis.length"
          class="primary-link"
          :href="prefix + '/openapi.json'"
          download="openapi.json"
          >下载全部文档</a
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
          <h2>接入你的第一个应用</h2>
          <p>创建应用、申请授权，再使用短期令牌发起调用。</p>
        </div>
        <a href="#applications" @click.prevent="setPage('applications')"
          >打开我的应用 <ArrowRight :size="16"
        /></a>
      </div>
      <div class="metrics">
        <div v-for="metric in metrics" :key="metric.title" class="metric">
          <div>{{ metric.title }} <component :is="metric.icon" :size="17" /></div>
          <strong>{{ metric.count ?? '—' }}</strong>
        </div>
      </div>
      <section class="panel">
        <div class="panel-title"><h2>开始接入</h2></div>
        <div class="steps">
          <div class="step">
            <KeyRound :size="18" /><a href="#applications" @click.prevent="setPage('applications')"
              >创建应用</a
            >
            <p>生成第一套应用凭证并安全保管 AppSecret。</p>
          </div>
          <div class="step">
            <ShieldCheck :size="18" /><a href="#catalog" @click.prevent="setPage('catalog')">申请 API 权限</a>
            <p>从 API 文档中选择所需接口并提交申请。</p>
          </div>
          <div class="step">
            <Cable :size="18" /><a href="#debug" @click.prevent="setPage('debug')">调试请求</a>
            <p>换取短期令牌后直接调用真实网关。</p>
          </div>
        </div>
      </section>
    </template>
    <template v-else-if="page === 'catalog'">
      <section class="panel">
        <div class="toolbar">
          <input v-model="search" type="search" aria-label="搜索 API" placeholder="搜索名称、路径或分组" />
        </div>
        <EmptyState
          v-if="!matching.length"
          :title="search ? '没有匹配的 API' : '暂未发布 API'"
          detail="API 发布后，可在这里查阅文档、申请权限或跳转调试。"
        />
        <div v-else class="table-wrap">
          <DataTable :rows="matching" :columns="['接口 / 路由', '分组', '操作']">
            <template #default="{ row, column }">
              <template v-if="column === 0"
                ><strong>{{ row.name }}</strong
                ><small class="path"
                  ><span class="pill">{{ row.method }}</span
                  ><code>{{ row.path }}</code></small
                ></template
              >
              <template v-if="column === 1">{{ row.group || '—' }}</template>
              <template v-if="column === 2"
                ><div class="table-actions">
                  <Button type="text" @click="selectedApi = row">查看文档</Button
                  ><Button type="text" @click="openPermission(row)">申请权限</Button
                  ><Button type="text" @click="debug(row)">调试</Button>
                </div></template
              >
            </template>
          </DataTable>
        </div>
      </section>
      <Modal
        v-if="selectedApi && !dialog"
        :title="selectedApi.name"
        :busy="false"
        wide
        @close="selectedApi = undefined"
      >
        <p class="path">
          <span class="pill good">{{ selectedApi.method }}</span
          ><code>{{ selectedApi.path }}</code>
        </p>
        <p v-if="selectedApi.description">{{ selectedApi.description }}</p>
        <fieldset>
          <legend>请求参数</legend>
          <div v-if="selectedApi.request?.length" class="table-wrap">
            <DataTable :rows="selectedApi.request" :columns="['字段', '类型', '要求']">
              <template #default="{ row: field, index: i, column }">
                <template v-if="column === 0"
                  ><code>{{ field.from }}</code></template
                >
                <template v-if="column === 1">{{ field.type || '默认' }}</template>
                <template v-if="column === 2">{{ field.required ? '必填' : '选填' }}</template>
              </template>
            </DataTable>
          </div>
          <p v-else>未声明请求参数。</p>
        </fieldset>
        <fieldset>
          <legend>公开响应字段</legend>
          <ul v-if="selectedApi.response?.length">
            <li v-for="field in selectedApi.response" :key="field.to">
              <code>data.{{ field.to }}</code>
            </li>
          </ul>
          <p v-else>未声明公开业务字段。</p>
        </fieldset>
        <fieldset v-if="selectedApi.errors?.length">
          <legend>错误码</legend>
          <ul>
            <li v-for="rule in selectedApi.errors" :key="rule.code">
              <code>{{ rule.status }} {{ rule.code }}</code> · {{ rule.message }}
            </li>
          </ul>
        </fieldset>
        <div class="action-row">
          <a
            class="primary-link"
            :href="prefix + '/catalog/' + selectedApi.id + '/openapi.json'"
            download="openapi.json"
            >下载 OpenAPI</a
          >
          <Button @click="openPermission(selectedApi)">申请权限</Button>
          <Button @click="debug(selectedApi)">在线调试</Button>
        </div>
      </Modal>
    </template>
    <DebugPanel v-else-if="page === 'debug'" :catalog="apis" :selected="debugSelection" />
    <section v-else-if="page === 'applications'" class="panel">
      <EmptyState
        v-if="!applications.length"
        title="你还没有应用"
        detail="创建应用后可生成凭证、配置 IP 白名单并申请 API 权限。"
        ><Button type="primary" @click="openApplication()">创建应用</Button></EmptyState
      >
      <div v-else class="table-wrap">
        <DataTable :rows="applications" :columns="['应用 / AppKey', '状态', 'IP 白名单', '创建时间', '操作']">
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><strong>{{ row.name }}</strong
              ><small
                ><code>{{ row.id }}</code></small
              ><small v-if="row.description">{{ row.description }}</small></template
            >
            <template v-if="column === 1"
              ><span class="pill" :class="row.enabled ? 'good' : ''">{{
                row.enabled ? '启用' : '停用'
              }}</span></template
            >
            <template v-if="column === 2">{{
              row.ip_allowlist?.length ? row.ip_allowlist.join(', ') : '无限制'
            }}</template>
            <template v-if="column === 3">{{ timestamp(row.created_at) }}</template>
            <template v-if="column === 4"
              ><div class="table-actions">
                <Button type="text" @click="showCredentials(row)">应用凭证</Button
                ><Button type="text" @click="openApplication(row)">编辑</Button>
              </div></template
            >
          </template>
        </DataTable>
      </div>
    </section>
    <section v-else-if="page === 'permissions'" class="panel">
      <EmptyState
        v-if="!permissions.length"
        title="暂无 API 授权记录"
        detail="先创建应用，再为应用选择需要的 API 权限。"
      />
      <div v-else class="table-wrap">
        <DataTable :rows="permissions" :columns="['应用', 'API', '状态', '更新时间 / 备注']">
          <template #default="{ row, column }">
            <template v-if="column === 0">{{ row.application_name || row.application_id }}</template>
            <template v-if="column === 1">{{ row.api_name || row.api_id }}</template>
            <template v-if="column === 2"
              ><span
                class="pill"
                :class="row.state === 'granted' ? 'good' : row.state === 'pending' ? 'warn' : ''"
                >{{ permissionLabels[row.state] }}</span
              ></template
            >
            <template v-if="column === 3"
              >{{ timestamp(row.updated_at) }}<small v-if="row.note">{{ row.note }}</small></template
            >
          </template>
        </DataTable>
      </div>
    </section>
    <CallLogs v-else-if="page === 'logs'" :endpoint="prefix + '/logs'" />
    <template v-else-if="page === 'help'">
      <section class="panel padded guide">
        <h2>1. 获取应用令牌</h2>
        <p>
          用 AppKey 和 AppSecret 进行 HTTP Basic 认证，表单提交
          <code>grant_type=client_credentials</code>。服务将返回短期 <code>access_token</code>。
        </p>
        <pre class="code-block">{{ command }}</pre>
        <h2>2. 调用已授权 API</h2>
        <p>为 API 请求添加下方 Header，使用实际获取的令牌。可从 API 文档进入在线调试。</p>
        <pre class="code-block">Authorization: Bearer ACCESS_TOKEN</pre>
        <h2>3. 排查调用</h2>
        <p>响应附带 <code>request_id</code>。请记录该值，并在调用日志中匹配响应状态与耗时。</p>
        <p v-if="settings.support_email">
          支持邮箱 <a :href="'mailto:' + settings.support_email">{{ settings.support_email }}</a>
        </p>
      </section>
    </template>

    <Modal
      v-if="dialog"
      :title="titles"
      :busy="mutationBusy"
      :submit="actions"
      :error="dialogError"
      :wide="dialog.kind === 'credential'"
      @close="close"
      @submit="mutate"
    >
      <template v-if="dialog.kind === 'app'">
        <label>应用名称<input v-model="draft.name" required maxlength="120" /></label>
        <label>应用说明<textarea v-model="draft.description" rows="3" maxlength="2000"></textarea></label>
        <label
          >IP 白名单<textarea v-model="draft.ip" rows="3" placeholder="每行一个 CIDR"></textarea
          ><small>留空时允许所有来源 IP。</small></label
        >
      </template>
      <template v-else-if="dialog.kind === 'permission'">
        <p v-if="dialog.api">
          申请访问 <strong>{{ dialog.api.name }}</strong>
        </p>
        <label
          >应用<select v-model="draft.app" required aria-label="应用">
            <option value="" disabled>选择应用</option>
            <option v-for="row in applications.filter((row) => row.enabled)" :key="row.id" :value="row.id">
              {{ row.name }}
            </option>
          </select>
          <small v-if="!applications.some((row) => row.enabled)"
            >暂无已启用的应用。请在「我的应用」创建应用。</small
          >
        </label>
        <label v-if="!dialog.api"
          >API<select v-model="draft.api" required>
            <option value="" disabled>选择 API</option>
            <option v-for="row in apis" :key="row.id" :value="row.id">{{ row.name }}</option></select
          ><small v-if="!apis.length">目前没有已发布的 API。</small></label
        >
        <label>使用说明<textarea v-model="draft.note" rows="3" maxlength="500"></textarea></label>
      </template>
      <p v-else-if="dialog.kind === 'revoke'">
        凭证 <code>{{ dialog.credential.id }}</code> 撤销后，使用它签出的现有令牌将失去访问权限。
      </p>
      <template v-else>
        <div class="action-row">
          <strong>{{ dialog.application.name }}</strong
          ><Button
            type="primary"
            :disabled="
              credentialsLoading ||
              mutationBusy ||
              !dialog.application.enabled ||
              credentials.filter((row) => !row.revoked_at).length >= 2
            "
            @click="createCredential(dialog.application)"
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
                ><Button
                  v-if="!row.revoked_at"
                  type="text"
                  status="danger"
                  @click="confirmRevoke(dialog.application, row)"
                  >撤销</Button
                ></template
              >
            </template>
          </DataTable>
        </div>
      </template>
    </Modal>
  </AppFrame>
</template>

<style scoped>
.guide {
  display: grid;
  gap: 11px;
}
.guide h2:not(:first-child) {
  margin-top: 15px;
}
</style>
