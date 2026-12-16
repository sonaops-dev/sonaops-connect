<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed } from 'vue'
import { Button, Card, Col, Row, Statistic, Step, Steps } from '@arco-design/web-vue'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import type { Overview } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const props = defineProps<{ heading: PageHeading }>()
const emit = defineEmits<{ navigate: [name: string] }>()
const { data: overview, busy, error, refresh } = usePageData(() => portal.get<Overview>('overview'), undefined)
const metrics = computed(() => [
  { title: t('portal.myApplications'), count: overview.value?.applications },
  { title: t('overview.availableApis'), count: overview.value?.apis },
  { title: t('overview.requests'), count: overview.value?.calls },
  { title: t('overview.requestErrors'), count: overview.value?.errors },
])
</script>
<template>
  <PageView :title="props.heading.title" :description="props.heading.description" :busy="busy" :error="error" :reload="refresh">
    <Row :gutter="16" class="overview-metrics">
      <Col v-for="metric in metrics" :key="metric.title" :xs="12" :lg="6"><Card :bordered="false"><Statistic :title="metric.title" :value="metric.count ?? 0" /></Card></Col>
    </Row>
    <Card v-if="overview && !overview.applications" :title="t('portal.gettingStarted')" :bordered="false">
      <Steps :current="1" class="overview-steps">
        <Step :title="t('applications.createApplication')" :description="t('overview.chooseApiScopeAndCreateCredentials')" />
        <Step :title="t('overview.browseApis')" :description="t('overview.reviewTheAvailableApiDocumentation')" />
        <Step :title="t('overview.sendARequest')" :description="t('overview.useAShortLivedTokenToCallThe')" />
      </Steps>
      <Button type="primary" @click="emit('navigate', 'applications')">{{ t('applications.createApplication') }}</Button>
      <Button @click="emit('navigate', 'catalog')">{{ t('overview.browseApis') }}</Button>
    </Card>
    <Card v-else :title="t('overview.quickAccess')" :bordered="false">
      <div class="quick-actions"><Button @click="emit('navigate', 'applications')">{{ t('portal.myApplications') }}</Button><Button @click="emit('navigate', 'catalog')">{{ t('portal.apiDocumentation') }}</Button><Button @click="emit('navigate', 'debug')">{{ t('portal.apiDebugger') }}</Button></div>
    </Card>
  </PageView>
</template>
<style scoped>
.overview-metrics { row-gap: 16px; margin-bottom: 16px; }
.overview-steps { margin-bottom: 24px; }
.quick-actions { display: flex; gap: 12px; flex-wrap: wrap; }
</style>
