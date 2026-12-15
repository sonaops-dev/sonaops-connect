<script setup lang="ts">
import {
  Activity,
  BookOpen,
  Boxes,
  Cable,
  ClipboardCheck,
  FileUp,
  Database,
  GitBranch,
  LayoutDashboard,
  KeyRound,
  Settings,
  Users,
} from '@lucide/vue'
import { computed, defineAsyncComponent } from 'vue'
import AppFrame from '../../shared/src/AppFrame.vue'
import Gate from '../../shared/src/Gate.vue'
import { usePlatform } from '../../shared/src/usePlatform'
import { useWorkspace } from '../../shared/src/useWorkspace'
const pages: Record<string, ReturnType<typeof defineAsyncComponent>> = {
  overview: defineAsyncComponent(() => import('./pages/OverviewPage.vue')),
  apis: defineAsyncComponent(() => import('./pages/APIsPage.vue')),
  groups: defineAsyncComponent(() => import('./pages/GroupsPage.vue')),
  upstreams: defineAsyncComponent(() => import('./pages/UpstreamsPage.vue')),
  bundles: defineAsyncComponent(() => import('./pages/APIBundlesPage.vue')),
  'management-clients': defineAsyncComponent(() => import('./pages/ManagementClientsPage.vue')),
  versions: defineAsyncComponent(() => import('./pages/VersionsPage.vue')),
  developers: defineAsyncComponent(() => import('./pages/DevelopersPage.vue')),
  applications: defineAsyncComponent(() => import('./pages/ApplicationsPage.vue')),
  logs: defineAsyncComponent(() => import('./pages/LogsPage.vue')),
  audit: defineAsyncComponent(() => import('./pages/AuditPage.vue')),
  settings: defineAsyncComponent(() => import('./pages/SettingsPage.vue')),
}

const navigation = [
  { name: 'overview', title: 'Overview', icon: LayoutDashboard, group: 'Workspace' },
  { name: 'apis', title: 'APIs', icon: BookOpen, group: 'API configuration' },
  { name: 'groups', title: 'API groups', icon: Boxes, group: 'API configuration' },
  { name: 'upstreams', title: 'Upstreams', icon: Cable, group: 'API configuration' },
  { name: 'bundles', title: 'API bundles', icon: FileUp, group: 'API configuration' },
  { name: 'versions', title: 'Publish release', icon: GitBranch, group: 'API configuration' },
  { name: 'developers', title: 'Developers', icon: Users, group: 'Access management' },
  { name: 'applications', title: 'Applications', icon: Database, group: 'Access management' },
  { name: 'management-clients', title: 'Management applications', icon: KeyRound, group: 'Access management' },
  { name: 'logs', title: 'Request logs', icon: Activity, group: 'Platform operations' },
  { name: 'audit', title: 'Audit log', icon: ClipboardCheck, group: 'Platform operations' },
  { name: 'settings', title: 'Settings', icon: Settings, group: 'Platform operations' },
]
const details: Record<string, string> = {
  overview: 'Track releases, application onboarding, and request metrics.',
  apis: 'Define public routes, request and response mappings, and errors.',
  groups: 'Group APIs by purpose so developers can find them in the portal.',
  upstreams: 'Manage upstream connections, published configuration, and signing credentials.',
  bundles: 'Transfer API configuration between deployments and review the changes before publication.',
  'management-clients': 'Issue service credentials and choose permissions for REST and MCP.',
  versions: 'Publish configuration snapshots or restore a previous release. Access changes take effect separately.',
  developers: 'Create developer accounts and manage their direct API grants.',
  applications: 'Review developer applications and manage their access and IP allowlists.',
  logs: 'Filter redacted request logs by application, API, or HTTP status.',
  audit: 'Review audit events for API grants, credentials, and configuration.',
  settings: 'Manage platform details, credential lifetimes, API defaults, and log retention.',
}

const { page, session, loading, error, setPage, logout } = useWorkspace(
  navigation.map((item) => item.name),
)
const { platform, refreshPlatform } = usePlatform('Admin Console')
const heading = computed(() => ({
  title: navigation.find((item) => item.name === page.value)?.title ?? '',
  description: details[page.value],
}))
</script>

<template>
  <div v-if="loading" class="loading" role="status">Connecting to Admin Console…</div>
  <Gate v-else-if="!session" mode="console" :error="error" :platform="platform" />
  <AppFrame
    v-else
    mode="console"
    :page="page"
    :session="session"
    :navigation="navigation"
    :platform="platform"
    @page="setPage"
    @logout="logout"
  >
    <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
    <component
      :is="pages[page]"
      :key="page"
      :heading="heading"
      v-bind="page === 'settings' ? { accountEmail: session.email, refreshPlatform } : {}"
      v-on="page === 'overview' ? { navigate: setPage } : {}"
    />
  </AppFrame>
</template>
