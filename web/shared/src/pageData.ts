import { onMounted, onScopeDispose, ref, shallowRef } from 'vue'
import { Message } from '@arco-design/web-vue'
import { APIError, message, request } from './api'

export interface PageHeading {
  title: string
  description: string
}

export function usePageData<T>(load: () => Promise<T>, initial: T) {
  const data = shallowRef(initial)
  const busy = ref(true)
  const error = ref('')
  let nextRequest = 0
  async function refresh() {
    const requestID = ++nextRequest
    busy.value = true
    error.value = ''
    try {
      const latest = await load()
      if (requestID === nextRequest) data.value = latest
    } catch (err) {
      if (requestID === nextRequest) {
        error.value =
          err instanceof APIError && err.status === 401 ? 'Session expired. Sign in again.' : message(err)
      }
    } finally {
      if (requestID === nextRequest) busy.value = false
    }
  }
  onMounted(refresh)
  onScopeDispose(() => {
    nextRequest++
  })
  return { data, busy, error, refresh }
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
    send: <T>(path: string, method: string, data?: unknown) => request<T>(prefix + '/' + path, method, data),
  }
}
