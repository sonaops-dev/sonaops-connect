import { onMounted, onUnmounted, ref } from 'vue'
import { APIError, message, request } from './api'
import type { Session } from './api'
import { t } from './locale'

type WorkspaceMarker = { id: string; index: number }
type WorkspaceNavigateEvent = Event & {
  hashChange: boolean
  navigationType: string
  destination: { url: string; key: string; sameDocument: boolean }
}
type WorkspaceNavigation = {
  currentEntry: { key: string } | null
  addEventListener: (type: 'navigate', handler: (event: WorkspaceNavigateEvent) => void) => void
  removeEventListener: (type: 'navigate', handler: (event: WorkspaceNavigateEvent) => void) => void
  traverseTo: (key: string) => { finished: Promise<unknown> }
}
const historyKey = '__sonaops_workspace'

export function useWorkspace(
  pages: string[],
  canLeave: () => boolean = () => true,
  canChangeParams: (page: string, nextParams: URLSearchParams) => boolean = () => true,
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
  let approvedURL = ''
  let internalNavigation = false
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
  function onNavigate(event: WorkspaceNavigateEvent) {
    if (internalNavigation) return
    if (!event.destination.sameDocument || !event.hashChange) return
    if (navigationRestore) {
      if (event.navigationType === 'traverse' && event.destination.key === navigationRestore.key)
        return
      if (event.cancelable) event.preventDefault()
      return
    }
    approvedURL = ''
    const destination = new URL(event.destination.url)
    const next = readHash(destination.hash)
    const allowed = next.page === page.value ? canChangeParams(next.page, next.params) : canLeave()
    if (allowed) approvedURL = destination.href
    else if (event.cancelable) event.preventDefault()
    else if (navigation?.currentEntry)
      navigationRestore = { key: navigation.currentEntry.key, requested: false }
  }
  const session = ref<Session>()
  const loading = ref(true)
  const error = ref('')
  function signIn() {
    if (params.value.toString()) sessionStorage.setItem('sonaops-return-hash', location.hash)
    else sessionStorage.removeItem('sonaops-return-hash')
    const query = page.value === 'overview' ? '' : '?' + new URLSearchParams({ page: page.value })
    location.replace('/auth/login' + query)
  }
  function setPage(name: string, nextParams = new URLSearchParams(), replace = false) {
    if (navigationRestore || fallbackRestore) return
    if (!pages.includes(name) || (page.value !== name && !canLeave())) return
    const query = nextParams.toString()
    const hash = '#' + name + (query ? '?' + query : '')
    if (location.hash === hash) return
    internalNavigation = true
    try {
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
    } finally {
      internalNavigation = false
    }
    currentHash = hash
    currentState = history.state
    page.value = name
    params.value = nextParams
  }
  function updatePage() {
    if (navigationRestore && navigation) {
      if (navigation.currentEntry?.key === navigationRestore.key) navigationRestore = undefined
      else if (!navigationRestore.requested) {
        navigationRestore.requested = true
        const restoreFallback = () => {
          navigationRestore = undefined
          history.pushState(currentState, '', location.pathname + location.search + currentHash)
          currentState = history.state
          window.alert(t('workspace.historyPositionChanged'))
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
    const next = readHash()
    if (location.hash === currentHash && next.page === page.value) return
    const approved = approvedURL === location.href
    approvedURL = ''
    const allowed =
      approved || (next.page === page.value ? canChangeParams(next.page, next.params) : canLeave())
    if (!allowed) {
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
        window.alert(t('workspace.historyPositionChanged'))
      }
      return
    }
    currentHash = location.hash
    currentState = history.state
    page.value = next.page
    params.value = next.params
    if (!navigation) {
      currentMarker = marker()
      if (!currentMarker) adoptCurrentEntry()
    }
  }
  async function logout() {
    if (navigationRestore || fallbackRestore) return
    if (!canLeave()) return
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
    navigation?.addEventListener('navigate', onNavigate)
    window.addEventListener('popstate', updatePage)
    window.addEventListener('hashchange', updatePage)
    void restoreSession()
  })
  onUnmounted(() => {
    navigation?.removeEventListener('navigate', onNavigate)
    window.removeEventListener('popstate', updatePage)
    window.removeEventListener('hashchange', updatePage)
  })
  return { page, params, session, loading, error, setPage, logout, restoreSession }
}
