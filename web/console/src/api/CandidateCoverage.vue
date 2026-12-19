<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { Alert, Button, Table } from '@arco-design/web-vue'
import { t, type MessageKey } from '../../../shared/src/locale'
import { businessColumns } from '../../../shared/src/typography'
import { message, uiMessage } from '../../../shared/src/api'
import { admin } from '../consoleAPI'
const props = defineProps<{ plan: string; api: string; busy: boolean }>()
type Cell = { scenario: string; status: string; cases: string[] }
const cells = ref<Cell[]>()
const error = ref('')
const loading = ref(false)
let seq = 0
watch(
  () => props.busy,
  () => {
    seq++
    cells.value = undefined
    error.value = ''
    loading.value = false
  },
)
async function load() {
  const id = ++seq
  loading.value = true
  error.value = ''
  try {
    const rows = await admin.list<Cell>('change-sets/' + props.plan + '/coverage/' + props.api)
    if (seq === id) cells.value = rows
  } catch (ex) {
    if (seq === id) {
      cells.value = undefined
      error.value = uiMessage(message(ex))
    }
  } finally {
    if (seq === id) loading.value = false
  }
}
function label(value: string) {
  const [kind, ...rest] = value.split('/')
  return [t(('coverage.' + kind) as MessageKey), ...rest].join(' · ')
}
const columns = computed(() =>
  businessColumns([
    { title: t('coverage.scenario'), dataIndex: 'scenario' },
    { title: t('coverage.state'), dataIndex: 'status', width: 135 },
    { title: t('coverage.cases'), dataIndex: 'keys' },
  ]),
)
const rows = computed(() =>
  cells.value?.map((c) => ({
    scenario: label(c.scenario),
    status: label(c.status),
    keys: c.cases.join(', ') || '-',
  })),
)
</script>
<template>
  <div>
    <Button
      :disabled="busy"
      :loading="loading"
      @click="load"
      >{{ t(cells ? 'coverage.refresh' : 'coverage.title') }}</Button
    >
    <Alert
      v-if="error"
      type="error"
      >{{ error }}</Alert
    >
    <template v-if="cells">
      <p>{{ t('coverage.hint') }}</p>
      <Table
        :columns="columns"
        :data="rows"
        row-key="scenario"
        :pagination="false"
        :scroll="{ x: 520 }"
        size="small"
      />
    </template>
  </div>
</template>
