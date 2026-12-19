<script setup lang="ts">
import { businessColumns } from './typography'
import { computed, ref, useId, useTemplateRef, watch } from 'vue'
import { Button, Checkbox, Input, Select, Table, Tooltip } from '@arco-design/web-vue'
import { IconSearch } from '@arco-design/web-vue/es/icon'
import { t } from './locale'
import CopyButton from './CopyButton.vue'
import HttpMethod from './HttpMethod.vue'
import TablePagination from './TablePagination.vue'
import type { APIIdentity } from './api'

const props = defineProps<{
  apis: APIIdentity[]
  legend: string
  empty: string
  disabled?: boolean
}>()
const selection = defineModel<string[]>({ required: true })
const heading = useId()
const tableStart = useTemplateRef('tableStart')
const selectedOnly = ref(false)
const filter = ref('')
const group = ref('')
const upstream = ref('')
const page = ref(1)
const pageSize = ref(10)
const selected = computed(() => new Set(selection.value))
const filtered = computed(
  () => !!(filter.value.trim() || group.value || upstream.value || selectedOnly.value),
)

function optionsFor(field: 'group' | 'upstream') {
  const names = new Map<string, string>()
  for (const api of props.apis) {
    const id = api[field === 'group' ? 'group_id' : 'upstream_id']
    const label = api[field]
    if (id && label) names.set(id, label)
  }
  return [...names].map(([value, label]) => ({ value, label }))
}
const groups = computed(() => optionsFor('group'))
const upstreams = computed(() => optionsFor('upstream'))
const available = computed(() =>
  props.apis.filter((api): api is APIIdentity & { id: string } => Boolean(api.id)),
)
const listed = computed(() => new Set(available.value.map((api) => api.id)))
const rows = computed(() => {
  const query = filter.value.toLowerCase().trim()
  const matches = available.value.filter(
    (api) =>
      (!selectedOnly.value || selected.value.has(api.id)) &&
      (!group.value || api.group_id === group.value) &&
      (!upstream.value || api.upstream_id === upstream.value) &&
      [api.name, api.method, api.path, api.group, api.upstream, api.id].some((value) =>
        value?.toLowerCase().includes(query),
      ),
  )
  // Never drop existing grants just because the catalog no longer lists the API.
  const unavailable = selection.value
    .filter((id) => !listed.value.has(id) && !group.value && !upstream.value)
    .map((id) => ({ id, name: t('apiSelection.unavailableApi'), method: '', path: '' }))
    .filter((api) => (api.name + ' ' + api.id).toLowerCase().includes(query))
  return [...matches, ...unavailable]
})
const pageRows = computed(() =>
  rows.value.slice((page.value - 1) * pageSize.value, page.value * pageSize.value),
)
const pageCount = computed(() => pageRows.value.filter((row) => selected.value.has(row.id)).length)
const allOnPage = computed(() => pageCount.value > 0 && pageCount.value === pageRows.value.length)
const pageAction = computed(() => t(allOnPage.value ? 'selection.removePage' : 'selection.addPage'))
watch([filter, group, upstream, selectedOnly], () => {
  page.value = 1
})
watch(
  () => rows.value.length,
  (length) => {
    page.value = Math.min(page.value, Math.max(1, Math.ceil(length / pageSize.value)))
  },
)
function changePage(next: number) {
  page.value = next
  tableStart.value?.scrollIntoView({ block: 'start' })
}
function select(ids: string[], include: boolean) {
  if (props.disabled) return
  const next = new Set(selection.value)
  for (const id of ids) {
    if (include) next.add(id)
    else next.delete(id)
  }
  selection.value = [...next]
}
function reset() {
  filter.value = group.value = upstream.value = ''
  selectedOnly.value = false
}
</script>

<template>
  <section
    class="api-selection"
    :aria-labelledby="heading"
  >
    <div class="selection-heading">
      <h3 :id="heading">{{ legend }}</h3>
      <span
        role="status"
        class="muted"
        >{{ t('selection.count') }} {{ selection.length }}</span
      >
      <Checkbox
        v-if="available.length || selection.length || selectedOnly"
        v-model="selectedOnly"
        :disabled="disabled"
        >{{ t('apiSelection.selectedOnly') }}</Checkbox
      >
    </div>
    <div
      v-if="available.length || filtered"
      class="selection-filters"
    >
      <Input
        v-model="filter"
        :disabled="disabled"
        :input-attrs="{ 'aria-label': t('apiSelection.filterApis') }"
        :placeholder="t('apiSelection.searchByApiNameOrPath')"
        allow-clear
      >
        <template #prefix><IconSearch /></template>
      </Input>
      <Select
        v-if="groups.length > 1 || group"
        allow-search
        v-model="group"
        :disabled="disabled"
        allow-clear
        :placeholder="t('selection.group')"
        :options="groups"
        :aria-label="t('selection.group')"
      />
      <Select
        v-if="upstreams.length > 1 || upstream"
        allow-search
        v-model="upstream"
        :disabled="disabled"
        allow-clear
        :placeholder="t('selection.upstream')"
        :options="upstreams"
        :aria-label="t('selection.upstream')"
      />
    </div>
    <div
      v-if="rows.length"
      ref="tableStart"
    >
      <Table
        :bordered="false"
        :pagination="false"
        row-key="id"
        :data="pageRows"
        size="small"
        :columns="
          businessColumns([
            { titleSlotName: 'selectPage', slotName: 'selectRow', width: 64, align: 'center' },
            { title: t('common.api'), slotName: 'api' },
          ])
        "
      >
        <template #selectPage>
          <Tooltip :content="pageAction">
            <Checkbox
              class="select-box"
              :model-value="allOnPage"
              :indeterminate="pageCount > 0 && !allOnPage"
              :disabled="disabled"
              @change="
                select(
                  pageRows.map((row) => row.id),
                  $event === true,
                )
              "
            >
              <span class="visually-hidden">{{ pageAction }}</span>
            </Checkbox>
          </Tooltip>
        </template>
        <template #selectRow="{ record }">
          <Checkbox
            class="select-box"
            :model-value="selected.has(record.id)"
            :disabled="disabled"
            @change="select([record.id], $event === true)"
          >
            <span class="visually-hidden"
              >{{ record.name }} {{ record.method }} {{ record.path }} ({{ record.id }})</span
            >
          </Checkbox>
        </template>
        <template #api="{ record }">
          <div class="endpoint">
            <span>{{ record.name }}</span>
            <span
              v-if="record.method"
              class="endpoint-route"
              ><HttpMethod :method="record.method" /><code>{{ record.path }}</code></span
            >
            <CopyButton
              v-else
              :name="t('apiSelection.apiId')"
              :value="record.id"
            />
          </div>
        </template>
      </Table>
      <TablePagination
        v-if="rows.length > 10 || pageSize !== 10"
        :page="page"
        @update:page="changePage"
        v-model:page-size="pageSize"
        :total="rows.length"
      />
    </div>
    <div
      v-else
      class="action-row muted"
    >
      <span>{{ filtered ? t('apiSelection.noMatchingApis') : empty }}</span>
      <Button
        v-if="filtered"
        type="text"
        :disabled="disabled"
        @click="reset"
        >{{ t('apiUx.clearFilters') }}</Button
      >
    </div>
  </section>
</template>

<style scoped>
.api-selection {
  container: selection / inline-size;
  min-width: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
}
.selection-heading,
.selection-filters {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 12px;
}
.selection-heading h3 {
  margin-inline-end: auto;
}
.selection-filters > * {
  flex: 1 1 140px;
  min-width: 0;
}
.selection-filters > :first-child {
  flex: 2 1 240px;
}
.select-box {
  min-width: 32px;
  min-height: 32px;
  justify-content: center;
}
.select-box:has(:focus-visible) {
  outline: 2px solid rgb(var(--primary-6));
}
.endpoint {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.55fr);
  gap: 4px 16px;
  align-items: center;
  overflow-wrap: anywhere;
  line-height: 22px;
}
.endpoint-route {
  display: flex;
  gap: 8px;
  align-items: baseline;
  min-width: 0;
  color: var(--color-text-2);
}
.endpoint-route code {
  font-size: 13px;
}
@container selection (max-width:560px) {
  .selection-filters > :first-child {
    flex-basis: 100%;
  }
  .endpoint {
    grid-template-columns: minmax(0, 1fr);
  }
}
@media (pointer: coarse) {
  .select-box {
    min-height: 44px;
  }
}
</style>
