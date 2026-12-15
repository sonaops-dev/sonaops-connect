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
  { title: '我的应用', count: overview.value?.applications, icon: Boxes },
  { title: '已发布 API', count: overview.value?.apis, icon: BookOpen },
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
        <h2>接入你的第一个应用</h2>
        <p>创建应用、申请授权，再使用短期令牌发起调用。</p>
      </div>
      <a href="#applications" @click.prevent="setPage('applications')"
        >打开我的应用 <ArrowRight :size="16"
      /></a>
    </div>
    <div class="metrics">
      <div v-for="metric in metrics" :key="metric.title" class="metric">
        <div>{{ metric.title }} <component :is="metric.icon" :size="17" /></div>
        <strong>{{ metric.count ?? '—' }}</strong>
      </div>
    </div>
    <section class="panel">
      <div class="panel-title"><h2>开始接入</h2></div>
      <div class="steps">
        <div class="step">
          <KeyRound :size="18" /><a href="#applications" @click.prevent="setPage('applications')">创建应用</a>
          <p>生成第一套应用凭证并安全保管 AppSecret。</p>
        </div>
        <div class="step">
          <ShieldCheck :size="18" /><a href="#catalog" @click.prevent="setPage('catalog')">申请 API 权限</a>
          <p>从 API 文档中选择所需接口并提交申请。</p>
        </div>
        <div class="step">
          <Cable :size="18" /><a href="#debug" @click.prevent="setPage('debug')">调试请求</a>
          <p>换取短期令牌后直接调用真实网关。</p>
        </div>
      </div>
    </section>
  </PageView>
</template>
