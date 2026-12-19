import { onBeforeUnmount, onMounted, ref } from 'vue'

export function useDesktopColumns() {
  const desktop = ref(window.innerWidth > 700)
  const media = window.matchMedia('(min-width: 701px)')
  function update() {
    desktop.value = media.matches
  }
  onMounted(() => media.addEventListener('change', update))
  onBeforeUnmount(() => media.removeEventListener('change', update))
  return desktop
}

export function listColumnPresentation(action: boolean) {
  return {
    headerCellClass: action ? 'table-action-column' : undefined,
    bodyCellClass: 'business-list-cell',
    ellipsis: !action,
    tooltip: !action,
  }
}
