<script setup lang="ts">
import DecisionDialog from '../../shared/src/DecisionDialog.vue'
import {
  IconDashboard,
  IconArchive,
  IconCode,
  IconCodeBlock,
  IconApps,
  IconCloud,
  IconFile,
  IconHistory,
  IconIdcard,
  IconImport,
  IconStorage,
  IconBranch,
  IconLock,
  IconSend,
  IconSettings,
  IconUserGroup,
} from '@arco-design/web-vue/es/icon'
import { computed, ref, provide, watch } from 'vue'
import { Alert, Button, ConfigProvider } from '@arco-design/web-vue'
import { arcoLocale, t } from '../../shared/src/locale'
import { request, uiMessage, type Session } from '../../shared/src/api'
import PageHeader from '../../shared/src/PageHeader.vue'
import AppFrame from '../../shared/src/AppFrame.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import { consoleAccessKey, sessionCan } from './access'
import { usePlatform } from '../../shared/src/usePlatform'
import { useWorkspace } from '../../shared/src/useWorkspace'
import { useWorkspaceLoading } from '../../shared/src/workspaceLoading'
import { defineWorkspacePage } from '../../shared/src/defineWorkspacePage'
import { provideProducts } from './products'

const pages: Record<string, ReturnType<typeof defineWorkspacePage>> = {
  overview: defineWorkspacePage(() => import('./pages/OverviewPage.vue')),
  products: defineWorkspacePage(() => import('./pages/ProductsPage.vue')),
  apis: defineWorkspacePage(() => import('./pages/APIsPage.vue')),
  schemas: defineWorkspacePage(() => import('./pages/SchemasPage.vue')),
  'api-groups': defineWorkspacePage(() => import('./pages/GroupsPage.vue')),
  services: defineWorkspacePage(() => import('./pages/ServicesPage.vue')),
  'event-types': defineWorkspacePage(() => import('./pages/WebhooksPage.vue')),
  'event-endpoints': defineWorkspacePage(() => import('./pages/WebhooksPage.vue')),
  'event-deliveries': defineWorkspacePage(() => import('./pages/WebhooksPage.vue')),
  'inbound-endpoints': defineWorkspacePage(() => import('./pages/WebhooksPage.vue')),
  'inbound-receipts': defineWorkspacePage(() => import('./pages/WebhooksPage.vue')),

  bundles: defineWorkspacePage(() => import('./pages/APIBundlesPage.vue')),
  operators: defineWorkspacePage(() => import('./pages/OperatorsPage.vue')),
  'management-clients': defineWorkspacePage(() => import('./pages/ManagementClientsPage.vue')),
  versions: defineWorkspacePage(() => import('./pages/VersionsPage.vue')),
  developers: defineWorkspacePage(() => import('./pages/DevelopersPage.vue')),
  applications: defineWorkspacePage(() => import('./pages/ApplicationsPage.vue')),
  logs: defineWorkspacePage(() => import('./pages/LogsPage.vue')),
  audit: defineWorkspacePage(() => import('./pages/AuditPage.vue')),
  settings: defineWorkspacePage(() => import('./pages/SettingsPage.vue')),
}

const navigation = computed(() => [
  {
    name: 'overview',
    title: t('common.overview'),
    icon: IconDashboard,
    scope: t('console.platformScope'),
  },
  {
    name: 'products',
    title: t('products.title'),
    icon: IconArchive,
    group: t('console.apiManagement'),
  },
  {
    name: 'api-groups',
    title: t('console.apiGroups'),
    icon: IconApps,
    group: t('console.apiManagement'),
  },
  { name: 'apis', title: t('console.apis'), icon: IconCode, group: t('console.apiManagement') },
  {
    name: 'schemas',
    title: t('schemas.title'),
    icon: IconCodeBlock,
    group: t('console.apiManagement'),
  },
  {
    name: 'services',
    title: t('console.services'),
    icon: IconCloud,
    group: t('console.apiManagement'),
  },
  {
    name: 'versions',
    title: t('console.releasesAndDeployments'),
    icon: IconBranch,
    group: t('console.releaseManagement'),
    scope: t('console.platformScope'),
  },
  {
    name: 'bundles',
    title: t('console.apiBundles'),
    icon: IconImport,
    group: t('console.releaseManagement'),
  },
  {
    name: 'event-types',
    title: t('wh.event-types'),
    icon: IconCodeBlock,
    group: t('console.webhooks'),
  },
  {
    name: 'event-endpoints',
    title: t('wh.event-endpoints'),
    icon: IconCloud,
    group: t('console.webhooks'),
  },
  {
    name: 'event-deliveries',
    title: t('wh.event-deliveries'),
    icon: IconSend,
    group: t('console.webhooks'),
  },
  {
    name: 'inbound-endpoints',
    title: t('wh.inbound-endpoints'),
    icon: IconStorage,
    group: t('console.webhooks'),
  },
  {
    name: 'inbound-receipts',
    title: t('wh.inbound-receipts'),
    icon: IconHistory,
    group: t('console.webhooks'),
  },
  {
    name: 'developers',
    title: t('common.developers'),
    icon: IconUserGroup,
    group: t('console.developerAccess'),
  },
  {
    name: 'applications',
    title: t('common.applications'),
    icon: IconStorage,
    group: t('console.developerAccess'),
  },
  {
    name: 'logs',
    title: t('common.requestLogs'),
    icon: IconFile,
    scope: t('console.platformScope'),
    group: t('console.monitoringAndAudit'),
  },
  {
    name: 'audit',
    title: t('console.auditLog'),
    icon: IconHistory,
    scope: t('console.platformScope'),
    group: t('console.monitoringAndAudit'),
  },
  {
    name: 'operators',
    title: t('operators.title'),
    icon: IconIdcard,
    group: t('console.system'),
  },
  {
    name: 'management-clients',
    title: t('console.managementApplications'),
    icon: IconLock,
    group: t('console.system'),
  },
  {
    name: 'settings',
    title: t('console.settings'),
    icon: IconSettings,
    group: t('console.system'),
  },
])
const currentPage = ref<{ canLeave?: () => boolean | Promise<boolean> }>()
const { page, params, session, loading, error, setPage, logout, restoreSession } = useWorkspace(
  navigation.value.map((item) => item.name),
  () => currentPage.value?.canLeave?.() ?? true,
  (name, next) => {
    if (
      name === 'apis' &&
      next.get('id') &&
      next.get('id') === params.value.get('id') &&
      next.get('service') === params.value.get('service')
    )
      return true
    return !['apis', 'services'].includes(name) || (currentPage.value?.canLeave?.() ?? true)
  },
)
useWorkspaceLoading(loading)
const scopeForPage: Record<string, string> = {
  overview: 'overview:read',
  products: 'products:read',
  apis: 'apis:read',
  schemas: 'schemas:read',
  'api-groups': 'api-groups:read',
  services: 'services:read',
  'event-types': 'events:read',
  'event-endpoints': 'events:read',
  'event-deliveries': 'events:read',
  'inbound-endpoints': 'inbound:read',
  'inbound-receipts': 'inbound:read',

  bundles: 'bundles:read',
  versions: 'releases:read',
  developers: 'developers:read',
  applications: 'applications:read',
  logs: 'logs:read',
  audit: 'audit:read',
  settings: 'settings:read',
}
function allowedPage(name: string) {
  return (
    session.value?.role === 'admin' ||
    (!!scopeForPage[name] && sessionCan(session.value, scopeForPage[name]))
  )
}
const visibleNavigation = computed(() => navigation.value.filter((item) => allowedPage(item.name)))
function updateLogFilters(next: URLSearchParams) {
  if (page.value === 'logs') setPage('logs', next, true)
}
async function navigateMenu(name: string) {
  if (
    name === page.value &&
    params.value.toString() &&
    !(await (currentPage.value?.canLeave?.() ?? true))
  )
    return
  const next = new URLSearchParams()
  if (productDirectories.has(name) && selectedProduct.value)
    next.set('product_id', selectedProduct.value)
  navigate(name, next)
}
function navigate(name: string, nextParams?: URLSearchParams, replace = false) {
  if (allowedPage(name)) setPage(name, nextParams, replace)
}
provide(consoleAccessKey, {
  can: (scope, kind, id) => sessionCan(session.value, scope, kind, id),
  isAdmin: () => session.value?.role === 'admin',
  async refreshPermissions() {
    const previous = session.value
    const next = await request<Session>('/manage/session')
    if (session.value === previous) session.value = next
  },
})
const productDirectories = new Set(['apis', 'api-groups', 'services'])
const selectedProduct = computed(() => {
  const id = params.value.get('product_id') || ''
  return productDirectories.has(page.value) &&
    /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(id)
    ? id.toLowerCase()
    : ''
})
const productContext = provideProducts(selectedProduct, (id) => {
  if (!productDirectories.has(page.value)) return
  const next = new URLSearchParams(params.value)
  if (id) next.set('product_id', id)
  else next.delete('product_id')
  navigate(page.value, next)
})
watch(
  () => !!session.value && allowedPage('products'),
  async (permitted) => {
    productContext.data.value = []
    if (!permitted) return
    await productContext.refresh()
  },
  { immediate: true },
)

watch(
  [session, page],
  () => {
    if (session.value && !allowedPage(page.value)) {
      const first = visibleNavigation.value[0]
      if (first) setPage(first.name)
    }
  },
  { immediate: true },
)
const { platform, refreshPlatform } = usePlatform('common.adminConsole', () =>
  session.value && allowedPage(page.value)
    ? (navigation.value.find((item) => item.name === page.value)?.title ?? '')
    : '',
)
const heading = computed(() => ({
  title: navigation.value.find((item) => item.name === page.value)?.title ?? '',
}))
</script>

<template>
  <ConfigProvider :locale="arcoLocale">
    <template #empty><EmptyState /></template>
    <Alert
      v-if="!loading && !session && error"
      type="error"
      role="alert"
    >
      {{ uiMessage(error) }}
      <template #action>
        <Button
          type="text"
          @click="restoreSession"
          >{{ t('pageView.refresh') }}</Button
        >
      </template>
    </Alert>
    <AppFrame
      v-else-if="!loading && session"
      mode="console"
      :page="page"
      :session="session"
      :navigation="visibleNavigation"
      :platform="platform"
      @page="navigateMenu"
      @logout="logout"
    >
      <p
        v-if="error"
        class="error-notice"
        role="alert"
      >
        {{ uiMessage(error) }}
      </p>
      <template v-if="!allowedPage(page)">
        <PageHeader :title="heading.title" />
        <p class="error-notice">{{ t('operators.noAccess') }}</p>
      </template>
      <component
        v-if="allowedPage(page)"
        ref="currentPage"
        :is="pages[page]"
        :key="page"
        :heading="heading"
        v-bind="
          page.startsWith('event-') || page.startsWith('inbound-')
            ? { section: page }
            : page === 'settings'
              ? { accountEmail: session.email, refreshPlatform }
              : page === 'logs' ||
                  page === 'versions' ||
                  page === 'overview' ||
                  page === 'applications' ||
                  page === 'services' ||
                  page === 'audit' ||
                  page === 'apis'
                ? { params }
                : {}
        "
        v-on="
          page === 'logs'
            ? { filters: updateLogFilters }
            : page === 'overview' || page === 'apis' || page === 'services' || page === 'audit'
              ? { navigate }
              : {}
        "
      />
    </AppFrame>
    <DecisionDialog />
  </ConfigProvider>
</template>
