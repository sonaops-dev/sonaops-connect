import { onMounted, onUnmounted, ref } from 'vue'
import { APIError, message, request } from './api'
import type { Session } from './api'
import { Message } from '@arco-design/web-vue'
import { t } from './locale'

type WorkspaceMarker = { id: string; index: number }
type WorkspaceNavigation = {
  currentEntry: { key: string } | null
  traverseTo: (key: string) => { finished: Promise<unknown> }
}
const historyKey = '__sonaops_workspace'

export function useWorkspace(
  pages: string[],
  canLeave: () => boolean | Promise<boolean> = () => true,
  canChangeParams: (page: string, nextParams: URLSearchParams) => boolean | Promise<boolean> = () =>
    true,
) {
  function readHash(hash = location.hash) {
    const [name, query = ''] = hash.slice(1).split('?', 2)
    return { page: pages.includes(name) ? name : 'overview', params: new URLSearchParams(query) }
  }
  const initial = readHash()
  const page = ref(initial.page)
  const params = ref(initial.params)
  let currentHash = location.hash
  let currentState: unknown = history.state
  const navigation = (window as Window & { navigation?: WorkspaceNavigation }).navigation
  let currentKey = navigation?.currentEntry?.key
  let deciding = false
  let navigationRestore: { key: string; requested: boolean } | undefined
  let fallbackRestore: WorkspaceMarker | undefined
  function marker(): WorkspaceMarker | undefined {
    const value = history.state?.[historyKey]
    return value && typeof value.id === 'string' && Number.isSafeInteger(value.index)
      ? value
      : undefined
  }
  function stateWithMarker(value: WorkspaceMarker) {
    const state = history.state
    return {
      ...(state && typeof state === 'object' && !Array.isArray(state) ? state : {}),
      [historyKey]: value,
    }
  }
  function currentStateWithMarker(value: WorkspaceMarker) {
    const state = currentState
    if (state !== null && (typeof state !== 'object' || Array.isArray(state))) return state
    return { ...(state || {}), [historyKey]: value }
  }
  let currentMarker = marker()
  function newMarker(): WorkspaceMarker {
    return { id: Date.now().toString(36) + '-' + Math.random().toString(36).slice(2), index: 0 }
  }
  function adoptCurrentEntry() {
    const state = history.state
    if (state !== null && (typeof state !== 'object' || Array.isArray(state))) {
      currentMarker = undefined
      return
    }
    currentMarker = newMarker()
    history.replaceState(stateWithMarker(currentMarker), '', location.href)
    currentState = history.state
  }
  if (!navigation && !currentMarker) adoptCurrentEntry()
  const session = ref<Session>()
  const loading = ref(true)
  const error = ref('')
  function signIn() {
    if (params.value.toString()) sessionStorage.setItem('sonaops-return-hash', location.hash)
    else sessionStorage.removeItem('sonaops-return-hash')
    const query = page.value === 'overview' ? '' : '?' + new URLSearchParams({ page: page.value })
    location.replace('/auth/login' + query)
  }
  async function setPage(name: string, nextParams = new URLSearchParams(), replace = false) {
    if (navigationRestore || fallbackRestore) return
    if (!pages.includes(name) || deciding) return
    if (page.value !== name) {
      deciding = true
      try {
        if (!(await canLeave())) return
      } finally {
        deciding = false
      }
    }
    const query = nextParams.toString()
    const hash = '#' + name + (query ? '?' + query : '')
    if (location.hash === hash) return

    if (navigation) {
      if (replace) history.replaceState(history.state, '', hash)
      else history.pushState(null, '', hash)
    } else {
      const next = currentMarker
        ? { ...currentMarker, index: currentMarker.index + (replace ? 0 : 1) }
        : newMarker()
      if (replace) history.replaceState(stateWithMarker(next), '', hash)
      else history.pushState({ [historyKey]: next }, '', hash)
      currentMarker = next
    }
    currentKey = navigation?.currentEntry?.key
    currentHash = hash
    currentState = history.state
    page.value = name
    params.value = nextParams
  }
  async function updatePage() {
    if (navigationRestore && navigation) {
      if (navigation.currentEntry?.key === navigationRestore.key) navigationRestore = undefined
      else if (!navigationRestore.requested) {
        navigationRestore.requested = true
        const restoreFallback = () => {
          navigationRestore = undefined
          history.pushState(currentState, '', location.pathname + location.search + currentHash)
          currentState = history.state
          currentKey = navigation.currentEntry?.key
          Message.warning(t('workspace.historyPositionChanged'))
        }
        try {
          void navigation.traverseTo(navigationRestore.key).finished.catch(restoreFallback)
        } catch {
          restoreFallback()
        }
      }
      return
    }
    if (fallbackRestore) {
      const reached = marker()
      if (reached?.id === fallbackRestore.id && reached.index === fallbackRestore.index)
        fallbackRestore = undefined
      return
    }
    // popstate and hashchange can describe the same traversal. Keep the
    // mounted page intact until the user has decided on this destination.
    if (deciding) return
    const next = readHash()
    const targetHash = location.hash
    if (targetHash === currentHash && next.page === page.value) return
    deciding = true
    let allowed = false
    try {
      allowed = await (next.page === page.value
        ? canChangeParams(next.page, next.params)
        : canLeave())
    } finally {
      deciding = false
    }
    if (!allowed || targetHash !== location.hash) {
      if (location.hash === currentHash) return
      if (navigation && currentKey) {
        navigationRestore = { key: currentKey, requested: false }
        void updatePage()
        return
      }
      const target = marker()
      if (
        !navigation &&
        target &&
        currentMarker &&
        target.id === currentMarker.id &&
        target.index !== currentMarker.index
      ) {
        fallbackRestore = currentMarker
        history.go(currentMarker.index - target.index)
      } else {
        // History API alone does not reveal an unmarked entry's direction.
        // Preserve the rejected target as the previous entry and report the lost forward branch.
        const nextMarker = newMarker()
        history.pushState(
          currentStateWithMarker(nextMarker),
          '',
          location.pathname + location.search + currentHash,
        )
        currentMarker = marker()
        currentState = history.state
        Message.warning(t('workspace.historyPositionChanged'))
      }
      return
    }
    currentHash = location.hash
    currentState = history.state
    currentKey = navigation?.currentEntry?.key
    page.value = next.page
    params.value = next.params
    if (!navigation) {
      currentMarker = marker()
      if (!currentMarker) adoptCurrentEntry()
    }
  }
  async function logout() {
    if (navigationRestore || fallbackRestore) return
    if (deciding || !(await canLeave())) return
    try {
      await request('/auth/logout', 'POST')
      location.replace('/auth/login')
    } catch (err) {
      error.value = message(err)
    }
  }
  async function restoreSession() {
    loading.value = true
    error.value = ''
    try {
      session.value = await request('/manage/session')
      const pending = sessionStorage.getItem('sonaops-return-hash')
      sessionStorage.removeItem('sonaops-return-hash')
      if (pending && pending.split('?', 1)[0] === '#' + page.value && !params.value.toString()) {
        history.replaceState(history.state, '', pending)
        updatePage()
      }
    } catch (err) {
      if (err instanceof APIError && [401, 403].includes(err.status)) {
        signIn()
        return
      }
      error.value = message(err)
    }
    loading.value = false
  }
  onMounted(() => {
    window.addEventListener('popstate', updatePage)
    window.addEventListener('hashchange', updatePage)
    void restoreSession()
  })
  onUnmounted(() => {
    window.removeEventListener('popstate', updatePage)
    window.removeEventListener('hashchange', updatePage)
  })
  return { page, params, session, loading, error, setPage, logout, restoreSession }
}
