import { nextTick, type ObjectDirective } from 'vue'

const dialogs: HTMLElement[] = []
const cleanup = new WeakMap<HTMLElement, () => void>()
const selector =
  'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), summary, [contenteditable="true"], [tabindex]:not([tabindex="-1"])'

// Arco's modal and drawer bodies do not manage keyboard focus themselves.
export const vDialogFocus: ObjectDirective<HTMLElement> = {
  mounted(element) {
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
    dialogs.at(-1)?.setAttribute('inert', '')
    dialogs.at(-1)?.setAttribute('aria-hidden', 'true')
    dialogs.push(element)
    const onKeydown = (event: KeyboardEvent) => {
      if (event.key !== 'Tab' || dialogs.at(-1) !== element) return
      const candidates = [...element.querySelectorAll<HTMLElement>(selector)].filter(
        (item) =>
          item.getClientRects().length > 0 &&
          (!item.hasAttribute('tabindex') || item.tabIndex >= 0) &&
          !item.matches(':disabled') &&
          !item.closest('[inert], [aria-hidden="true"]') &&
          getComputedStyle(item).visibility !== 'hidden',
      )
      const first = candidates[0]
      const last = candidates[candidates.length - 1]
      if (!first || !last) {
        event.preventDefault()
        element.focus()
      } else if (
        event.shiftKey &&
        (document.activeElement === element ||
          document.activeElement === first ||
          !element.contains(document.activeElement))
      ) {
        event.preventDefault()
        last.focus()
      } else if (
        !event.shiftKey &&
        (document.activeElement === last || !element.contains(document.activeElement))
      ) {
        event.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', onKeydown)
    cleanup.set(element, () => {
      document.removeEventListener('keydown', onKeydown)
      const index = dialogs.lastIndexOf(element)
      const wasTop = index === dialogs.length - 1
      if (index !== -1) dialogs.splice(index, 1)
      if (wasTop) {
        dialogs.at(-1)?.removeAttribute('inert')
        dialogs.at(-1)?.removeAttribute('aria-hidden')
      }
      if (previous?.isConnected && (!dialogs.length || dialogs.at(-1)?.contains(previous)))
        previous.focus()
    })
    void nextTick(() => {
      if (element.isConnected && dialogs.at(-1) === element) element.focus({ preventScroll: true })
    })
  },
  unmounted(element) {
    cleanup.get(element)?.()
    cleanup.delete(element)
  },
}
