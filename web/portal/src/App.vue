<script setup lang="ts">
import DecisionDialog from '../../shared/src/DecisionDialog.vue'
import {
  IconDashboard,
  IconBook,
  IconApps,
  IconCode,
  IconQuestionCircle,
  IconUser,
  IconList,
} from '@arco-design/web-vue/es/icon'
import { computed, ref } from 'vue'
import { Alert, Button, ConfigProvider } from '@arco-design/web-vue'
import { arcoLocale, t } from '../../shared/src/locale'
import { uiMessage } from '../../shared/src/api'
import AppFrame from '../../shared/src/AppFrame.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import { usePlatform } from '../../shared/src/usePlatform'
import { useWorkspace } from '../../shared/src/useWorkspace'
import { useWorkspaceLoading } from '../../shared/src/workspaceLoading'
import { defineWorkspacePage } from '../../shared/src/defineWorkspacePage'
const pages: Record<string, ReturnType<typeof defineWorkspacePage>> = {
  overview: defineWorkspacePage(() => import('./pages/OverviewPage.vue')),
  catalog: defineWorkspacePage(() => import('./pages/CatalogPage.vue')),
  applications: defineWorkspacePage(() => import('./pages/ApplicationsPage.vue')),
  account: defineWorkspacePage(() => import('./pages/AccountPage.vue')),
  debug: defineWorkspacePage(() => import('./pages/DebugPage.vue')),
  logs: defineWorkspacePage(() => import('./pages/LogsPage.vue')),
  help: defineWorkspacePage(() => import('./pages/HelpPage.vue')),
}

const navigation = computed(() => [
  {
    name: 'overview',
    title: t('common.overview'),
    icon: IconDashboard,
    group: t('common.workspace'),
  },
  {
    name: 'catalog',
    title: t('portal.apiDocumentation'),
    icon: IconBook,
    group: t('portal.apisAndDebugging'),
  },
  {
    name: 'debug',
    title: t('portal.apiDebugger'),
    icon: IconCode,
    group: t('portal.apisAndDebugging'),
  },
  {
    name: 'applications',
    title: t('portal.myApplications'),
    icon: IconApps,
    group: t('portal.applicationsAndAccess'),
  },
  {
    name: 'logs',
    title: t('common.requestLogs'),
    icon: IconList,
    group: t('portal.applicationsAndAccess'),
  },
  {
    name: 'help',
    title: t('portal.gettingStarted'),
    icon: IconQuestionCircle,
    group: t('portal.developerTools'),
  },
  {
    name: 'account',
    title: t('portal.account'),
    icon: IconUser,
    group: t('portal.developerTools'),
  },
])
const details = computed<Record<string, string>>(() => ({
  overview: t('portal.viewYourApplicationsAvailableApisAndRecentCalls'),
  catalog: t('portal.browseApisAvailableToYourDeveloperAccountAnd'),
  debug: t('portal.callAvailableApisThroughTheGatewayWithA'),
  applications: t('portal.createApplicationsAndManageApiScopeCredentialsAnd'),
  logs: t('portal.searchRedactedRequestLogsForYourApplications'),
  help: t('portal.useOauth20ClientCredentialsToObtain'),
  account: t('portal.manageYourPasswordAndPortalSessions'),
}))

const currentPage = ref<{
  canLeave?: () => boolean | Promise<boolean>
  canChangeSelection?: (id: string) => boolean | Promise<boolean>
}>()
const { page, params, session, loading, error, setPage, logout, restoreSession } = useWorkspace(
  navigation.value.map((item) => item.name),
  () => currentPage.value?.canLeave?.() ?? true,
  (name, nextParams) =>
    name !== 'debug' ||
    (currentPage.value?.canChangeSelection?.(nextParams.get('api') ?? '') ?? true),
)
useWorkspaceLoading(loading)
const { platform } = usePlatform('common.developerPortal', () =>
  session.value ? (navigation.value.find((item) => item.name === page.value)?.title ?? '') : '',
)
const heading = computed(() => ({
  title: navigation.value.find((item) => item.name === page.value)?.title ?? '',
  description: details.value[page.value],
}))
const debugSelection = computed(() =>
  page.value === 'debug' ? (params.value.get('api') ?? '') : '',
)
const catalogSelection = computed(() =>
  page.value === 'catalog' ? (params.value.get('api') ?? '') : '',
)
const createApplication = ref(false)
function navigate(name: string) {
  if (name === 'create-application') {
    createApplication.value = true
    setPage('applications')
    return
  }
  createApplication.value = false
  setPage(name)
}
function openDebug(id: string) {
  setPage('debug', new URLSearchParams(id ? { api: id } : {}))
}
function selectDebugApi(id: string) {
  setPage('debug', new URLSearchParams(id ? { api: id } : {}), true)
}
function selectCatalogApi(id: string, replace = false) {
  setPage('catalog', new URLSearchParams(id ? { api: id } : {}), replace)
}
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
      mode="portal"
      :page="page"
      :session="session"
      :navigation="navigation"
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
      <component
        ref="currentPage"
        :is="pages[page]"
        :key="page"
        :heading="heading"
        v-bind="
          page === 'logs'
            ? { params }
            : page === 'debug'
              ? { selected: debugSelection }
              : page === 'catalog'
                ? { selected: catalogSelection }
                : page === 'account'
                  ? { email: session.email }
                  : page === 'applications'
                    ? { createOnMount: createApplication }
                    : {}
        "
        v-on="
          page === 'overview'
            ? { navigate }
            : page === 'debug'
              ? { navigate, selectApi: selectDebugApi }
              : page === 'catalog'
                ? { debug: openDebug, selectApi: selectCatalogApi }
                : page === 'applications'
                  ? {
                      createOpened: () => {
                        createApplication = false
                      },
                    }
                  : {}
        "
      />
    </AppFrame>
    <DecisionDialog />
  </ConfigProvider>
</template>
