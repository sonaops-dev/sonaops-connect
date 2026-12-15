<script setup lang="ts">
import { computed } from 'vue'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { Activity, ArrowRight, BookOpen, Boxes, Cable, KeyRound, ShieldCheck } from '@lucide/vue'
import type { Overview } from '../../../shared/src/api'
import { portal } from '../portalAPI'
const emit = defineEmits<{ navigate: [name: string] }>()
const setPage = (name: string) => emit('navigate', name)
const {
  data: overview,
  busy,
  error,
  refresh,
} = usePageData(() => portal.get<Overview>('overview'), undefined)
const metrics = computed(() => [
  { title: 'My Applications', count: overview.value?.applications, icon: Boxes },
  { title: 'Published APIs', count: overview.value?.apis, icon: BookOpen },
  { title: 'Pending requests', count: overview.value?.pending, icon: ShieldCheck },
  { title: 'Requests', count: overview.value?.calls, icon: Activity },
])
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <div class="dashboard-banner">
      <div>
        <h2>Connect your first application</h2>
        <p>Create an application, request access, then call the API with a short-lived token.</p>
      </div>
      <a href="#applications" @click.prevent="setPage('applications')"
        >Open My Applications <ArrowRight :size="16"
      /></a>
    </div>
    <div class="metrics">
      <div v-for="metric in metrics" :key="metric.title" class="metric">
        <div>{{ metric.title }} <component :is="metric.icon" :size="17" /></div>
        <strong>{{ metric.count ?? '—' }}</strong>
      </div>
    </div>
    <section class="panel">
      <div class="panel-title"><h2>Getting started</h2></div>
      <div class="steps">
        <div class="step">
          <KeyRound :size="18" /><a href="#applications" @click.prevent="setPage('applications')">Create application</a>
          <p>Generate your first credentials and store the AppSecret securely.</p>
        </div>
        <div class="step">
          <ShieldCheck :size="18" /><a href="#catalog" @click.prevent="setPage('catalog')">Request API access</a>
          <p>Choose an API from the documentation and submit an access request.</p>
        </div>
        <div class="step">
          <Cable :size="18" /><a href="#debug" @click.prevent="setPage('debug')">Debug a request</a>
          <p>Get a short-lived token and call the gateway.</p>
        </div>
      </div>
    </section>
  </PageView>
</template>
