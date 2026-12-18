<script setup lang="ts">
import CodePreview from '../../shared/src/CodePreview.vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import { t } from '../../shared/src/locale'

defineProps<{ value: string }>()
</script>

<template>
  <div class="call-example">
    <p>{{ t('catalog.callExampleHelp') }}</p>
    <CodePreview
      :value="value"
      :title="t('catalog.callExample')"
    />
    <CopyButton
      :value="value"
      :name="t('catalog.callExample')"
    />
  </div>
</template>

<style scoped>
.call-example {
  display: grid;
  gap: 8px;
}
.call-example p {
  overflow-wrap: anywhere;
}
</style>
