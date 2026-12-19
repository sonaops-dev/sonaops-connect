import { computed, ref, watch, type ComputedRef } from 'vue'
import { usePageData } from '../../../shared/src/pageData'
import { admin, type APIListItem } from '../consoleAPI'

export function useApiDirectory(filters: ComputedRef<URLSearchParams>) {
  const cursors = ref([''])
  const filterKey = computed(() => filters.value.toString())
  const directory = usePageData(
    async () => {
      const query = new URLSearchParams(filters.value)
      const cursor = cursors.value[cursors.value.length - 1]
      if (cursor) query.set('cursor', cursor)
      return await admin.apiPage(query)
    },
    { items: [] as APIListItem[], next_cursor: undefined as string | undefined },
  )

  watch(filterKey, () => {
    cursors.value = ['']
    void directory.refresh()
  })

  function next() {
    const cursor = directory.data.value.next_cursor
    if (!cursor || directory.status.value !== 'ready') return
    cursors.value = [...cursors.value, cursor]
    void directory.refresh()
  }

  function previous() {
    if (cursors.value.length < 2 || directory.busy.value) return
    cursors.value = cursors.value.slice(0, -1)
    void directory.refresh()
  }

  return { ...directory, batch: computed(() => cursors.value.length), next, previous }
}
