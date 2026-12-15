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
  { name: 'overview', title: 'Overview', icon: LayoutDashboard, group: 'Workspace' },
  { name: 'catalog', title: 'API documentation', icon: BookOpen, group: 'APIs and debugging' },
  { name: 'debug', title: 'API debugger', icon: Braces, group: 'APIs and debugging' },
  { name: 'applications', title: 'My Applications', icon: Boxes, group: 'Applications and access' },
  { name: 'permissions', title: 'Access history', icon: ShieldCheck, group: 'Applications and access' },
  { name: 'logs', title: 'Request logs', icon: Activity, group: 'Applications and access' },
  { name: 'help', title: 'Getting started', icon: CircleHelp, group: 'Developer tools' },
]
const details: Record<string, string> = {
  overview: 'View your applications, access requests, and recent calls.',
  catalog: 'Browse published APIs, explore their requests and responses, and download OpenAPI documents.',
  debug: 'Call published APIs through the gateway with a short-lived application token.',
  applications: 'Create applications and manage their credentials and IP allowlists.',
  permissions: 'View API permissions and request decisions by application.',
  logs: 'Search redacted request logs for your applications.',
  help: 'Use OAuth 2.0 Client Credentials to obtain a token and call APIs.',
}

const { page, session, loading, error, setPage, logout } = useWorkspace(
  navigation.map((item) => item.name),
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
  <div v-if="loading" class="loading" role="status">Connecting to Developer Portal…</div>
  <Gate v-else-if="!session" mode="portal" :error="error" />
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
