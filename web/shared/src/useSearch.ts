import { ref } from 'vue'

export function useSearch() {
  const draftSearch = ref('')
  const search = ref('')
  function applySearch() {
    search.value = draftSearch.value.trim()
  }
  function clearSearch() {
    draftSearch.value = ''
    search.value = ''
  }
  function matches(values: unknown[]) {
    const query = search.value.toLocaleLowerCase()
    return values.some((value) =>
      String(value ?? '')
        .toLocaleLowerCase()
        .includes(query),
    )
  }
  return { draftSearch, search, applySearch, clearSearch, matches }
}
