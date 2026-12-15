<script setup lang="ts">
import {
  Activity,
  BookOpen,
  Boxes,
  Cable,
  ClipboardCheck,
  Database,
  GitBranch,
  LayoutDashboard,
  Settings,
  ShieldCheck,
  Users,
} from '@lucide/vue'
import { computed, defineAsyncComponent } from 'vue'
import AppFrame from '../../shared/src/AppFrame.vue'
import Gate from '../../shared/src/Gate.vue'
import { useWorkspace } from '../../shared/src/useWorkspace'
const pages: Record<string, ReturnType<typeof defineAsyncComponent>> = {
  overview: defineAsyncComponent(() => import('./pages/OverviewPage.vue')),
  apis: defineAsyncComponent(() => import('./pages/APIsPage.vue')),
  groups: defineAsyncComponent(() => import('./pages/GroupsPage.vue')),
  upstreams: defineAsyncComponent(() => import('./pages/UpstreamsPage.vue')),
  versions: defineAsyncComponent(() => import('./pages/VersionsPage.vue')),
  developers: defineAsyncComponent(() => import('./pages/DevelopersPage.vue')),
  applications: defineAsyncComponent(() => import('./pages/ApplicationsPage.vue')),
  permissions: defineAsyncComponent(() => import('./pages/PermissionsPage.vue')),
  logs: defineAsyncComponent(() => import('./pages/LogsPage.vue')),
  audit: defineAsyncComponent(() => import('./pages/AuditPage.vue')),
  settings: defineAsyncComponent(() => import('./pages/SettingsPage.vue')),
}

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

const { page, session, loading, bootstrap, error, setPage, logout } = useWorkspace(
  navigation.map((item) => item.name),
  'console',
)
const heading = computed(() => ({
  title: navigation.find((item) => item.name === page.value)?.title ?? '',
  description: details[page.value],
}))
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
    <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
    <component
      :is="pages[page]"
      :key="page"
      :heading="heading"
      v-on="page === 'overview' ? { navigate: setPage } : {}"
    />
  </AppFrame>
</template>
