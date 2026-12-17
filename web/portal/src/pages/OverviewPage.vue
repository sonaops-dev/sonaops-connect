<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed } from 'vue'
import {
  IconApps,
  IconBook,
  IconCode,
  IconExperiment,
  IconExclamationCircle,
  IconThunderbolt,
} from '@arco-design/web-vue/es/icon'
import { Alert, Avatar, Button, Card, Statistic, Steps, Step } from '@arco-design/web-vue'
import { usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import type { Overview } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const props = defineProps<{ heading: PageHeading }>()
const emit = defineEmits<{ navigate: [name: string] }>()
const {
  data: overview,
  busy,
  error,
  refresh,
  status,
} = usePageData(() => portal.get<Overview>('overview'), undefined)
providePageVisibility(status, refresh)
const metrics = computed(() => [
  { icon: IconApps, title: t('portal.myApplications'), count: overview.value?.applications },
  { icon: IconCode, title: t('overview.availableApis'), count: overview.value?.apis },
  { icon: IconThunderbolt, title: t('overviewPortal.requests24'), count: overview.value?.calls },
  {
    icon: IconExclamationCircle,
    title: t('overviewPortal.nonSuccess24'),
    count: overview.value?.errors,
  },
])
const shortcuts = [
  { page: 'applications', label: 'portal.myApplications', icon: IconApps },
  { page: 'catalog', label: 'portal.apiDocumentation', icon: IconBook },
  { page: 'debug', label: 'portal.apiDebugger', icon: IconExperiment },
] as const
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
    <Alert
      v-if="overview && overview.errors > 0"
      type="warning"
      class="overview-alert"
    >
      {{ t('overviewConsole.failuresNotice', { count: overview.errors }) }}
      <Button
        type="text"
        @click="emit('navigate', 'logs')"
        >{{ t('overviewConsole.viewLogs') }}</Button
      >
    </Alert>
    <section
      v-if="overview && !overview.applications"
      class="getting-started"
    >
      <div class="getting-started-copy">
        <h2>{{ t('portal.onboardingTitle') }}</h2>
        <p>{{ t('portal.onboardingDescription') }}</p>
        <div class="quick-actions">
          <Button
            type="primary"
            @click="emit('navigate', 'create-application')"
            >{{ t('applications.createApplication') }}</Button
          >
          <Button @click="emit('navigate', 'catalog')">{{ t('overview.browseApis') }}</Button>
        </div>
      </div>
      <Steps
        direction="vertical"
        :current="1"
      >
        <Step
          :title="t('overview.browseApis')"
          :description="t('overview.reviewTheAvailableApiDocumentation')"
        />
        <Step
          :title="t('applications.createApplication')"
          :description="t('overview.chooseApiScopeAndCreateCredentials')"
        />
        <Step
          :title="t('overview.sendARequest')"
          :description="t('overview.useAShortLivedTokenToCallThe')"
        />
      </Steps>
    </section>
    <Card
      v-if="overview"
      :bordered="false"
      class="overview-metrics"
    >
      <div class="workplace-stats">
        <div
          v-for="metric in metrics"
          :key="metric.title"
          class="workplace-stat"
        >
          <Avatar :size="48"><component :is="metric.icon" /></Avatar>
          <Statistic
            :title="metric.title"
            :value="metric.count ?? 0"
            show-group-separator
          />
        </div>
      </div>
    </Card>
    <Card
      v-if="overview && overview.applications"
      :title="t('overview.quickAccess')"
      :bordered="false"
    >
      <div class="workplace-shortcuts">
        <Button
          v-for="shortcut in shortcuts"
          :key="shortcut.page"
          type="text"
          @click="emit('navigate', shortcut.page)"
        >
          <component
            :is="shortcut.icon"
            aria-hidden="true"
          />
          <span>{{ t(shortcut.label) }}</span>
        </Button>
      </div>
    </Card>
  </PageView>
</template>
<style scoped>
.overview-alert {
  margin-bottom: 20px;
}
.overview-metrics {
  margin-bottom: 16px;
}
.quick-actions {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
}
.getting-started {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 260px), 1fr));
  gap: 24px;
  padding: 20px;
  margin-bottom: 16px;
  border-radius: 4px;
  background: var(--color-bg-2);
}
.getting-started-copy h2 {
  margin: 8px 0;
  font-size: 23px;
  line-height: 1.3;
}
.getting-started-copy > p {
  max-width: 48ch;
  margin: 0 0 24px;
  color: var(--color-text-2);
  line-height: 1.7;
}
</style>
