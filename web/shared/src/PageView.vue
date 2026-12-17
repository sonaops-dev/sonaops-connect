<script setup lang="ts">
import { uiMessage } from './api'
import { t } from './locale'
import { Alert, Button, Card } from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, ref, watch } from 'vue'
import PageSkeleton from './PageSkeleton.vue'
import { beginWorkspaceLoad } from './workspaceLoading'
import type { LoadStatus } from './pageData'
const props = withDefaults(
  defineProps<{
    title: string
    description: string
    loadError?: string
    error?: string
    reload?: () => unknown
    reloadBusy?: boolean
    loadStatus?: LoadStatus
  }>(),
  { loadStatus: 'ready' },
)
const hadSnapshot = ref(false)
watch(
  () => props.loadStatus,
  (status) => {
    if (status === 'ready' || status === 'refreshing' || status === 'stale')
      hadSnapshot.value = true
  },
  { immediate: true, flush: 'sync' },
)
const mayShow = computed(
  () =>
    props.loadStatus === 'ready' ||
    props.loadStatus === 'refreshing' ||
    props.loadStatus === 'stale',
)
async function refresh() {
  const finish = beginWorkspaceLoad()
  try {
    await props.reload?.()
  } finally {
    finish()
  }
}
</script>

<template>
  <Card
    :bordered="false"
    class="page-heading"
  >
    <div class="page-title">
      <div>
        <h1>{{ title }}</h1>
        <p>{{ description }}</p>
      </div>
      <div
        v-if="reload || ($slots.actions && !loadError)"
        class="action-row"
      >
        <Button
          v-if="reload"
          shape="square"
          :aria-label="t(reloadBusy ? 'pageView.refreshing' : 'pageView.refresh')"
          :loading="reloadBusy"
          :disabled="reloadBusy"
          @click="refresh"
        >
          <template #icon><IconRefresh /></template>
        </Button>
        <slot
          v-if="mayShow && hadSnapshot"
          name="actions"
        />
      </div>
    </div>
  </Card>
  <Alert
    v-if="loadError || error || loadStatus === 'forbidden'"
    type="error"
    class="page-alert"
    role="alert"
  >
    <span v-if="loadStatus === 'stale'">{{ t('pageView.stale') }} </span>
    <span v-if="loadStatus === 'forbidden'">{{ t('pageView.forbidden') }} </span>
    <span>{{ uiMessage(loadError || error || '') }}</span>
    <a
      v-if="loadError === 'common.sessionExpired' || error === 'common.sessionExpired'"
      href="/auth/login"
      >{{ t('pageView.signIn') }}</a
    >
  </Alert>
  <PageSkeleton v-if="loadStatus === 'initial-loading'" />
  <div
    v-if="hadSnapshot"
    v-show="mayShow"
    :aria-busy="loadStatus === 'refreshing'"
  >
    <slot />
  </div>
  <slot name="dialogs" />
</template>
