<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { Alert, Button, InputSearch, Select, Tag } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import { message, timestamp, uiMessage } from '../../shared/src/api'
import WorkspaceDrawer from '../../shared/src/WorkspaceDrawer.vue'
import { admin } from './consoleAPI'
import { useProducts } from './products'

const { productOptions } = useProducts()

const reasons = [
  'unassigned',
  'unobserved',
  'no_success',
  'idle',
  'failing',
  'developer_disabled',
  'application_disabled',
  'api_disabled',
  'deprecated',
  'retired',
  'unpublished',
] as const
type Reason = (typeof reasons)[number]
type Entry = {
  key: string
  api_id: string
  api_name: string
  developer_id: string
  developer: string
  application_id: string
  application: string
  since: string
  last_call: string | null
  last_success: string | null
  recent_calls: number
  reasons: Reason[]
}
type Report = {
  from: string
  to: string
  requested_from: string
  retained_from: string
  rows: Entry[]
  next?: string
}
const filters = computed(() => reasons.map((value) => ({ value, label: t(`inventory.${value}`) })))
const report = ref<Report>()
const visible = ref(false),
  pending = ref(false),
  error = ref('')
const pages = ref<string[]>([''])
const days = ref(30),
  reason = ref<Reason>(),
  search = ref('')
const product = ref('')
const products = computed(() => [{ label: t('products.all'), value: '' }, ...productOptions.value])
let applied = '',
  sequence = 0
function close() {
  sequence++
  visible.value = false
  pending.value = false
  report.value = undefined
}
onBeforeUnmount(close)
function open() {
  void load()
}
async function load(history?: string[]) {
  const token = ++sequence
  visible.value = true
  pending.value = true
  error.value = ''
  report.value = undefined
  if (history) search.value = applied
  else applied = search.value.trim()
  const params = new URLSearchParams({ days: String(days.value) })
  if (product.value) params.set('product_id', product.value)
  if (reason.value) params.set('reason', reason.value)
  if (applied) params.set('search', applied)
  const after = history?.at(-1)
  if (after) params.set('after', after)
  try {
    const next = await admin.get<Report>('grant-inventory?' + params)
    if (token !== sequence) return
    report.value = next
    pages.value = history ?? ['']
  } catch (e) {
    if (token === sequence) error.value = uiMessage(message(e))
  } finally {
    if (token === sequence) pending.value = false
  }
}
</script>
<template>
  <Button @click="open">{{ t('inventory.title') }}</Button>
  <WorkspaceDrawer
    :visible="visible"
    :title="t('inventory.title')"
    width="min(840px,100vw)"
    mask-closable
    @cancel="close"
  >
    <div class="action-row">
      <Select
        v-if="productOptions.length"
        v-model="product"
        :aria-label="t('products.context')"
        :options="products"
        style="width: 180px"
        @change="load()"
      />
      <InputSearch
        v-model="search"
        :aria-label="t('inventory.search')"
        :placeholder="t('inventory.search')"
        :max-length="60"
        style="max-width: 280px"
        allow-clear
        @search="load()"
        @clear="load()"
      />
      <Select
        v-model="reason"
        :aria-label="t('inventory.filter')"
        :placeholder="t('inventory.filter')"
        style="width: 180px"
        allow-clear
        :options="filters"
        @change="load()"
      />
      <Select
        v-model="days"
        :aria-label="t('quality.days')"
        style="width: 108px"
        :options="
          [7, 30, 60, 90].map((value) => ({ value, label: t('inventory.days', { days: value }) }))
        "
        @change="load()"
      />
      <Button
        :loading="pending"
        @click="load()"
        >{{ t('pageView.refresh') }}</Button
      >
    </div>
    <p class="muted">{{ t('inventory.note') }}</p>
    <Alert
      v-if="error"
      type="error"
      >{{ error }}</Alert
    >
    <template v-if="report">
      <p>{{ timestamp(report.from) }} – {{ timestamp(report.to) }}</p>
      <Alert
        v-if="Date.parse(report.requested_from) < Date.parse(report.from)"
        type="warning"
      >
        {{
          t('inventory.partialRetention', {
            requested: timestamp(report.requested_from),
            available: timestamp(report.from),
          })
        }}
      </Alert>
      <p v-if="!report.rows.length">{{ t('deps.empty') }}</p>
      <article
        v-for="row in report.rows"
        :key="row.key"
      >
        <div class="action-row">
          <a
            :href="'#apis?id=' + row.api_id"
            @click="close"
            >{{ row.api_name }}</a
          >
          · <span :title="row.developer_id">{{ row.developer }}</span>
          <template v-if="row.application_id">
            →
            <a
              :href="'#applications?id=' + row.application_id"
              @click="close"
              >{{ row.application }}</a
            >
            <a
              :href="'#logs?api_id=' + row.api_id + '&application_id=' + row.application_id"
              @click="close"
              >{{ t('inventory.logs') }}</a
            >
          </template>
        </div>
        <div
          class="action-row"
          v-if="row.reasons.length"
        >
          <Tag
            v-for="item in row.reasons"
            :key="item"
            >{{ t(`inventory.${item}`) }}</Tag
          >
        </div>
        <div>{{ t('inventory.since', { since: timestamp(row.since) }) }}</div>
        <div v-if="row.application_id">
          {{
            t('inventory.activity', {
              recent: row.recent_calls,
              last: row.last_call ? timestamp(row.last_call) : '—',
              success: row.last_success ? timestamp(row.last_success) : '—',
            })
          }}
        </div>
      </article>
      <div
        class="action-row"
        v-if="report.next || pages.length > 1"
      >
        <Button
          :disabled="pages.length === 1"
          @click="load(pages.slice(0, -1))"
          >{{ t('dataTable.previous') }}</Button
        >
        {{ pages.length }}
        <Button
          :disabled="!report.next"
          @click="report.next && load([...pages, report.next])"
          >{{ t('dataTable.next') }}</Button
        >
      </div>
    </template>
  </WorkspaceDrawer>
</template>
<style scoped>
article {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
  border-top: 1px solid var(--color-border-2);
  padding-block: 16px;
  overflow-wrap: anywhere;
}
</style>
