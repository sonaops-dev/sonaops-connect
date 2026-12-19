<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Select } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import { usePageData } from '../../shared/src/pageData'
import { admin, type APIListItem, type APIListPage } from './consoleAPI'

const selected = defineModel<string>({ required: true })
const search = ref('')
const selectedLabel = ref<{ id: string; label: string }>()
const results = usePageData<APIListPage>(
  () => admin.apiPage(new URLSearchParams({ search: search.value })),
  {
    items: [] as APIListItem[],
  },
  { immediate: false },
)

function label(api: Pick<APIListItem, 'name' | 'method' | 'path'>) {
  return api.name + ' · ' + api.method + ' ' + api.path
}
const options = computed(() => {
  const choices = results.data.value.items.map((api) => ({ value: api.id, label: label(api) }))
  const id = selected.value
  if (id && !choices.some(({ value }) => value === id)) {
    const stored = selectedLabel.value
    choices.unshift({ value: id, label: stored?.id === id ? stored.label : id })
  }
  return choices
})

function browse(value: string) {
  search.value = value.trim()
  void results.refresh()
}
function nextPage() {
  const page = results.data.value
  if (!page.next_cursor || results.status.value !== 'ready') return
  void results.refreshWith(async () => {
    const next = await admin.apiPage(
      new URLSearchParams({ search: search.value, cursor: page.next_cursor! }),
    )
    return { ...next, items: [...page.items, ...next.items] }
  })
}
watch(
  selected,
  async (id, _, onCleanup) => {
    selectedLabel.value = undefined
    if (!id) return
    const match = results.data.value.items.find((api) => api.id === id)
    if (match) {
      selectedLabel.value = { id, label: label(match) }
      return
    }
    let current = true
    onCleanup(() => {
      current = false
    })
    try {
      const api = await admin.get<APIListItem>('apis/' + id)
      if (current) selectedLabel.value = { id, label: label(api) }
    } catch {
      if (current) selectedLabel.value = { id, label: id }
    }
  },
  { immediate: true },
)
</script>

<template>
  <Select
    v-model="selected"
    allow-search
    :filter-option="false"
    :search-delay="200"
    :options="options"
    :loading="results.status.value === 'refreshing'"
    :aria-label="t('operators.resource')"
    :placeholder="t('apiSelection.searchByApiNameOrPath')"
    @search="browse"
    @dropdown-reach-bottom="nextPage"
    @popup-visible-change="(open) => open && browse('')"
  />
</template>
