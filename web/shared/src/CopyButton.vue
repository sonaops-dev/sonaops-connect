<script setup lang="ts">
import { Button, Input, Message, Tooltip } from '@arco-design/web-vue'
import { IconCopy } from '@arco-design/web-vue/es/icon'
import { ref, watch } from 'vue'
import { t } from './locale'

const props = defineProps<{ value: string; name: string; masked?: boolean; iconOnly?: boolean }>()
const state = ref<'idle' | 'copied' | 'failed'>('idle')
const copying = ref(false)
watch(
  () => props.value,
  () => {
    state.value = 'idle'
  },
)
async function copy() {
  if (copying.value) return
  copying.value = true
  state.value = 'idle'
  const value = props.value
  try {
    if (!navigator.clipboard?.writeText) throw new Error('Clipboard unavailable')
    await navigator.clipboard.writeText(value)
    if (props.value === value) {
      state.value = 'copied'
      if (props.iconOnly) Message.success(t('copyValue.copied'))
    }
  } catch {
    if (props.value === value) {
      state.value = 'failed'
      if (props.iconOnly) Message.error(t('copyValue.failed'))
    }
  } finally {
    copying.value = false
  }
}
</script>

<template>
  <Tooltip
    v-if="iconOnly"
    :content="t('copyValue.named', { name })"
  >
    <Button
      type="text"
      size="mini"
      shape="square"
      :loading="copying"
      :aria-label="t('copyValue.named', { name })"
      @click="copy"
    >
      <template #icon><IconCopy /></template>
    </Button>
  </Tooltip>
  <span
    v-else
    class="copy-control"
  >
    <Button
      type="text"
      size="small"
      :loading="copying"
      :aria-label="t('copyValue.named', { name })"
      @click="copy"
    >
      <template #icon><IconCopy /></template>{{ t('copyValue.copy') }}
    </Button>
    <span
      v-if="state !== 'idle'"
      class="copy-feedback"
      :class="{ 'copy-failed': state === 'failed' }"
      role="status"
    >
      {{
        t(
          state === 'copied'
            ? 'copyValue.copied'
            : masked
              ? 'copyValue.failedMasked'
              : 'copyValue.failed',
        )
      }}
    </span>
    <label
      v-if="state === 'failed'"
      class="manual-copy"
    >
      {{ t('copyValue.manual', { name }) }}
      <Input
        :type="masked ? 'password' : 'text'"
        :model-value="value"
        readonly
        :input-attrs="{ spellcheck: false, autocomplete: 'off' }"
        @focus="($event.target as HTMLInputElement).select()"
      />
    </label>
  </span>
</template>

<style scoped>
.copy-control {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.copy-feedback {
  font-size: 13px;
  color: var(--color-text-2);
}
.copy-failed {
  color: var(--error-text);
}
.manual-copy {
  display: grid;
  gap: 4px;
  max-width: 100%;
  font-size: 13px;
}
</style>
