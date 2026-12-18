<script setup lang="ts">
import DecisionDialog from '../../shared/src/DecisionDialog.vue'
import {
  IconDashboard,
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
import { uiMessage } from '../../shared/src/api'
import AppFrame from '../../shared/src/AppFrame.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import { consoleAccessKey, sessionCan } from './access'
import { usePlatform } from '../../shared/src/usePlatform'
import { useWorkspace } from '../../shared/src/useWorkspace'
import { useWorkspaceLoading } from '../../shared/src/workspaceLoading'
import { defineWorkspacePage } from '../../shared/src/defineWorkspacePage'
const pages: Record<string, ReturnType<typeof defineWorkspacePage>> = {
  overview: defineWorkspacePage(() => import('./pages/OverviewPage.vue')),
  apis: defineWorkspacePage(() => import('./pages/APIsPage.vue')),
  schemas: defineWorkspacePage(() => import('./pages/SchemasPage.vue')),
  groups: defineWorkspacePage(() => import('./pages/GroupsPage.vue')),
  upstreams: defineWorkspacePage(() => import('./pages/UpstreamsPage.vue')),
  'webhook-delivery': defineWorkspacePage(() => import('./pages/WebhookDeliveryPage.vue')),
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
  },
  {
    name: 'versions',
    title: t('console.publishRelease'),
    icon: IconBranch,
  },
  { name: 'apis', title: t('console.apis'), icon: IconCode, group: t('console.apiManagement') },
  {
    name: 'schemas',
    title: t('schemas.title'),
    icon: IconCodeBlock,
    group: t('console.apiManagement'),
  },
  {
    name: 'groups',
    title: t('console.apiGroups'),
    icon: IconApps,
    group: t('console.apiManagement'),
  },
  {
    name: 'upstreams',
    title: t('console.upstreams'),
    icon: IconCloud,
    group: t('console.apiManagement'),
  },
  {
    name: 'bundles',
    title: t('console.apiBundles'),
    icon: IconImport,
    group: t('console.apiManagement'),
  },
  {
    name: 'webhook-delivery',
    title: t('webhookDelivery.title'),
    icon: IconSend,
    group: t('console.apiManagement'),
  },
  {
    name: 'developers',
    title: t('common.developers'),
    icon: IconUserGroup,
    group: t('console.accessManagement'),
  },
  {
    name: 'applications',
    title: t('common.applications'),
    icon: IconStorage,
    group: t('console.accessManagement'),
  },
  {
    name: 'operators',
    title: t('operators.title'),
    icon: IconIdcard,
    group: t('console.accessManagement'),
  },
  {
    name: 'management-clients',
    title: t('console.managementApplications'),
    icon: IconLock,
    group: t('console.accessManagement'),
  },
  {
    name: 'logs',
    title: t('common.requestLogs'),
    icon: IconFile,
    group: t('console.monitoringAndAudit'),
  },
  {
    name: 'audit',
    title: t('console.auditLog'),
    icon: IconHistory,
    group: t('console.monitoringAndAudit'),
  },
  {
    name: 'settings',
    title: t('console.settings'),
    icon: IconSettings,
    group: t('console.system'),
  },
])
const details = computed<Record<string, string>>(() => ({
  overview: t('console.trackReleasesApplicationOnboardingAndRequestMetrics'),
  apis: t('console.definePublicRoutesRequestAndResponseMappingsAnd'),
  schemas: t('schemas.description'),
  groups: t('console.groupApisByPurposeSoDevelopersCanFind'),
  upstreams: t('console.manageUpstreamConnectionsPublishedConfigurationAndSigningCredentials'),
  'webhook-delivery': t('webhookDelivery.description'),
  bundles: t('console.transferApiConfigurationBetweenDeploymentsAndReviewThe'),
  operators: t('operators.description'),
  'management-clients': t('console.issueServiceCredentialsAndChoosePermissionsForRest'),
  versions: t('console.publishConfigurationSnapshotsOrRestoreAPreviousRelease'),
  developers: t('console.createDeveloperAccountsAndManageTheirDirectApi'),
  applications: t('console.reviewDeveloperApplicationsAndManageTheirAccessAnd'),
  logs: t('console.filterRedactedRequestLogsByApplicationApiOr'),
  audit: t('console.reviewAuditEventsForApiGrantsCredentialsAnd'),
  settings: t('console.managePlatformDetailsCredentialLifetimesApiDefaultsAnd'),
}))

const currentPage = ref<{ canLeave?: () => boolean | Promise<boolean> }>()
const { page, params, session, loading, error, setPage, logout, restoreSession } = useWorkspace(
  navigation.value.map((item) => item.name),
  () => currentPage.value?.canLeave?.() ?? true,
  (name) => name !== 'apis' || (currentPage.value?.canLeave?.() ?? true),
)
useWorkspaceLoading(loading)
const scopeForPage: Record<string, string> = {
  overview: 'overview:read',
  apis: 'apis:read',
  schemas: 'schemas:read',
  groups: 'groups:read',
  upstreams: 'upstreams:read',
  'webhook-delivery': 'webhooks:read',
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
function navigate(name: string, nextParams?: URLSearchParams) {
  if (allowedPage(name)) setPage(name, nextParams)
}
provide(consoleAccessKey, {
  can: (scope, kind, id) => sessionCan(session.value, scope, kind, id),
  isAdmin: () => session.value?.role === 'admin',
})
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
  description: details.value[page.value],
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
      @page="navigate"
      @logout="logout"
    >
      <p
        v-if="error"
        class="error-notice"
        role="alert"
      >
        {{ uiMessage(error) }}
      </p>
      <p
        v-if="!allowedPage(page)"
        class="error-notice"
      >
        {{ t('operators.noAccess') }}
      </p>
      <component
        v-if="allowedPage(page)"
        ref="currentPage"
        :is="pages[page]"
        :key="page"
        :heading="heading"
        v-bind="
          page === 'settings'
            ? { accountEmail: session.email, refreshPlatform }
            : page === 'logs' ||
                page === 'versions' ||
                page === 'overview' ||
                page === 'applications' ||
                page === 'apis'
              ? { params }
              : {}
        "
        v-on="
          page === 'logs'
            ? { filters: updateLogFilters }
            : page === 'overview' || page === 'apis'
              ? { navigate }
              : {}
        "
      />
    </AppFrame>
    <DecisionDialog />
  </ConfigProvider>
</template>
