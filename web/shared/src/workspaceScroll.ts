import { nextTick, watch } from 'vue'

/** Each nested view owns its return position until it closes. */
export function captureWorkspacePosition() {
  const page = document.querySelector<HTMLElement>('.workspace-page')
  const findBody = () =>
    Array.from(page?.querySelectorAll<HTMLElement>('.page-view__body') ?? []).find(
      (body) => body.getClientRects().length > 0,
    )
  const findTable = () =>
    findBody()?.querySelector<HTMLElement>('.list-surface .arco-table-content')
  const table = findTable()
  const top = page?.scrollTop ?? 0
  const bodyTop = findBody()?.scrollTop ?? 0
  const tableTop = table?.scrollTop ?? 0
  const tableLeft = table?.scrollLeft ?? 0
  const active = document.activeElement
  const origin = active instanceof HTMLElement && page?.contains(active) ? active : undefined
  const href = origin?.getAttribute('href')
  const label = origin?.getAttribute('aria-label')
  const text = origin?.tagName === 'BUTTON' ? origin.textContent?.trim() : ''
  return {
    reset() {
      void nextTick(() => {
        if (page) page.scrollTop = 0
        const body = findBody()
        if (body) body.scrollTop = 0
      })
    },
    restore() {
      void nextTick(() => {
        if (!page?.isConnected) return
        const body = findBody()
        if (body) body.scrollTop = bodyTop
        const nextTable = findTable()
        if (nextTable) {
          nextTable.scrollTop = tableTop
          nextTable.scrollLeft = tableLeft
        }
        page.scrollTop = top
        const target = origin?.isConnected
          ? origin
          : Array.from(page.querySelectorAll<HTMLElement>('a[href], button')).find((el) => {
              if (href) return el.getAttribute('href') === href
              if (label) return el.getAttribute('aria-label') === label
              return text && el.closest('.page-header') && el.textContent?.trim() === text
            })
        target?.focus({ preventScroll: true })
      })
    },
  }
}

export function useListPosition(inDetail: () => boolean) {
  let origin: ReturnType<typeof captureWorkspacePosition> | undefined
  watch(inDetail, (away) => {
    if (away) {
      origin = captureWorkspacePosition()
      origin.reset()
    } else {
      origin?.restore()
      origin = undefined
    }
  })
}
