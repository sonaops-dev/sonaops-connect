<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button, Select } from '@arco-design/web-vue'
import { t } from './locale'
import { uiMessage } from './api'
import { usePageData } from './pageData'

type API = { id: string; name: string; method: string; path: string }
type Page = { items: API[]; next_cursor?: string }
const props = defineProps<{
  load: (search: string, cursor?: string) => Promise<Page>
  lookup?: (id: string) => Promise<API | undefined>
  label: string
  disabled?: boolean
}>()
const selected = defineModel<string>({ required: true })
const search = ref('')
const open = ref(false)
const selectedLabel = ref<{ id: string; label: string }>()
const results = usePageData<Page>(
  () => props.load(search.value),
  { items: [] },
  {
    immediate: false,
  },
)

function display(api: API) {
  return api.name + ' · ' + api.method + ' ' + api.path
}

const options = computed(() => {
  const choices = results.data.value.items.map((api) => ({ value: api.id, label: display(api) }))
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
function show(visible: boolean) {
  open.value = visible
  if (visible) browse('')
}
function nextPage() {
  const page = results.data.value
  const cursor = page.next_cursor
  if (!cursor || results.status.value !== 'ready') return
  void results.refreshWith(async () => {
    const next = await props.load(search.value, cursor)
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
      selectedLabel.value = { id, label: display(match) }
      return
    }
    let current = true
    onCleanup(() => {
      current = false
    })
    try {
      const api = await props.lookup?.(id)
      if (current && api) selectedLabel.value = { id, label: display(api) }
    } catch {
      // An already saved ID still identifies the selection when lookup is unavailable.
    }
  },
  { immediate: true },
)
watch(results.status, (status) => {
  if (status === 'forbidden' || status === 'unauthenticated') selectedLabel.value = undefined
})
</script>

<template>
  <Select
    v-model="selected"
    allow-search
    :filter-option="false"
    :search-delay="200"
    :options="options"
    :loading="open && results.busy.value"
    :disabled="disabled"
    :aria-label="label"
    :placeholder="t('apiSelection.searchByApiNameOrPath')"
    @search="browse"
    @dropdown-reach-bottom="nextPage"
    @popup-visible-change="show"
  >
    <template
      v-if="results.error.value"
      #footer
    >
      <p role="alert">{{ uiMessage(results.error.value) }}</p>
      <Button
        @pointerdown.prevent
        @click="browse(search)"
        >{{ t('pageView.retryPage') }}</Button
      >
    </template>
  </Select>
</template>
