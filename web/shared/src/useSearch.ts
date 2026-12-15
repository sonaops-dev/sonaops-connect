import { ref } from 'vue'

export function useSearch() {
  const search = ref('')
  function matches(values: unknown[]) {
    const query = search.value.trim().toLocaleLowerCase()
    return values.some((value) =>
      String(value ?? '')
        .toLocaleLowerCase()
        .includes(query),
    )
  }
  return { search, matches }
}
