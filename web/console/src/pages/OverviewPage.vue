<script setup lang="ts">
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
  { title: 'Published APIs', count: overview.value?.apis },
  { title: 'Developer applications', count: overview.value?.applications },
  { title: 'Developers', count: overview.value?.developers },
  { title: 'Requests', count: overview.value?.calls },
  { title: 'Request errors', count: overview.value?.errors },
])
</script>

<template>
  <PageView :title="props.heading.title" :description="props.heading.description" :busy="busy" :error="error" :reload="refresh">
    <Row :gutter="[16, 16]">
      <Col v-for="metric in metrics" :key="metric.title" :xs="12" :md="8" :xl="4">
        <Card><Statistic v-if="metric.count != null" :title="metric.title" :value="metric.count" /><Statistic v-else :title="metric.title"><template #value>—</template></Statistic></Card>
      </Col>
    </Row>
    <Card title="Current release" class="overview-section">
      <p>{{ overview?.active_version ? 'Active release #' + overview.active_version : 'No release published yet' }}</p>
      <Button type="primary" @click="emit('navigate', 'versions')">Manage releases</Button>
    </Card>
    <Card title="Quick actions" class="overview-section">
      <div class="action-row">
        <Button type="primary" @click="emit('navigate', 'apis')">Manage APIs</Button>
        <Button @click="emit('navigate', 'bundles')">Import APIs</Button>
        <Button @click="emit('navigate', 'upstreams')">Register upstream</Button>
        <Button @click="emit('navigate', 'developers')">Manage access</Button>
      </div>
    </Card>
    <Card v-if="!overview?.active_version" title="Get started" class="overview-section">
      <Steps :current="1" size="small">
        <Step title="Register an upstream" description="Configure and test the service connection." />
        <Step title="Create an API" description="Define the public contract and mappings." />
        <Step title="Publish and grant access" description="Release the API and grant developer access." />
      </Steps>
    </Card>
  </PageView>
</template>

<style scoped>
.overview-section { margin-top: 16px; }
.overview-section p { margin-bottom: 12px; }
</style>
