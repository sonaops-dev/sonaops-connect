<script setup lang="ts">
import { ref } from 'vue'
import { Button, Select, Alert } from '@arco-design/web-vue'
import { admin } from '../consoleAPI'
import { timestamp, uiMessage } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
const props = defineProps<{ api: string; caseKey: string; revision: string; blocked: boolean }>()
type History = {
  current: string
  prior: { revision: string; created_at: string }[]
  against?: string
  paths?: string[]
}
const history = ref<History>()
const busy = ref(false)
const error = ref('')
async function compare(against?: string) {
  busy.value = true
  error.value = ''
  try {
    const result = await admin.get<History>(
      'apis/' +
        props.api +
        '/test-cases/' +
        props.caseKey +
        '/history' +
        (against ? '?against=' + encodeURIComponent(against) : ''),
    )
    if (result.current !== props.revision) throw new Error(t('review.reloadCases'))
    history.value = result
  } catch (e) {
    history.value = undefined
    error.value = e instanceof Error ? uiMessage(e.message) : t('review.reloadCases')
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Button
    type="text"
    :disabled="blocked"
    :loading="busy"
    @click="history ? (history = undefined) : compare()"
    >{{ t(history ? 'review.hideHistory' : 'review.compareHistory') }}</Button
  >
  <Alert
    v-if="error"
    type="error"
    >{{ error }}</Alert
  >
  <template v-if="history">
    <Select
      v-if="history.prior.length"
      style="width: min(300px, 65vw)"
      :aria-label="t('review.prior')"
      :placeholder="t('review.prior')"
      :disabled="busy || blocked"
      :model-value="history.against"
      :options="
        history.prior.map((item) => ({
          label: timestamp(item.created_at) + ' · ' + item.revision.slice(7, 19),
          value: item.revision,
        }))
      "
      @change="(value) => compare(String(value))"
    />
    <span v-else>{{ t('review.noPrior') }}</span>
    <span v-if="history.against"
      >{{ t('review.changedPaths') }} {{ history.paths?.join(', ') || '-' }}</span
    >
  </template>
</template>
