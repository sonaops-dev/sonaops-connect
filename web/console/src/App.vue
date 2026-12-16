<script setup lang="ts">
import { IconDashboard, IconCode, IconApps, IconCloud, IconFile, IconImport, IconStorage, IconBranch, IconLock, IconSettings, IconUserGroup } from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, ref } from 'vue'
import { ConfigProvider } from '@arco-design/web-vue'
import { arcoLocale, t } from '../../shared/src/locale'
import { uiMessage } from '../../shared/src/api'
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

const navigation = computed(() => [
  { name: 'overview', title: t('common.overview'), icon: IconDashboard, group: t('common.workspace') },
  { name: 'apis', title: t('console.apis'), icon: IconCode, group: t('console.apiManagement') },
  { name: 'groups', title: t('console.apiGroups'), icon: IconApps, group: t('console.apiManagement') },
  { name: 'upstreams', title: t('console.upstreams'), icon: IconCloud, group: t('console.apiManagement') },
  { name: 'bundles', title: t('console.apiBundles'), icon: IconImport, group: t('console.apiManagement') },
  { name: 'versions', title: t('console.publishRelease'), icon: IconBranch, group: t('console.releaseManagement') },
  { name: 'developers', title: t('common.developers'), icon: IconUserGroup, group: t('console.accessManagement') },
  { name: 'applications', title: t('common.applications'), icon: IconStorage, group: t('console.accessManagement') },
  { name: 'management-clients', title: t('console.managementApplications'), icon: IconLock, group: t('console.accessManagement') },
  { name: 'logs', title: t('common.requestLogs'), icon: IconFile, group: t('console.monitoringAndAudit') },
  { name: 'audit', title: t('console.auditLog'), icon: IconFile, group: t('console.monitoringAndAudit') },
  { name: 'settings', title: t('console.settings'), icon: IconSettings, group: t('console.system') },
])
const details = computed<Record<string, string>>(() => ({
  overview: t('console.trackReleasesApplicationOnboardingAndRequestMetrics'),
  apis: t('console.definePublicRoutesRequestAndResponseMappingsAnd'),
  groups: t('console.groupApisByPurposeSoDevelopersCanFind'),
  upstreams: t('console.manageUpstreamConnectionsPublishedConfigurationAndSigningCredentials'),
  bundles: t('console.transferApiConfigurationBetweenDeploymentsAndReviewThe'),
  'management-clients': t('console.issueServiceCredentialsAndChoosePermissionsForRest'),
  versions: t('console.publishConfigurationSnapshotsOrRestoreAPreviousRelease'),
  developers: t('console.createDeveloperAccountsAndManageTheirDirectApi'),
  applications: t('console.reviewDeveloperApplicationsAndManageTheirAccessAnd'),
  logs: t('console.filterRedactedRequestLogsByApplicationApiOr'),
  audit: t('console.reviewAuditEventsForApiGrantsCredentialsAnd'),
  settings: t('console.managePlatformDetailsCredentialLifetimesApiDefaultsAnd'),
}))

const currentPage = ref<{ canLeave?: () => boolean }>()
const { page, session, loading, error, setPage, logout, signIn } = useWorkspace(
  navigation.value.map((item) => item.name),
  () => currentPage.value?.canLeave?.() ?? true,
)
const { platform, refreshPlatform } = usePlatform('common.adminConsole')
const heading = computed(() => ({
  title: navigation.value.find((item) => item.name === page.value)?.title ?? '',
  description: details.value[page.value],
}))
</script>

<template>
  <ConfigProvider :locale="arcoLocale">
    <div v-if="loading" class="loading" role="status">{{ t('console.connectingToAdminConsole') }}</div>
    <Gate v-else-if="!session" mode="console" :error="error" :platform="platform" @retry="signIn" />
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
      <p v-if="error" class="error-notice" role="alert">{{ uiMessage(error) }}</p>
      <component
        ref="currentPage"
        :is="pages[page]"
        :key="page"
        :heading="heading"
        v-bind="page === 'settings' ? { accountEmail: session.email, refreshPlatform } : {}"
        v-on="page === 'overview' ? { navigate: setPage } : {}"
      />
    </AppFrame>
  </ConfigProvider>
</template>
