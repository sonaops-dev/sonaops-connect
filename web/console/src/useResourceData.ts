import { computed, onScopeDispose, shallowRef, watch, type ComputedRef } from 'vue'
import { pageLoadFailure, type LoadStatus } from '../../shared/src/pageData'

type Snapshot<T> = {
  key: string
  data?: T
  status: LoadStatus
  error: string
}

// Reads for separate detail workspaces can overlap, but only the latest read
// for the active resource may publish its snapshot.
export function useResourceData<T>(key: ComputedRef<string>, load: (id: string) => Promise<T>) {
  const snapshot = shallowRef<Snapshot<T>>({ key: '', status: 'ready', error: '' })
  let sequence = 0
  let inFlight = false
  let refreshAfterFlight = false
  let disposed = false

  async function read(background = false) {
    if (disposed) return
    if (background && inFlight) {
      refreshAfterFlight = true
      return
    }
    refreshAfterFlight = false
    const id = key.value
    const current = ++sequence
    if (!id) {
      inFlight = false
      snapshot.value = { key: '', status: 'ready', error: '' }
      return
    }
    const previous = snapshot.value.key === id ? snapshot.value.data : undefined
    inFlight = true
    if (!background || previous === undefined)
      snapshot.value = {
        key: id,
        data: previous,
        status: previous === undefined ? 'initial-loading' : 'refreshing',
        error: '',
      }
    try {
      const data = await load(id)
      if (current === sequence) snapshot.value = { key: id, data, status: 'ready', error: '' }
    } catch (cause) {
      if (current !== sequence) return
      const failure = pageLoadFailure(cause, previous !== undefined)
      snapshot.value = {
        key: id,
        data: failure.restricted ? undefined : previous,
        status: failure.status,
        error: failure.error,
      }
    } finally {
      if (current === sequence) {
        inFlight = false
        if (refreshAfterFlight) void read(true)
      }
    }
  }
  watch(key, () => void read(), { immediate: true, flush: 'sync' })
  onScopeDispose(() => {
    disposed = true
    sequence++
  })

  return {
    data: computed(() => snapshot.value.data),
    status: computed(() => snapshot.value.status),
    error: computed(() => snapshot.value.error),
    busy: computed(() => ['initial-loading', 'refreshing'].includes(snapshot.value.status)),
    refresh: () => read(),
    refreshInBackground: () => read(true),
  }
}
