<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, onUpdated, ref, useSlots, useTemplateRef } from 'vue'
import { Button, Popover } from '@arco-design/web-vue'
import { IconFilter } from '@arco-design/web-vue/es/icon'
import { t } from './locale'
import ListToolbar from './ListToolbar.vue'

defineProps<{ loading?: boolean; reload?: () => unknown; reloadBusy?: boolean }>()
const emit = defineEmits<{ search: [] }>()
const bar = useTemplateRef<InstanceType<typeof ListToolbar>>('bar')
const slots = useSlots()
const trigger = useTemplateRef<InstanceType<typeof Button>>('trigger')
const roomForSecondary = ref(false)
const popup = ref(false)
let observer: ResizeObserver | undefined
function measure() {
  if (!slots.secondary) return
  const form = bar.value?.$el as HTMLFormElement | undefined
  const filters = form?.querySelector('.list-toolbar__filters')
  if (!form || !filters) return
  const secondary = 200
  const occupied = [...filters.children]
    .filter((el) => !el.classList.contains('search-secondary'))
    .reduce((width, el) => width + Math.ceil(el.getBoundingClientRect().width) + 12, 0)
  const commands = form.querySelector('.list-toolbar__commands')
  const commandWidth = commands
    ? [...commands.children].reduce((width, el) => width + el.getBoundingClientRect().width + 8, 4)
    : 0
  roomForSecondary.value = form.clientWidth >= occupied + secondary + commandWidth
}
onMounted(() => {
  if (!slots.secondary) return
  observer = new ResizeObserver(measure)
  if (bar.value) observer.observe(bar.value.$el)
})
onUpdated(measure)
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
  <ListToolbar
    ref="bar"
    as="form"
    autocomplete="off"
    :reload="reload"
    :loading="reloadBusy"
    @submit.prevent="apply"
  >
    <slot />
    <div
      v-if="$slots.secondary && roomForSecondary"
      class="search-secondary"
    >
      <slot name="secondary" />
    </div>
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
    <template
      v-if="$slots.tools"
      #commands
    >
      <slot name="tools" />
    </template>
  </ListToolbar>
</template>

<style scoped>
.search-secondary {
  width: 200px;
}
.search-popup {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 12px;
  width: min(440px, calc(100vw - 40px));
}
</style>
