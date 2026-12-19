<script setup lang="ts">
import PageHeader from './PageHeader.vue'
import { computed, ref, watch } from 'vue'
import {
  Alert,
  Button,
  RadioGroup,
  Radio,
  Switch,
  Skeleton,
  SkeletonLine,
} from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { locale, t } from './locale'
import { uiMessage } from './api'
import type { Period } from './overview'
import type { LoadStatus } from './pageData'
const props = defineProps<{
  title: string
  range: Period
  busy: boolean
  status: LoadStatus
  error: string
  updated?: string
  showRange?: boolean
}>()
const emit = defineEmits<{ range: [range: Period]; refresh: []; auto: [] }>()
const auto = ref(false)
const show = computed(() => ['ready', 'refreshing', 'stale'].includes(props.status))
watch(auto, (enabled, _, cleanup) => {
  if (!enabled) return
  const timer = window.setInterval(() => {
    if (!document.hidden && !props.busy && !['forbidden', 'unauthenticated'].includes(props.status))
      emit('auto')
  }, 60000)
  cleanup(() => window.clearInterval(timer))
})
</script>
<template>
  <div class="overview-shell">
    <PageHeader :title="title"
      ><template #actions>
        <div class="controls">
          <slot name="filters" />
          <RadioGroup
            v-if="showRange !== false"
            type="button"
            :model-value="range"
            @change="emit('range', $event as Period)"
          >
            <Radio value="1h">{{ t('overview.lastHour') }}</Radio
            ><Radio value="24h">{{ t('overview.lastDay') }}</Radio
            ><Radio value="7d">{{ t('overview.lastWeek') }}</Radio>
          </RadioGroup>
          <div class="controls">
            <small v-if="showRange !== false && updated && show"
              >{{ t('overview.updated') }}
              {{
                new Date(updated).toLocaleTimeString(locale, { hourCycle: 'h23', timeZone: 'UTC' })
              }}
              UTC</small
            >
            <span
              v-if="showRange !== false"
              class="auto"
              ><Switch
                v-model="auto"
                size="small"
                :aria-label="t('overview.refreshEveryMinute')"
              />{{ t('overview.auto1Min') }}</span
            >
            <Button
              :loading="busy"
              :aria-label="t('pageView.refresh')"
              :title="t('pageView.refresh')"
              shape="square"
              @click="emit('refresh')"
              ><template #icon><IconRefresh /></template
            ></Button>
          </div>
        </div> </template
    ></PageHeader>
    <div class="overview-content">
      <Alert
        v-if="error"
        type="error"
        ><span v-if="status === 'stale'">{{ t('pageView.stale') }} </span>{{ uiMessage(error)
        }}<template #action
          ><Button
            @click="emit('refresh')"
            :disabled="busy"
            >{{ t('pageView.retryPage') }}</Button
          ></template
        ></Alert
      >
      <div
        v-if="status === 'initial-loading'"
        class="overview-loading"
        role="status"
        :aria-label="t('common.loading')"
      >
        <div class="loading-metrics">
          <Skeleton
            v-for="n in 4"
            :key="n"
            ><SkeletonLine
              :rows="2"
              :line-spacing="18"
              :line-height="22"
          /></Skeleton>
        </div>
        <Skeleton
          v-for="n in 4"
          :key="n"
          ><SkeletonLine
            :rows="5"
            :line-spacing="18"
            :line-height="22"
        /></Skeleton>
      </div>
      <slot v-else-if="show" />
    </div>
  </div>
</template>
<style scoped>
.overview-content {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--overview-gap);
}
.overview-shell {
  min-width: 0;
  --overview-radius: var(--border-radius-small);
  --overview-gap: 12px;
  --overview-padding: 16px;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 0;
  container: overview / inline-size;
}
.controls,
.auto {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.controls {
  max-width: 100%;
  min-width: 0;
}
.auto,
small {
  color: var(--color-text-2);
  font-size: 12px;
  gap: 6px;
}
.overview-loading {
  display: grid;
  gap: var(--overview-gap);
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  animation: reveal 0.18s 0.18s both;
}
.overview-loading > :not(.loading-metrics),
.loading-metrics > * {
  background: var(--color-bg-2);
  padding: var(--overview-padding);
  border-radius: var(--overview-radius);
}
.loading-metrics {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: var(--overview-gap);
  grid-column: 1/-1;
}
@keyframes reveal {
  from {
    opacity: 0;
  }
}
@container overview (max-width:1439px) {
  .overview-loading {
    grid-template-columns: minmax(0, 5fr) minmax(0, 3fr);
  }
}
@container overview (max-width:999px) {
  .overview-loading {
    grid-template-columns: 1fr;
  }
}
@container overview (max-width:719px) {
  .loading-metrics {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
