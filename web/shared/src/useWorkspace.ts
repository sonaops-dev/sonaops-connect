import { onMounted, onUnmounted, ref } from 'vue'
import { APIError, message, request } from './api'
import type { Session } from './api'

export function useWorkspace(pages: string[], canLeave: () => boolean = () => true) {
  function readHash() {
    const [name, query = ''] = location.hash.slice(1).split('?', 2)
    return { page: pages.includes(name) ? name : 'overview', params: new URLSearchParams(query) }
  }
  const initial = readHash()
  const page = ref(initial.page)
  const params = ref(initial.params)
  let currentHash = location.hash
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
    if (!pages.includes(name) || (page.value !== name && !canLeave())) return
    const query = nextParams.toString()
    const hash = '#' + name + (query ? '?' + query : '')
    if (location.hash === hash) return
    if (replace) history.replaceState(null, '', hash)
    else history.pushState(null, '', hash)
    currentHash = hash
    page.value = name
    params.value = nextParams
  }
  function updatePage() {
    const next = readHash()
    if (next.page !== page.value && !canLeave()) {
      history.replaceState(null, '', currentHash || '#' + page.value)
      return
    }
    currentHash = location.hash
    page.value = next.page
    params.value = next.params
  }
  async function logout() {
    if (!canLeave()) return
    try {
      await request('/auth/logout', 'POST')
      location.replace('/auth/login')
    } catch (err) {
      error.value = message(err)
    }
  }
  onMounted(async () => {
    window.addEventListener('hashchange', updatePage)
    try {
      session.value = await request('/manage/session')
      const pending = sessionStorage.getItem('sonaops-return-hash')
      sessionStorage.removeItem('sonaops-return-hash')
      if (pending && pending.split('?', 1)[0] === '#' + page.value && !params.value.toString()) {
        history.replaceState(null, '', pending)
        updatePage()
      }
    } catch (err) {
      if (err instanceof APIError && [401, 403].includes(err.status)) {
        signIn()
        return
      }
      error.value = message(err)
    } finally {
      loading.value = false
    }
  })
  onUnmounted(() => window.removeEventListener('hashchange', updatePage))
  return { page, params, session, loading, error, setPage, logout, signIn }
}
