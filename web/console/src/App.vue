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
  { name: 'overview', title: 'Overview', icon: LayoutDashboard, group: 'Workspace' },
  { name: 'apis', title: 'APIs', icon: BookOpen, group: 'API configuration' },
  { name: 'groups', title: 'API groups', icon: Boxes, group: 'API configuration' },
  { name: 'upstreams', title: 'Upstreams', icon: Cable, group: 'API configuration' },
  { name: 'versions', title: 'Publish release', icon: GitBranch, group: 'API configuration' },
  { name: 'developers', title: 'Developers', icon: Users, group: 'Access management' },
  { name: 'applications', title: 'Applications', icon: Database, group: 'Access management' },
  { name: 'permissions', title: 'Access requests', icon: ShieldCheck, group: 'Access management' },
  { name: 'logs', title: 'Request logs', icon: Activity, group: 'Platform operations' },
  { name: 'audit', title: 'Audit log', icon: ClipboardCheck, group: 'Platform operations' },
  { name: 'settings', title: 'Settings', icon: Settings, group: 'Platform operations' },
]
const details: Record<string, string> = {
  overview: 'Track releases, application onboarding, and request metrics.',
  apis: 'Define public routes, request and response mappings, and errors.',
  groups: 'Group APIs by purpose so developers can find them in the portal.',
  upstreams: 'Register deployment-approved upstreams for the gateway to call.',
  versions: 'Publish configuration snapshots or restore a previous release. Access changes take effect separately.',
  developers: 'Invite individuals and organizations and manage their access.',
  applications: 'Review developer applications and manage their access and IP allowlists.',
  permissions: 'Review API access requests or grant access directly.',
  logs: 'Filter redacted request logs by application, API, or HTTP status.',
  audit: 'Review audit events for permissions, credentials, and configuration.',
  settings: 'Manage platform details, log retention, and your administrator account.',
}

const { page, session, loading, error, setPage, logout } = useWorkspace(
  navigation.map((item) => item.name),
)
const heading = computed(() => ({
  title: navigation.find((item) => item.name === page.value)?.title ?? '',
  description: details[page.value],
}))
</script>

<template>
  <div v-if="loading" class="loading" role="status">Connecting to Admin Console…</div>
  <Gate v-else-if="!session" mode="console" :error="error" />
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
      v-bind="page === 'settings' ? { accountEmail: session.email } : {}"
      v-on="page === 'overview' ? { navigate: setPage } : {}"
    />
  </AppFrame>
</template>
