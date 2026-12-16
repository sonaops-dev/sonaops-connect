<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed } from 'vue'
import { Alert, Button, Card, Col, Row, Statistic } from '@arco-design/web-vue'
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
  { title: t('overviewConsole.apiCount'), count: overview.value?.apis },
  { title: t('overview.developerApplications'), count: overview.value?.applications },
  { title: t('common.developers'), count: overview.value?.developers },
])
const actions = computed(() =>
  [
    { page: 'apis', scope: 'apis:read', label: t('overview.manageApis') },
    { page: 'bundles', scope: 'bundles:read', label: t('overview.importApis') },
    { page: 'upstreams', scope: 'upstreams:read', label: t('overview.registerUpstream') },
    { page: 'developers', scope: 'developers:read', label: t('overview.manageAccess') },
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
      <section aria-labelledby="overview-traffic">
        <div class="section-heading">
          <h2 id="overview-traffic">{{ t('overviewConsole.traffic') }}</h2>
          <p>{{ t('overviewConsole.last24Hours') }}</p>
        </div>
        <Row :gutter="[16, 16]">
          <Col
            :xs="12"
            :md="12"
            ><Card
              ><Statistic
                :title="t('overview.requests')"
                :value="overview.calls" /></Card
          ></Col>
          <Col
            :xs="12"
            :md="12"
            ><Card
              ><Statistic
                :title="t('overviewConsole.nonSuccess')"
                :value="overview.errors" /></Card
          ></Col>
        </Row>
      </section>
      <section
        class="overview-section"
        aria-labelledby="overview-resources"
      >
        <div class="section-heading">
          <h2 id="overview-resources">{{ t('overviewConsole.resources') }}</h2>
          <p>{{ t('overviewConsole.accessScope') }}</p>
        </div>
        <Row :gutter="[16, 16]">
          <Col
            v-for="metric in resources"
            :key="metric.title"
            :xs="24"
            :md="8"
          >
            <Card
              ><Statistic
                v-if="metric.count != null"
                :title="metric.title"
                :value="metric.count"
              /><Statistic
                v-else
                :title="metric.title"
                ><template #value>—</template></Statistic
              ></Card
            >
          </Col>
        </Row>
      </section>
      <Card
        v-if="access.isAdmin()"
        :title="t('overview.currentRelease')"
        class="overview-section"
      >
        <p>
          {{
            overview.active_version
              ? t('overview.activeReleaseNumber', { id: overview.active_version })
              : t('overview.noReleasePublishedYet')
          }}
        </p>
        <p class="muted">{{ t('overviewConsole.releaseHelp') }}</p>
        <Button @click="emit('navigate', 'versions')">{{ t('overview.manageReleases') }}</Button>
      </Card>
      <Card
        v-if="actions.length"
        :title="t('overview.quickActions')"
        class="overview-section"
      >
        <div class="action-row">
          <Button
            v-for="action in actions"
            :key="action.page"
            @click="emit('navigate', action.page)"
            >{{ action.label }}</Button
          >
        </div>
      </Card>
      <Card
        v-if="access.isAdmin() && !overview.active_version"
        :title="t('overview.getStarted')"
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
  margin-top: 24px;
}
.overview-section p {
  margin-bottom: 12px;
}
.overview-alert {
  margin-bottom: 24px;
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
  grid-template-columns: repeat(3, 1fr);
  gap: 20px;
  padding-left: 24px;
}
.setup-steps p {
  color: var(--color-text-3);
  margin-top: 6px;
}
@media (max-width: 700px) {
  .setup-steps {
    grid-template-columns: 1fr;
  }
}
</style>
