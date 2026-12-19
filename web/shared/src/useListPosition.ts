import { nextTick, ref, watch } from 'vue'

// Keep positions local to the owning page, including when the list is unmounted.
export function useListPosition(inDetail: () => boolean) {
  const surface = ref<HTMLElement>()
  let top = 0
  let left = 0
  let pageTop = 0
  watch(inDetail, async (away) => {
    if (away) {
      const table = surface.value?.querySelector<HTMLElement>('.arco-table-content')
      const page = surface.value?.closest<HTMLElement>('.workspace-page')
      top = table?.scrollTop ?? 0
      left = table?.scrollLeft ?? 0
      pageTop = page?.scrollTop ?? 0
      if (page) page.scrollTop = 0
      return
    }
    await nextTick()
    if (inDetail()) return
    surface.value
      ?.closest<HTMLElement>('.workspace-page')
      ?.scrollTo({ top: pageTop, behavior: 'instant' })
    surface.value
      ?.querySelector<HTMLElement>('.arco-table-content')
      ?.scrollTo({ top, left, behavior: 'instant' })
  })
  return surface
}
