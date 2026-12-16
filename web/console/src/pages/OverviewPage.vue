<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed } from 'vue'
import { Button, Card, Col, Row, Statistic, Steps, Step } from '@arco-design/web-vue'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import type { Overview } from '../../../shared/src/api'
import { admin } from '../consoleAPI'

const props = defineProps<{ heading: PageHeading }>()
const emit = defineEmits<{ navigate: [name: string] }>()
const { data: overview, busy, error, refresh } = usePageData(() => admin.get<Overview>('overview'), undefined)
const metrics = computed(() => [
  { title: t('overview.publishedApis'), count: overview.value?.apis },
  { title: t('overview.developerApplications'), count: overview.value?.applications },
  { title: t('common.developers'), count: overview.value?.developers },
  { title: t('overview.requests'), count: overview.value?.calls },
  { title: t('overview.requestErrors'), count: overview.value?.errors },
])
</script>

<template>
  <PageView :title="props.heading.title" :description="props.heading.description" :busy="busy" :error="error" :reload="refresh">
    <Row :gutter="[16, 16]">
      <Col v-for="metric in metrics" :key="metric.title" :xs="12" :md="8" :xl="4">
        <Card><Statistic v-if="metric.count != null" :title="metric.title" :value="metric.count" /><Statistic v-else :title="metric.title"><template #value>—</template></Statistic></Card>
      </Col>
    </Row>
    <Card :title="t('overview.currentRelease')" class="overview-section">
      <p>{{ overview?.active_version ? t('overview.activeReleaseNumber', { id: overview.active_version }) : t('overview.noReleasePublishedYet') }}</p>
      <Button type="primary" @click="emit('navigate', 'versions')">{{ t('overview.manageReleases') }}</Button>
    </Card>
    <Card :title="t('overview.quickActions')" class="overview-section">
      <div class="action-row">
        <Button type="primary" @click="emit('navigate', 'apis')">{{ t('overview.manageApis') }}</Button>
        <Button @click="emit('navigate', 'bundles')">{{ t('overview.importApis') }}</Button>
        <Button @click="emit('navigate', 'upstreams')">{{ t('overview.registerUpstream') }}</Button>
        <Button @click="emit('navigate', 'developers')">{{ t('overview.manageAccess') }}</Button>
      </div>
    </Card>
    <Card v-if="!overview?.active_version" :title="t('overview.getStarted')" class="overview-section">
      <Steps :current="1" size="small">
        <Step :title="t('overview.registerAnUpstream')" :description="t('overview.configureAndTestTheServiceConnection')" />
        <Step :title="t('overview.createAnApi')" :description="t('overview.defineThePublicContractAndMappings')" />
        <Step :title="t('overview.publishAndGrantAccess')" :description="t('overview.releaseTheApiAndGrantDeveloperAccess')" />
      </Steps>
    </Card>
  </PageView>
</template>

<style scoped>
.overview-section { margin-top: 16px; }
.overview-section p { margin-bottom: 12px; }
</style>
