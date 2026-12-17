import { nextTick, type ObjectDirective } from 'vue'

const dialogs: HTMLElement[] = []
const cleanup = new WeakMap<HTMLElement, () => void>()
const selector =
  'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), summary, [contenteditable="true"], [tabindex]:not([tabindex="-1"])'

// Arco's modal and drawer bodies do not manage keyboard focus themselves.
function activate(element: HTMLElement) {
  if (cleanup.has(element)) return
  const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const next = dialogs.findIndex((dialog) =>
    Boolean(element.compareDocumentPosition(dialog) & Node.DOCUMENT_POSITION_FOLLOWING),
  )
  if (next === -1) {
    dialogs.at(-1)?.setAttribute('inert', '')
    dialogs.at(-1)?.setAttribute('aria-hidden', 'true')
    dialogs.push(element)
  } else {
    element.setAttribute('inert', '')
    element.setAttribute('aria-hidden', 'true')
    dialogs.splice(next, 0, element)
  }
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
  const onFocusOut = (event: FocusEvent) => {
    const target = event.target
    if (!(target instanceof HTMLElement) || !element.contains(target) || event.relatedTarget) return
    requestAnimationFrame(() => {
      if (
        dialogs.at(-1) === element &&
        document.hasFocus() &&
        document.activeElement === document.body &&
        target.isConnected &&
        target.getClientRects().length > 0 &&
        getComputedStyle(target).visibility !== 'hidden' &&
        !target.matches(':disabled') &&
        !target.closest('[inert], [aria-hidden="true"]')
      )
        target.focus({ preventScroll: true })
    })
  }
  document.addEventListener('focusout', onFocusOut)
  cleanup.set(element, () => {
    document.removeEventListener('keydown', onKeydown)
    document.removeEventListener('focusout', onFocusOut)
    const index = dialogs.lastIndexOf(element)
    const wasTop = index === dialogs.length - 1
    if (index !== -1) dialogs.splice(index, 1)
    element.removeAttribute('inert')
    element.removeAttribute('aria-hidden')
    if (wasTop) {
      dialogs.at(-1)?.removeAttribute('inert')
      dialogs.at(-1)?.removeAttribute('aria-hidden')
    }
    if (wasTop && previous?.isConnected && (!dialogs.length || dialogs.at(-1)?.contains(previous)))
      previous.focus()
  })
  void nextTick(() => {
    if (element.isConnected && dialogs.at(-1) === element) element.focus({ preventScroll: true })
  })
}

function syncDialog(element: HTMLElement, visible: boolean | undefined, drawer?: boolean) {
  const target = drawer ? element.closest<HTMLElement>('.arco-drawer') : element
  if (!target) return
  if (visible === false) {
    cleanup.get(target)?.()
    cleanup.delete(target)
    if (drawer) {
      target.removeAttribute('role')
      target.removeAttribute('aria-modal')
      target.removeAttribute('aria-label')
      target.setAttribute('inert', '')
    }
    return
  }
  if (drawer) {
    target.setAttribute('role', 'dialog')
    target.setAttribute('aria-modal', 'true')
    target.setAttribute('aria-label', element.dataset.drawerTitle ?? '')
    target.tabIndex = -1
    if (!cleanup.has(target)) target.removeAttribute('inert')
  }
  activate(target)
}

export const vDialogFocus: ObjectDirective<HTMLElement, boolean | undefined> = {
  mounted(element, binding) {
    syncDialog(element, binding.value, binding.modifiers.drawer)
  },
  updated(element, binding) {
    syncDialog(element, binding.value, binding.modifiers.drawer)
  },
  beforeUnmount(element, binding) {
    if (binding.modifiers.drawer) syncDialog(element, false, true)
  },
  unmounted(element, binding) {
    if (!binding.modifiers.drawer) syncDialog(element, false, false)
  },
}
