import { nextTick } from 'vue'

/** Capture the visible pane before a list is replaced by its editor. */
export function captureWorkspacePosition() {
  const page = document.querySelector<HTMLElement>('.workspace-page')
  const table = page?.querySelector<HTMLElement>('.list-surface .arco-table-content')
  const top = page?.scrollTop ?? 0
  const tableTop = table?.scrollTop ?? 0
  const tableLeft = table?.scrollLeft ?? 0
  const label = document.activeElement?.getAttribute('aria-label')
  return {
    reset() {
      void nextTick(() => {
        if (page) page.scrollTop = 0
      })
    },
    restore() {
      void nextTick(() => {
        const nextTable = page?.querySelector<HTMLElement>('.list-surface .arco-table-content')
        if (nextTable) {
          nextTable.scrollTop = tableTop
          nextTable.scrollLeft = tableLeft
        }
        if (page) page.scrollTop = top
        if (!label) return
        Array.from(page?.querySelectorAll<HTMLButtonElement>('button[aria-label]') ?? [])
          .find((button) => button.getAttribute('aria-label') === label)
          ?.focus({ preventScroll: true })
      })
    },
  }
}
