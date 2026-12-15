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
  { title: '已发布 API', count: overview.value?.apis, icon: BookOpen },
  { title: '开发者应用', count: overview.value?.applications, icon: Boxes },
  { title: '待审批申请', count: overview.value?.pending, icon: ShieldCheck },
  { title: '调用记录', count: overview.value?.calls, icon: Activity },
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
            overview?.active_version ? '当前发布版本 #' + overview.active_version : '配置开放平台的第一个 API'
          }}
        </h2>
        <p>注册上游，配置 API，发布后为开发者应用授权。</p>
      </div>
      <a href="#apis" @click.prevent="setPage('apis')">进入 API 管理 <ArrowRight :size="16" /></a>
    </div>
    <div class="metrics">
      <div v-for="metric in metrics" :key="metric.title" class="metric">
        <div>{{ metric.title }} <component :is="metric.icon" :size="17" /></div>
        <strong>{{ metric.count ?? '—' }}</strong>
      </div>
    </div>
    <section class="panel">
      <div class="panel-title">
        <h2>接入步骤</h2>
        <p>调用错误 {{ overview?.errors ?? '—' }} · 开发者 {{ overview?.developers ?? '—' }}</p>
      </div>
      <div class="steps">
        <div class="step">
          <Cable :size="18" /><a href="#upstreams" @click.prevent="setPage('upstreams')">注册上游</a>
          <p>选择部署中已允许的目标。</p>
        </div>
        <div class="step">
          <GitBranch :size="18" /><a href="#versions" @click.prevent="setPage('versions')">发布版本</a>
          <p>将 API 草稿变为网关可加载的版本。</p>
        </div>
        <div class="step">
          <ShieldCheck :size="18" /><a href="#permissions" @click.prevent="setPage('permissions')"
            >管理应用权限</a
          >
          <p>审批申请或为指定应用授权。</p>
        </div>
      </div>
    </section>
  </PageView>
</template>
