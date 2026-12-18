<script setup lang="ts">
import { uiMessage } from './api'
import { t } from './locale'
import { Alert, Button } from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, ref, watch } from 'vue'
import PageSkeleton from './PageSkeleton.vue'
import type { LoadStatus } from './pageData'
const props = withDefaults(
  defineProps<{
    compactHeading?: boolean
    layout?: 'list' | 'editor'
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
</script>

<template>
  <div
    class="page-view"
    :class="layout && `page-view--${layout}`"
  >
    <h1
      v-if="layout === 'list' && !reload && !$slots.actions"
      class="visually-hidden"
    >
      {{ title }}
    </h1>
    <header
      v-else
      :class="compactHeading ? 'visually-hidden' : 'page-heading'"
    >
      <div class="page-title">
        <div class="action-row">
          <slot
            v-if="mayShow"
            name="before-title"
          />
          <h1>{{ title }}</h1>
          <slot
            v-if="mayShow"
            name="after-title"
          />
        </div>
        <Teleport
          to="#workspace-heading-actions"
          :disabled="!compactHeading"
          ><div
            v-if="reload || ($slots.actions && !loadError)"
            class="action-row"
          >
            <Button
              v-if="reload"
              shape="square"
              :aria-label="t(reloadBusy ? 'pageView.refreshing' : 'pageView.refresh')"
              :loading="reloadBusy"
              :disabled="reloadBusy"
              @click="props.reload?.()"
            >
              <template #icon><IconRefresh /></template>
            </Button>
            <slot
              v-if="mayShow && hadSnapshot"
              name="actions"
            /></div
        ></Teleport>
      </div>
    </header>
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
