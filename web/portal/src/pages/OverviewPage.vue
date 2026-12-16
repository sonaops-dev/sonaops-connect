<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed } from 'vue'
import { Alert, Button, Card, Col, Row, Statistic } from '@arco-design/web-vue'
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
  { title: t('portal.myApplications'), count: overview.value?.applications },
  { title: t('overview.availableApis'), count: overview.value?.apis },
  { title: t('overviewPortal.requests24'), count: overview.value?.calls },
  { title: t('overviewPortal.nonSuccess24'), count: overview.value?.errors },
])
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
        <span class="eyebrow">{{ t('portal.gettingStarted') }}</span>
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
      <ol class="getting-started-steps">
        <li>
          <span>01</span>
          <div>
            <strong>{{ t('overview.browseApis') }}</strong>
            <p>{{ t('overview.reviewTheAvailableApiDocumentation') }}</p>
          </div>
        </li>
        <li>
          <span>02</span>
          <div>
            <strong>{{ t('applications.createApplication') }}</strong>
            <p>{{ t('overview.chooseApiScopeAndCreateCredentials') }}</p>
          </div>
        </li>
        <li>
          <span>03</span>
          <div>
            <strong>{{ t('overview.sendARequest') }}</strong>
            <p>{{ t('overview.useAShortLivedTokenToCallThe') }}</p>
          </div>
        </li>
      </ol>
    </section>
    <Row
      v-if="overview"
      :gutter="16"
      class="overview-metrics"
    >
      <Col
        v-for="metric in metrics"
        :key="metric.title"
        :xs="12"
        :lg="6"
        ><Card :bordered="false"
          ><Statistic
            :title="metric.title"
            :value="metric.count ?? 0" /></Card
      ></Col>
    </Row>
    <Card
      v-if="overview && overview.applications"
      :title="t('overview.quickAccess')"
      :bordered="false"
    >
      <div class="quick-actions">
        <Button @click="emit('navigate', 'applications')">{{ t('portal.myApplications') }}</Button
        ><Button @click="emit('navigate', 'catalog')">{{ t('portal.apiDocumentation') }}</Button
        ><Button @click="emit('navigate', 'debug')">{{ t('portal.apiDebugger') }}</Button>
      </div>
    </Card>
  </PageView>
</template>
<style scoped>
.overview-alert {
  margin-bottom: 20px;
}
.overview-metrics {
  row-gap: 16px;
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
  gap: 36px;
  padding: 32px;
  margin-bottom: 20px;
  border: 1px solid var(--color-border-2);
  border-radius: 12px;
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
.eyebrow {
  color: rgb(var(--primary-6));
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}
.getting-started-steps {
  display: grid;
  gap: 16px;
  padding: 0;
  margin: 0;
  list-style: none;
}
.getting-started-steps li {
  display: flex;
  align-items: flex-start;
  gap: 14px;
}
.getting-started-steps li > span {
  color: rgb(var(--primary-6));
  font-size: 13px;
  font-weight: 600;
}
.getting-started-steps strong {
  font-size: 14px;
}
.getting-started-steps p {
  margin: 4px 0 0;
  color: var(--color-text-2);
  line-height: 1.5;
}
@media (max-width: 700px) {
  .getting-started {
    padding: 24px;
    gap: 24px;
  }
}
</style>
