<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed } from 'vue'
import {
  IconApps,
  IconCloud,
  IconCode,
  IconExclamationCircle,
  IconImport,
  IconThunderbolt,
  IconUserGroup,
} from '@arco-design/web-vue/es/icon'
import { Alert, Avatar, Button, Card, Statistic } from '@arco-design/web-vue'
import { usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import type { Overview } from '../../../shared/src/api'
import { admin } from '../consoleAPI'
import { useConsoleAccess } from '../access'

const props = defineProps<{ heading: PageHeading }>()
const emit = defineEmits<{ navigate: [name: string] }>()
const access = useConsoleAccess()
const {
  data: overview,
  busy,
  error,
  refresh,
  status,
} = usePageData(() => admin.get<Overview>('overview'), undefined)
providePageVisibility(status, refresh)
const resources = computed(() => [
  { icon: IconCode, title: t('overviewConsole.apiCount'), count: overview.value?.apis },
  {
    icon: IconApps,
    title: t('overview.developerApplications'),
    count: overview.value?.applications,
  },
  { icon: IconUserGroup, title: t('common.developers'), count: overview.value?.developers },
])
const actions = computed(() =>
  [
    { icon: IconCode, page: 'apis', scope: 'apis:read', label: t('overview.manageApis') },
    { icon: IconImport, page: 'bundles', scope: 'bundles:read', label: t('overview.importApis') },
    {
      icon: IconCloud,
      page: 'upstreams',
      scope: 'upstreams:read',
      label: t('overview.registerUpstream'),
    },
    {
      icon: IconUserGroup,
      page: 'developers',
      scope: 'developers:read',
      label: t('overview.manageAccess'),
    },
  ].filter((action) => access.can(action.scope)),
)
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <template v-if="overview">
      <Alert
        v-if="overview.errors > 0"
        type="warning"
        class="overview-alert"
      >
        {{ t('overviewConsole.failuresNotice', { count: overview.errors }) }}
        <Button
          v-if="access.can('logs:read')"
          type="text"
          @click="emit('navigate', 'logs')"
          >{{ t('overviewConsole.viewLogs') }}</Button
        >
      </Alert>
      <div class="workplace-grid">
        <Card
          :bordered="false"
          class="workplace-main"
        >
          <section aria-labelledby="overview-traffic">
            <div class="section-heading">
              <h2 id="overview-traffic">{{ t('overviewConsole.traffic') }}</h2>
              <p>{{ t('overviewConsole.last24Hours') }}</p>
            </div>
            <div class="workplace-stats">
              <div class="workplace-stat">
                <Avatar :size="48"><IconThunderbolt /></Avatar>
                <Statistic
                  :title="t('overview.requests')"
                  :value="overview.calls"
                  show-group-separator
                />
              </div>
              <div class="workplace-stat">
                <Avatar :size="48"><IconExclamationCircle /></Avatar>
                <Statistic
                  :title="t('overviewConsole.nonSuccess')"
                  :value="overview.errors"
                  show-group-separator
                />
              </div>
            </div>
          </section>
          <section aria-labelledby="overview-resources">
            <div class="section-heading">
              <h2 id="overview-resources">{{ t('overviewConsole.resources') }}</h2>
              <p>{{ t('overviewConsole.accessScope') }}</p>
            </div>
            <div class="workplace-stats">
              <div
                v-for="metric in resources"
                :key="metric.title"
                class="workplace-stat"
              >
                <Avatar :size="48"><component :is="metric.icon" /></Avatar>
                <Statistic
                  :title="metric.title"
                  :value="metric.count"
                  show-group-separator
                >
                  <template
                    v-if="metric.count == null"
                    #value
                    >-</template
                  >
                </Statistic>
              </div>
            </div>
          </section>
        </Card>
        <div
          v-if="actions.length || access.isAdmin()"
          class="workplace-side"
        >
          <Card
            v-if="actions.length"
            :bordered="false"
            :title="t('overview.quickActions')"
          >
            <div class="workplace-shortcuts">
              <Button
                v-for="action in actions"
                :key="action.page"
                type="text"
                @click="emit('navigate', action.page)"
              >
                <component
                  :is="action.icon"
                  aria-hidden="true"
                />
                <span>{{ action.label }}</span>
              </Button>
            </div>
          </Card>
          <Card
            v-if="access.isAdmin()"
            :bordered="false"
            :title="t('overview.currentRelease')"
          >
            <p>
              {{
                overview.active_version
                  ? t('overview.activeReleaseNumber', { id: overview.active_version })
                  : t('overview.noReleasePublishedYet')
              }}
            </p>
            <p class="muted">{{ t('overviewConsole.releaseHelp') }}</p>
            <Button
              type="outline"
              @click="emit('navigate', 'versions')"
              >{{ t('overview.manageReleases') }}</Button
            >
          </Card>
        </div>
      </div>
      <Card
        v-if="access.isAdmin() && !overview.active_version"
        :title="t('overview.getStarted')"
        :bordered="false"
        class="overview-section"
      >
        <ol class="setup-steps">
          <li>
            <strong>{{ t('overview.registerAnUpstream') }}</strong>
            <p>{{ t('overview.configureAndTestTheServiceConnection') }}</p>
          </li>
          <li>
            <strong>{{ t('overview.createAnApi') }}</strong>
            <p>{{ t('overview.defineThePublicContractAndMappings') }}</p>
          </li>
          <li>
            <strong>{{ t('overview.publishAndGrantAccess') }}</strong>
            <p>{{ t('overview.releaseTheApiAndGrantDeveloperAccess') }}</p>
          </li>
        </ol>
      </Card>
    </template>
  </PageView>
</template>

<style scoped>
.overview-section {
  margin-top: 16px;
}
.overview-alert {
  margin-bottom: 16px;
}
.workplace-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(260px, 30%);
  align-items: start;
  gap: 16px;
}
.workplace-grid:has(.workplace-main:only-child) {
  grid-template-columns: minmax(0, 1fr);
}
.workplace-main :deep(.arco-card-body) {
  padding: 20px;
  display: grid;
  gap: 20px;
}
.workplace-main section + section {
  border-top: 1px solid var(--color-border-2);
  padding-top: 20px;
}
.workplace-side {
  display: grid;
  gap: 16px;
}
.workplace-side p {
  margin-bottom: 12px;
}
@container workspace (max-width: 760px) {
  .workplace-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
.section-heading {
  display: flex;
  align-items: baseline;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.section-heading h2 {
  font-size: 16px;
  margin: 0;
}
.section-heading p {
  color: var(--color-text-3);
  margin: 0;
}
.setup-steps {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 200px), 1fr));
  gap: 20px;
  padding-left: 24px;
}
.setup-steps p {
  color: var(--color-text-3);
  margin-top: 6px;
}
</style>
