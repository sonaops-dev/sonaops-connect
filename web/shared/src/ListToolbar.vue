<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { t } from './locale'

const props = defineProps<{
  as?: 'form'
  reload?: () => unknown
  loading?: boolean
  disabled?: boolean
}>()
</script>

<template>
  <component
    :is="as || 'div'"
    class="toolbar list-toolbar"
  >
    <div
      v-if="$slots.default"
      class="list-toolbar__filters"
    >
      <slot />
    </div>
    <div
      v-if="$slots.commands || reload"
      class="list-toolbar__commands"
    >
      <slot name="commands" />
      <Button
        v-if="reload"
        shape="square"
        :aria-label="t(loading ? 'pageView.refreshing' : 'pageView.refresh')"
        :loading="loading"
        :disabled="disabled || loading"
        @click="props.reload?.()"
      >
        <template #icon><IconRefresh /></template>
      </Button>
    </div>
  </component>
</template>
