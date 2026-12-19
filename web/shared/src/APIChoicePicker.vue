<script setup lang="ts">
import { computed, ref, watch, useId } from 'vue'
import { Alert, Button, Checkbox, Input, Select } from '@arco-design/web-vue'
import { t } from './locale'
import { message, uiMessage } from './api'
import { usePageData } from './pageData'
import {
  loadAPIChoiceLabels,
  loadAPIChoiceScope,
  type APIChoice,
  type APIChoicePage,
  type LoadAPIChoices,
} from './apiChoices'
import HttpMethod from './HttpMethod.vue'
import EmptyState from './EmptyState.vue'

type Option = { value: string; label: string }
const props = defineProps<{
  load: LoadAPIChoices
  legend: string
  empty: string
  products?: Option[]
  groups?: (Option & { productID: string })[]
  disabled?: boolean
  canBulk?: (kind: 'product' | 'group', id: string) => boolean
  serverBulk?: boolean
}>()
const emit = defineEmits<{
  labels: [rows: APIChoice[]]
  bulk: [kind: 'product' | 'group', id: string, label: string, include: boolean]
}>()
const selection = defineModel<string[]>({ required: true })
const heading = useId()
const draft = ref('')
const search = ref('')
const product = ref('')
const group = ref('')
const cursors = ref<string[]>([])
const selectedOnly = ref(false)
const scopeError = ref('')
const scopeBusy = ref(false)
const seen = ref(new Map<string, APIChoice>())
const selected = computed(() => new Set(selection.value))
const productOptions = computed(
  () =>
    props.products ?? [
      ...new Map(
        [...seen.value.values()].flatMap((row) =>
          row.product_id && row.product
            ? [[row.product_id, { value: row.product_id, label: row.product }]]
            : [],
        ),
      ).values(),
    ],
)
const groupOptions = computed(
  () =>
    props.groups ?? [
      ...new Map(
        [...seen.value.values()].flatMap((row) =>
          row.group_id && row.group && row.product_id
            ? [
                [
                  row.group_id,
                  {
                    value: row.group_id,
                    label: [row.product, row.group].filter(Boolean).join(' · '),
                    productID: row.product_id,
                  },
                ],
              ]
            : [],
        ),
      ).values(),
    ],
)
const groupsInProduct = computed(() =>
  groupOptions.value.filter((item) => !product.value || item.productID === product.value),
)
function remember(rows: APIChoice[]) {
  seen.value = new Map([...seen.value, ...rows.map((row) => [row.id, row] as const)])
  emit('labels', rows)
}
const browsing = usePageData<APIChoicePage>(
  () =>
    props.load({
      search: search.value || undefined,
      cursor: cursors.value.at(-1),
      product_id: product.value || undefined,
      group_id: group.value || undefined,
    }),
  { items: [] },
  { immediate: false },
)
const selectedLabels = usePageData(
  () => loadAPIChoiceLabels(selection.value, props.load),
  new Map<string, APIChoice>(),
  { immediate: false },
)
const busy = computed(
  () => scopeBusy.value || (selectedOnly.value ? selectedLabels.busy.value : browsing.busy.value),
)
const error = computed(
  () =>
    scopeError.value || (selectedOnly.value ? selectedLabels.error.value : browsing.error.value),
)
function refresh() {
  scopeError.value = ''
  return selectedOnly.value ? selectedLabels.refresh() : browsing.refresh()
}
function retry() {
  if (!selectedOnly.value) cursors.value = []
  return refresh()
}
watch([search, product, group], () => {
  cursors.value = []
  if (!selectedOnly.value) void refresh()
})
watch(product, () => {
  if (group.value && !groupsInProduct.value.some(({ value }) => value === group.value))
    group.value = ''
})
watch(selectedOnly, () => void refresh(), { immediate: true })
watch(selection, () => {
  if (selectedOnly.value) void refresh()
})
watch(selectedLabels.data, (labels) => remember([...labels.values()]))
watch(browsing.data, ({ items }) => remember(items))
watch([browsing.status, selectedLabels.status], (statuses) => {
  if (statuses.some((status) => status === 'unauthenticated' || status === 'forbidden'))
    seen.value = new Map()
})
const rows = computed(() => {
  if (!selectedOnly.value) return browsing.data.value.items
  const query = search.value.toLocaleLowerCase()
  return selection.value
    .map(
      (id) =>
        selectedLabels.data.value.get(id) ?? {
          id,
          name: t('apiSelection.unavailableApi'),
          method: '',
          path: '',
          published: false,
          enabled: false,
          state: 'unpublished' as const,
          selectable: false,
        },
    )
    .filter((row) =>
      [row.id, row.name, row.method, row.path].some((value) =>
        value.toLocaleLowerCase().includes(query),
      ),
    )
})
function select(id: string, include: boolean) {
  selection.value = include
    ? [...selected.value, id]
    : selection.value.filter((item) => item !== id)
}
const bulkScope = computed(() =>
  group.value
    ? {
        kind: 'group' as const,
        id: group.value,
        label: groupOptions.value.find(({ value }) => value === group.value)?.label ?? group.value,
      }
    : product.value
      ? {
          kind: 'product' as const,
          id: product.value,
          label:
            productOptions.value.find(({ value }) => value === product.value)?.label ??
            product.value,
        }
      : undefined,
)
async function changeScope(include: boolean) {
  const scope = bulkScope.value
  if (
    !scope ||
    busy.value ||
    error.value ||
    props.disabled ||
    props.canBulk?.(scope.kind, scope.id) === false
  )
    return
  if (props.serverBulk) {
    emit('bulk', scope.kind, scope.id, scope.label, include)
    return
  }
  scopeBusy.value = true
  scopeError.value = ''
  try {
    const rows = await loadAPIChoiceScope(
      props.load,
      scope.kind === 'group' ? { group_id: scope.id } : { product_id: scope.id },
    )
    const ids = rows.filter((row) => !include || row.selectable).map((row) => row.id)
    const next = new Set(selection.value)
    for (const id of ids) {
      if (include) next.add(id)
      else next.delete(id)
    }
    remember(rows)
    selection.value = [...next]
  } catch (error) {
    scopeError.value = message(error)
  } finally {
    scopeBusy.value = false
  }
}
function next() {
  const cursor = browsing.data.value.next_cursor
  if (!cursor || busy.value || browsing.status.value !== 'ready') return
  cursors.value = [...cursors.value, cursor]
  void refresh()
}
function previous() {
  if (!cursors.value.length || busy.value) return
  cursors.value = cursors.value.slice(0, -1)
  void refresh()
}
const states = {
  active: 'apiVersion.active',
  deprecated: 'apiVersion.deprecated',
  retired: 'apiVersion.retired',
  disabled: 'common.disabled',
  unpublished: 'serviceRelease.draft',
} as const
</script>

<template>
  <section
    class="choice-picker"
    :aria-labelledby="heading"
  >
    <div class="action-row">
      <h3 :id="heading">{{ legend }}</h3>
      <span role="status">{{ t('selection.count') }} {{ selection.length }}</span>
      <Checkbox
        v-model="selectedOnly"
        :disabled="disabled || scopeBusy"
        >{{ t('apiSelection.selectedOnly') }}</Checkbox
      >
    </div>
    <div class="choice-filters">
      <Input
        v-model="draft"
        allow-clear
        :disabled="disabled || scopeBusy"
        :placeholder="t('apiSelection.searchByApiNameOrPath')"
        :input-attrs="{ 'aria-label': t('apiSelection.filterApis') }"
        @keydown.enter.prevent="search = draft.trim()"
        @clear="search = ''"
      />
      <Button
        :disabled="disabled || scopeBusy"
        :loading="busy"
        @click="search = draft.trim()"
        >{{ t('common.search') }}</Button
      >
      <Select
        v-if="!selectedOnly && productOptions.length"
        v-model="product"
        allow-search
        allow-clear
        :disabled="disabled || scopeBusy"
        :options="productOptions"
        :placeholder="t('products.select')"
        :aria-label="t('products.select')"
      />
      <Select
        v-if="!selectedOnly && groupsInProduct.length"
        v-model="group"
        allow-search
        allow-clear
        :disabled="disabled || scopeBusy"
        :options="groupsInProduct"
        :placeholder="t('selection.group')"
        :aria-label="t('selection.group')"
      />
    </div>
    <div
      v-if="!selectedOnly && bulkScope && canBulk?.(bulkScope.kind, bulkScope.id) !== false"
      class="action-row"
    >
      <Button
        :disabled="disabled || busy || !!error"
        @click="changeScope(true)"
        >{{ t('apiSelection.addScope') }}</Button
      >
      <Button
        :disabled="disabled || busy || !!error"
        @click="changeScope(false)"
        >{{ t('apiSelection.removeScope') }}</Button
      >
    </div>
    <Alert
      v-if="error"
      type="error"
      role="alert"
    >
      {{ uiMessage(error) }}
      <template #action
        ><Button
          :loading="busy"
          @click="retry"
          >{{ t('pageView.retryPage') }}</Button
        ></template
      >
    </Alert>
    <ul
      v-if="rows.length"
      class="choices"
      :aria-busy="busy"
    >
      <li
        v-for="row in rows"
        :key="row.id"
      >
        <Checkbox
          :model-value="selected.has(row.id)"
          :disabled="disabled || busy || (!selected.has(row.id) && (!!error || !row.selectable))"
          @change="select(row.id, !!$event)"
        >
          {{ row.name }}
        </Checkbox>
        <span
          v-if="row.path"
          class="action-row"
          ><HttpMethod :method="row.method" /><code>{{ row.path }}</code></span
        >
        <span
          v-else
          class="muted"
          >{{ row.id }}</span
        >
        <small v-if="row.state !== 'active'">{{ t(states[row.state]) }}</small>
      </li>
    </ul>
    <EmptyState
      v-else-if="!busy && !error"
      :description="search ? t('apiSelection.noMatchingApis') : empty"
    />
    <nav
      v-if="!selectedOnly && (cursors.length || browsing.data.value.next_cursor)"
      class="action-row choice-paging"
      :aria-label="t('dataTable.pagination')"
    >
      <Button
        :disabled="disabled || busy || !cursors.length"
        @click="previous"
        >{{ t('dataTable.previous') }}</Button
      >
      <span>{{ t('dataTable.pageNumber', { page: cursors.length + 1 }) }}</span>
      <Button
        :disabled="
          disabled || busy || browsing.status.value !== 'ready' || !browsing.data.value.next_cursor
        "
        @click="next"
        >{{ t('dataTable.next') }}</Button
      >
    </nav>
  </section>
</template>

<style scoped>
.choice-picker {
  display: grid;
  gap: 12px;
  min-width: 0;
}
.choice-picker h3 {
  margin: 0;
}
.choice-filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.choice-filters > :not(button) {
  width: min(100%, 240px);
}
.choices {
  display: grid;
  margin: 0;
  padding: 0;
  list-style: none;
  border-top: 1px solid var(--color-border-1);
}
.choices li {
  display: grid;
  gap: 4px;
  padding: 8px 0;
  border-bottom: 1px solid var(--color-border-1);
}
.choices :is(span, code) {
  overflow-wrap: anywhere;
}
.choice-paging {
  justify-content: end;
  flex-wrap: wrap;
}
</style>
