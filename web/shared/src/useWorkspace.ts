import { onMounted, onUnmounted, ref } from 'vue'
import { APIError, message, request } from './api'
import type { Session } from './api'

export function useWorkspace(pages: string[], canLeave: () => boolean = () => true) {
  function hashPage() {
    return pages.find((name) => '#' + name === location.hash) ?? 'overview'
  }
  const page = ref(hashPage())
  const session = ref<Session>()
  const loading = ref(true)
  const error = ref('')
  function signIn() {
    const query = page.value === 'overview' ? '' : '?' + new URLSearchParams({ page: page.value })
    location.replace('/auth/login' + query)
  }
  function setPage(name: string) {
    if (!pages.includes(name) || page.value === name || !canLeave()) return
    history.pushState(null, '', '#' + name)
    page.value = name
  }
  function updatePage() {
    const next = hashPage()
    if (next !== page.value && !canLeave()) {
      history.replaceState(null, '', '#' + page.value)
      return
    }
    page.value = next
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
  return { page, session, loading, error, setPage, logout, signIn }
}
