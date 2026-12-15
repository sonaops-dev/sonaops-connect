<script setup lang="ts">
import { Activity, BookOpen, Boxes, Braces, CircleHelp, LayoutDashboard, ShieldCheck } from '@lucide/vue'
import { computed, defineAsyncComponent, ref } from 'vue'
import AppFrame from '../../shared/src/AppFrame.vue'
import Gate from '../../shared/src/Gate.vue'
import { useWorkspace } from '../../shared/src/useWorkspace'
const pages: Record<string, ReturnType<typeof defineAsyncComponent>> = {
  overview: defineAsyncComponent(() => import('./pages/OverviewPage.vue')),
  catalog: defineAsyncComponent(() => import('./pages/CatalogPage.vue')),
  applications: defineAsyncComponent(() => import('./pages/ApplicationsPage.vue')),
  permissions: defineAsyncComponent(() => import('./pages/PermissionsPage.vue')),
  debug: defineAsyncComponent(() => import('./pages/DebugPage.vue')),
  logs: defineAsyncComponent(() => import('./pages/LogsPage.vue')),
  help: defineAsyncComponent(() => import('./pages/HelpPage.vue')),
}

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

const { page, session, loading, bootstrap, error, setPage, logout } = useWorkspace(
  navigation.map((item) => item.name),
  'portal',
)
const heading = computed(() => ({
  title: navigation.find((item) => item.name === page.value)?.title ?? '',
  description: details[page.value],
}))
const debugSelection = ref('')
function openDebug(id: string) {
  debugSelection.value = id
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
    <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
    <component
      :is="pages[page]"
      :key="page"
      :heading="heading"
      v-bind="page === 'debug' ? { selected: debugSelection } : {}"
      v-on="page === 'overview' ? { navigate: setPage } : page === 'catalog' ? { debug: openDebug } : {}"
    />
  </AppFrame>
</template>
