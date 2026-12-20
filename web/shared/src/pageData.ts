import {
  type ComputedRef,
  type InjectionKey,
  onMounted,
  onScopeDispose,
  ref,
  shallowRef,
} from 'vue'
import { Message } from '@arco-design/web-vue'
import { APIError, message, request } from './api'

export interface WorkspaceLocation {
  name: string
  title: string
  group?: string
  scope?: string
}
export const workspaceLocation: InjectionKey<ComputedRef<WorkspaceLocation | undefined>> =
  Symbol('workspaceLocation')

export interface PageHeading {
  title: string
}
export type LoadStatus =
  | 'initial-loading'
  | 'ready'
  | 'refreshing'
  | 'stale'
  | 'initial-error'
  | 'unauthenticated'
  | 'forbidden'

export function pageLoadFailure(cause: unknown, hasSnapshot: boolean) {
  const status = cause instanceof APIError ? cause.status : 0
  const state: LoadStatus =
    status === 401
      ? 'unauthenticated'
      : status === 403
        ? 'forbidden'
        : hasSnapshot
          ? 'stale'
          : 'initial-error'
  return {
    status: state,
    error: status === 401 ? 'common.sessionExpired' : message(cause),
    restricted: status === 401 || status === 403,
  }
}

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
  let running: Promise<void> | undefined
  let disposed = false
  async function loadSnapshot(background: boolean, requestID: number, loader: () => Promise<T>) {
    if (!background) {
      busy.value = true
      error.value = ''
      status.value = hasSnapshot ? 'refreshing' : 'initial-loading'
    }
    try {
      const latest = await loader()
      if (requestID === nextRequest) {
        error.value = ''
        data.value = latest
        hasSnapshot = true
        status.value = 'ready'
      }
    } catch (err) {
      if (requestID === nextRequest) {
        const failure = pageLoadFailure(err, hasSnapshot)
        status.value = failure.status
        if (failure.restricted) {
          hasSnapshot = false
          data.value = initial
        }
        error.value = failure.error
      }
    } finally {
      if (requestID === nextRequest) busy.value = false
    }
  }
  async function schedule(background: boolean, loader = load) {
    if (
      disposed ||
      (background &&
        (running || busy.value || !['ready', 'stale', 'initial-error'].includes(status.value)))
    )
      return
    const id = ++nextRequest
    if (running) {
      busy.value = true
      await running
      if (id !== nextRequest) return
    }
    running = loadSnapshot(background, id, loader)
    await running
    if (id === nextRequest) running = undefined
  }
  const refresh = () => schedule(false)
  const refreshWith = (loader: () => Promise<T>) => schedule(false, loader)
  const refreshInBackground = () => schedule(true)
  if (immediate) onMounted(refresh)
  onScopeDispose(() => {
    disposed = true
    nextRequest++
  })
  return { data, busy, error, status, refresh, refreshWith, refreshInBackground }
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
