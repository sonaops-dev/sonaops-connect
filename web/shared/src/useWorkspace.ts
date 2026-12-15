import { computed, onMounted, onUnmounted, ref } from 'vue'
import { APIError, message, request } from './api'
import type { Session } from './api'

export function useWorkspace(pages: string[], mode: 'console' | 'portal') {
  function hashPage() {
    return pages.find((name) => '#' + name === location.hash) ?? 'overview'
  }
  const page = ref(hashPage())
  const session = ref<Session>()
  const loading = ref(true)
  const bootstrap = ref(false)
  const error = ref('')
  const prefix = computed(() => '/manage/' + (mode === 'console' ? 'admin' : 'portal'))
  function setPage(name: string) {
    if (!pages.includes(name) || page.value === name) return
    history.pushState(null, '', '#' + name)
    page.value = name
  }
  function updatePage() {
    page.value = hashPage()
  }
  async function logout() {
    try {
      await request('/auth/logout', 'POST')
      session.value = undefined
      history.replaceState(null, '', '/')
      page.value = 'overview'
    } catch (err) {
      error.value = message(err)
    }
  }
  onMounted(async () => {
    window.addEventListener('hashchange', updatePage)
    try {
      session.value = await request('/manage/session')
    } catch (err) {
      if (!(err instanceof APIError && [401, 403].includes(err.status))) error.value = message(err)
      if (mode === 'console') {
        const info = await request<{ available: boolean }>('/auth/bootstrap').catch(() => null)
        bootstrap.value = Boolean(info?.available)
      }
    } finally {
      loading.value = false
    }
  })
  onUnmounted(() => window.removeEventListener('hashchange', updatePage))
  return { page, session, loading, bootstrap, error, prefix, setPage, logout }
}
