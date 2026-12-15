<script setup lang="ts">
import { computed } from 'vue'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { Activity, ArrowRight, BookOpen, Boxes, Cable, GitBranch, ShieldCheck } from '@lucide/vue'
import type { Overview } from '../../../shared/src/api'
import { admin } from '../consoleAPI'

const emit = defineEmits<{ navigate: [name: string] }>()
const setPage = (name: string) => emit('navigate', name)
const { data: overview, busy, error, refresh } = usePageData(() => admin.get<Overview>('overview'), undefined)
const metrics = computed(() => [
  { title: 'Published APIs', count: overview.value?.apis, icon: BookOpen },
  { title: 'Developer applications', count: overview.value?.applications, icon: Boxes },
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
        <h2>
          {{
            overview?.active_version ? 'Active release #' + overview.active_version : 'Configure your first API'
          }}
        </h2>
        <p>Register an upstream, configure an API, and publish it before granting application access.</p>
      </div>
      <a href="#apis" @click.prevent="setPage('apis')">Open APIs <ArrowRight :size="16" /></a>
    </div>
    <div class="metrics">
      <div v-for="metric in metrics" :key="metric.title" class="metric">
        <div>{{ metric.title }} <component :is="metric.icon" :size="17" /></div>
        <strong>{{ metric.count ?? '—' }}</strong>
      </div>
    </div>
    <section class="panel">
      <div class="panel-title">
        <h2>Setup</h2>
        <p>Request errors {{ overview?.errors ?? '—' }} · Developers {{ overview?.developers ?? '—' }}</p>
      </div>
      <div class="steps">
        <div class="step">
          <Cable :size="18" /><a href="#upstreams" @click.prevent="setPage('upstreams')">Register upstream</a>
          <p>Choose an upstream target from the deployment configuration.</p>
        </div>
        <div class="step">
          <GitBranch :size="18" /><a href="#versions" @click.prevent="setPage('versions')">Publish release</a>
          <p>Publish API drafts for the gateway to use.</p>
        </div>
        <div class="step">
          <ShieldCheck :size="18" /><a href="#permissions" @click.prevent="setPage('permissions')"
            >Manage application access</a
          >
          <p>Review requests or grant access to a specific application.</p>
        </div>
      </div>
    </section>
  </PageView>
</template>
