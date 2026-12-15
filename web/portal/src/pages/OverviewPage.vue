<script setup lang="ts">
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
  { title: 'My Applications', count: overview.value?.applications },
  { title: 'Available APIs', count: overview.value?.apis },
  { title: 'Requests', count: overview.value?.calls },
  { title: 'Request errors', count: overview.value?.errors },
])
</script>
<template>
  <PageView :title="props.heading.title" :description="props.heading.description" :busy="busy" :error="error" :reload="refresh">
    <Row :gutter="16" class="overview-metrics">
      <Col v-for="metric in metrics" :key="metric.title" :xs="12" :lg="6"><Card :bordered="false"><Statistic :title="metric.title" :value="metric.count ?? 0" /></Card></Col>
    </Row>
    <Card v-if="overview && !overview.applications" title="Getting started" :bordered="false">
      <Steps :current="1" class="overview-steps">
        <Step title="Create application" description="Choose API scope and create credentials." />
        <Step title="Browse APIs" description="Review the available API documentation." />
        <Step title="Send a request" description="Use a short-lived token to call the gateway." />
      </Steps>
      <Button type="primary" @click="emit('navigate', 'applications')">Create application</Button>
      <Button @click="emit('navigate', 'catalog')">Browse APIs</Button>
    </Card>
    <Card v-else title="Quick access" :bordered="false">
      <div class="quick-actions"><Button @click="emit('navigate', 'applications')">My Applications</Button><Button @click="emit('navigate', 'catalog')">API documentation</Button><Button @click="emit('navigate', 'debug')">API debugger</Button></div>
    </Card>
  </PageView>
</template>
<style scoped>
.overview-metrics { row-gap: 16px; margin-bottom: 16px; }
.overview-steps { margin-bottom: 24px; }
.quick-actions { display: flex; gap: 12px; flex-wrap: wrap; }
</style>
