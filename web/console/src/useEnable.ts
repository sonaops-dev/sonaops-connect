import { ref } from 'vue'

export function useEnable(refresh: () => Promise<void>) {
  const pendingStatus = ref<{ id: string; name: string; enabled: boolean }>()
  function toggle(id: string | undefined, name: string, enabled: boolean) {
    if (id) pendingStatus.value = { id, name, enabled }
  }
  function statusSaved() {
    pendingStatus.value = undefined
    void refresh()
  }
  return { pendingStatus, toggle, statusSaved }
}
