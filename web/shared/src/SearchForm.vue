<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { Button, Popover } from '@arco-design/web-vue'
import { IconFilter } from '@arco-design/web-vue/es/icon'
import { t } from './locale'

defineProps<{ loading?: boolean }>()
const emit = defineEmits<{ search: [] }>()
const bar = useTemplateRef<HTMLFormElement>('bar')
const trigger = useTemplateRef<InstanceType<typeof Button>>('trigger')
const roomForSecondary = ref(false)
const popup = ref(false)
let observer: ResizeObserver | undefined
onMounted(() => {
  observer = new ResizeObserver(([entry]) => {
    if (entry) roomForSecondary.value = entry.contentRect.width >= 580
  })
  if (bar.value) observer.observe(bar.value)
})
onBeforeUnmount(() => observer?.disconnect())

function apply() {
  if (popup.value) {
    popup.value = false
    void nextTick(() => trigger.value?.$el?.focus())
  }
  emit('search')
}
</script>

<template>
  <form
    ref="bar"
    autocomplete="off"
    @submit.prevent="apply"
  >
    <slot />
    <slot
      v-if="roomForSecondary"
      name="secondary"
    />
    <Button
      html-type="submit"
      type="primary"
      :loading="loading"
      >{{ t('common.search') }}</Button
    >
    <slot name="actions" />
    <Popover
      v-if="$slots.advanced || ($slots.secondary && !roomForSecondary)"
      v-model:popup-visible="popup"
      trigger="click"
      position="bl"
    >
      <Button
        ref="trigger"
        :aria-expanded="popup"
      >
        <template #icon><IconFilter /></template>{{ t('search.advanced') }}
      </Button>
      <template #content>
        <form
          class="search-popup"
          autocomplete="off"
          @submit.stop.prevent="apply"
        >
          <slot
            v-if="!roomForSecondary"
            name="secondary"
          />
          <slot name="advanced" />
          <Button
            html-type="submit"
            type="primary"
            :loading="loading"
            >{{ t('common.search') }}</Button
          >
        </form>
      </template>
    </Popover>
    <div
      v-if="$slots.tools"
      class="search-tools"
    >
      <slot name="tools" />
    </div>
  </form>
</template>

<style scoped>
.search-tools {
  margin-inline-start: auto;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.search-popup {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 12px;
  width: min(440px, calc(100vw - 40px));
}
</style>
