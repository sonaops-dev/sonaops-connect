<script setup lang="ts">
import { IconDashboard, IconBook, IconApps, IconCode, IconQuestionCircle, IconUser, IconList } from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, ref } from 'vue'
import AppFrame from '../../shared/src/AppFrame.vue'
import Gate from '../../shared/src/Gate.vue'
import { usePlatform } from '../../shared/src/usePlatform'
import { useWorkspace } from '../../shared/src/useWorkspace'
const pages: Record<string, ReturnType<typeof defineAsyncComponent>> = {
  overview: defineAsyncComponent(() => import('./pages/OverviewPage.vue')),
  catalog: defineAsyncComponent(() => import('./pages/CatalogPage.vue')),
  applications: defineAsyncComponent(() => import('./pages/ApplicationsPage.vue')),
  account: defineAsyncComponent(() => import('./pages/AccountPage.vue')),
  debug: defineAsyncComponent(() => import('./pages/DebugPage.vue')),
  logs: defineAsyncComponent(() => import('./pages/LogsPage.vue')),
  help: defineAsyncComponent(() => import('./pages/HelpPage.vue')),
}

const navigation = [
  { name: 'overview', title: 'Overview', icon: IconDashboard, group: 'Workspace' },
  { name: 'catalog', title: 'API documentation', icon: IconBook, group: 'APIs and debugging' },
  { name: 'debug', title: 'API debugger', icon: IconCode, group: 'APIs and debugging' },
  { name: 'applications', title: 'My Applications', icon: IconApps, group: 'Applications and access' },
  { name: 'logs', title: 'Request logs', icon: IconList, group: 'Applications and access' },
  { name: 'help', title: 'Getting started', icon: IconQuestionCircle, group: 'Developer tools' },
  { name: 'account', title: 'Account', icon: IconUser, group: 'Developer tools' },
]
const details: Record<string, string> = {
  overview: 'View your applications, available APIs, and recent calls.',
  catalog: 'Browse APIs available to your developer account and download their OpenAPI documents.',
  debug: 'Call available APIs through the gateway with a short-lived application token.',
  applications: 'Create applications and manage API scope, credentials, and IP allowlists.',
  logs: 'Search redacted request logs for your applications.',
  help: 'Use OAuth 2.0 Client Credentials to obtain a token and call APIs.',
  account: 'Manage your password and portal sessions.',
}

const currentPage = ref<{ canLeave?: () => boolean }>()
const { page, session, loading, error, setPage, logout, signIn } = useWorkspace(
  navigation.map((item) => item.name),
  () => currentPage.value?.canLeave?.() ?? true,
)
const { platform } = usePlatform('Developer Portal')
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
  <Gate v-else-if="!session" mode="portal" :error="error" :platform="platform" @retry="signIn" />
  <AppFrame
    v-else
    mode="portal"
    :page="page"
    :session="session"
    :navigation="navigation"
    :platform="platform"
    @page="setPage"
    @logout="logout"
  >
    <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
    <component
      ref="currentPage"
      :is="pages[page]"
      :key="page"
      :heading="heading"
      v-bind="page === 'debug' ? { selected: debugSelection } : page === 'account' ? { email: session.email } : {}"
      v-on="page === 'overview' ? { navigate: setPage } : page === 'catalog' ? { debug: openDebug } : {}"
    />
  </AppFrame>
</template>
