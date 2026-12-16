import { nextTick, watch, type ObjectDirective } from 'vue'
import { locale, t } from './locale'

const cleanup = new WeakMap<HTMLElement, () => void>()
const updates = new WeakMap<HTMLElement, () => void>()

// Native tables may be wider than the viewport even when they contain focusable actions.
export const vScrollableRegion: ObjectDirective<HTMLElement> = {
  mounted(element) {
    let table: HTMLElement | null = null
    const update = () => {
      if (!element.isConnected) return
      const nextTable = element.querySelector<HTMLElement>('table')
      if (nextTable !== table) {
        if (table) observer.unobserve(table)
        table = nextTable
        if (table) observer.observe(table)
      }
      if (element.scrollWidth > element.clientWidth + 1) {
        element.tabIndex = 0
        element.setAttribute('role', 'region')
        element.setAttribute('aria-label', t('dataTable.scrollRegion'))
      } else {
        element.removeAttribute('tabindex')
        element.removeAttribute('role')
        element.removeAttribute('aria-label')
      }
    }
    const observer = new ResizeObserver(update)
    observer.observe(element)
    const stop = watch(locale, update)
    updates.set(element, update)
    cleanup.set(element, () => {
      observer.disconnect()
      stop()
      updates.delete(element)
    })
    void nextTick(update)
  },
  updated(element) {
    // A row update can change scroll width without changing the table's border box.
    void nextTick(() => {
      if (element.isConnected) updates.get(element)?.()
    })
  },
  unmounted(element) {
    cleanup.get(element)?.()
    cleanup.delete(element)
  },
}
