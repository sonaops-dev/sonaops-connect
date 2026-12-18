import { onMounted, onScopeDispose, ref, shallowRef } from 'vue'
import { Message } from '@arco-design/web-vue'
import { APIError, message, request } from './api'

export interface PageHeading {
  title: string
  description: string
}
export type LoadStatus =
  | 'initial-loading'
  | 'ready'
  | 'refreshing'
  | 'stale'
  | 'initial-error'
  | 'unauthenticated'
  | 'forbidden'

export function usePageData<T>(
  load: () => Promise<T>,
  initial: T,
  { immediate = true }: { immediate?: boolean } = {},
) {
  const data = shallowRef(initial)
  const busy = ref(true)
  const error = ref('')
  const status = ref<LoadStatus>('initial-loading')
  let hasSnapshot = false
  let nextRequest = 0
  let backgroundRunning = false
  async function loadSnapshot(background: boolean) {
    const requestID = ++nextRequest
    if (!background) {
      busy.value = true
      error.value = ''
      status.value = hasSnapshot ? 'refreshing' : 'initial-loading'
    }
    try {
      const latest = await load()
      if (requestID === nextRequest) {
        data.value = latest
        hasSnapshot = true
        status.value = 'ready'
      }
    } catch (err) {
      if (requestID === nextRequest) {
        status.value =
          err instanceof APIError && err.status === 401
            ? 'unauthenticated'
            : err instanceof APIError && err.status === 403
              ? 'forbidden'
              : hasSnapshot
                ? 'stale'
                : 'initial-error'
        if (status.value === 'unauthenticated' || status.value === 'forbidden') hasSnapshot = false
        error.value =
          err instanceof APIError && err.status === 401 ? 'common.sessionExpired' : message(err)
      }
    } finally {
      if (requestID === nextRequest) busy.value = false
    }
  }
  function refresh() {
    return loadSnapshot(false)
  }
  async function refreshInBackground() {
    if (status.value !== 'ready' || busy.value || backgroundRunning) return
    backgroundRunning = true
    try {
      await loadSnapshot(true)
    } finally {
      backgroundRunning = false
    }
  }
  if (immediate) onMounted(refresh)
  onScopeDispose(() => {
    nextRequest++
  })
  return { data, busy, error, status, refresh, refreshInBackground }
}

export function useAction() {
  const busy = ref(false)
  const error = ref('')
  async function run(action: () => Promise<void>, success?: string) {
    if (busy.value) return
    busy.value = true
    error.value = ''
    try {
      await action()
      if (success) Message.success(success)
    } catch (err) {
      error.value = message(err)
    } finally {
      busy.value = false
    }
  }
  return { busy, error, run }
}

export function manageAPI(prefix: '/manage/admin' | '/manage/portal') {
  return {
    get: <T>(path: string) => request<T>(prefix + '/' + path),
    list: async <T>(path: string) => (await request<T[]>(prefix + '/' + path)) ?? [],
    send: <T>(path: string, method: string, data?: unknown) =>
      request<T>(prefix + '/' + path, method, data),
  }
}
