<script setup lang="ts">
import { uiMessage } from './api'
import { t } from './locale'
import { Alert, Button } from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, ref, watch } from 'vue'
import PageHeader, { type ParentPage } from './PageHeader.vue'
import PageSkeleton from './PageSkeleton.vue'
import type { LoadStatus } from './pageData'
const props = withDefaults(
  defineProps<{
    layout?: 'list' | 'editor'
    title: string
    parent?: ParentPage
    reloadDisabled?: boolean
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
</script>

<template>
  <div
    class="page-view"
    :class="layout && `page-view--${layout}`"
  >
    <PageHeader
      :title="title"
      :parent="parent"
    >
      <template #after-title
        ><slot
          v-if="mayShow"
          name="after-title"
      /></template>
      <template
        #actions
        v-if="reload || (mayShow && $slots.actions)"
      >
        <Button
          v-if="reload"
          shape="square"
          :aria-label="t(reloadBusy ? 'pageView.refreshing' : 'pageView.refresh')"
          :loading="reloadBusy"
          :disabled="reloadBusy || reloadDisabled"
          @click="props.reload?.()"
        >
          <template #icon><IconRefresh /></template>
        </Button>
        <slot
          v-if="mayShow && hadSnapshot"
          name="actions"
        /> </template
    ></PageHeader>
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
    <PageSkeleton
      v-if="loadStatus === 'initial-loading'"
      :layout="layout"
    />
    <div
      class="page-view__body"
      v-if="hadSnapshot"
      v-show="mayShow"
      :aria-busy="loadStatus === 'refreshing'"
    >
      <slot />
    </div>
    <div
      v-if="layout === 'editor' && mayShow && $slots.footer"
      class="page-view__footer"
    >
      <slot name="footer" />
    </div>
    <slot name="dialogs" />
  </div>
</template>
