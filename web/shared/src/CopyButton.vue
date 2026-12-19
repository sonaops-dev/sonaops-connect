<script setup lang="ts">
import { Button, Input, Popover, Tooltip } from '@arco-design/web-vue'
import { IconCheck, IconCopy } from '@arco-design/web-vue/es/icon'
import { onUnmounted, ref, watch } from 'vue'
import { t } from './locale'

const props = defineProps<{ value: string; name: string; masked?: boolean }>()
const state = ref<'idle' | 'copying' | 'copied' | 'failed'>('idle')
let timer: ReturnType<typeof setTimeout> | undefined

function reset() {
  clearTimeout(timer)
  state.value = 'idle'
}
watch(() => props.value, reset)
onUnmounted(reset)

async function copy() {
  if (state.value === 'copying') return
  clearTimeout(timer)
  state.value = 'copying'
  const value = props.value
  try {
    await navigator.clipboard.writeText(value)
    if (props.value !== value || state.value !== 'copying') return
    state.value = 'copied'
    timer = setTimeout(reset, 1500)
  } catch {
    if (props.value === value && state.value === 'copying') state.value = 'failed'
  }
}
</script>

<template>
  <Popover
    trigger="click"
    :popup-visible="state === 'failed'"
    @popup-visible-change="
      (visible) => {
        if (!visible && state === 'failed') reset()
      }
    "
  >
    <Tooltip
      :content="t('copyValue.named', { name })"
      :disabled="state !== 'idle'"
    >
      <Button
        class="copy-button"
        type="text"
        size="small"
        shape="square"
        :loading="state === 'copying'"
        :aria-label="t('copyValue.named', { name })"
        @click="copy"
      >
        <template #icon>
          <IconCheck v-if="state === 'copied'" />
          <IconCopy
            v-else
            class="copy-icon"
          />
        </template>
      </Button>
    </Tooltip>
    <template #content>
      <label class="manual-copy">
        {{ t(masked ? 'copyValue.failedMasked' : 'copyValue.failed') }}
        <Input
          :type="masked ? 'password' : 'text'"
          :model-value="value"
          readonly
          :input-attrs="{
            'aria-label': t('copyValue.manual', { name }),
            spellcheck: false,
            autocomplete: 'off',
          }"
          @focus="($event.target as HTMLInputElement).select()"
        />
      </label>
    </template>
  </Popover>
</template>

<style scoped>
.copy-button {
  flex: none;
  vertical-align: middle;
  font-size: 16px;
}
.copy-button:not(:hover, :focus-visible) .copy-icon {
  color: var(--color-neutral-7);
}
.manual-copy {
  display: grid;
  gap: 8px;
  width: min(300px, 75vw);
}
</style>
