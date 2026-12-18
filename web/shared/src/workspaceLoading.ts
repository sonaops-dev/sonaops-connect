import { onScopeDispose, watch, type Ref } from 'vue'
import { t } from './locale'

// Session restoration owns the full-screen startup state. After that, each
// page can show its own structure immediately and hydrate its content locally.
export function useWorkspaceLoading(restoringSession: Ref<boolean>) {
  const startup = document.getElementById('workspace-startup')
  const progress = document.getElementById('workspace-progress')
  const app = document.getElementById('app')
  if (!startup || !progress || !app) return

  startup.setAttribute('aria-label', t('common.loading'))
  let removal: ReturnType<typeof setTimeout> | undefined
  let value = 30
  const trickle = setInterval(() => {
    value += (94 - value) * 0.06
    progress.style.setProperty('--progress-offset', `${value - 100}%`)
  }, 200)

  watch(
    restoringSession,
    (restoring) => {
      if (restoring || removal !== undefined) return
      clearInterval(trickle)
      startup.dataset.leaving = ''
      startup.setAttribute('aria-hidden', 'true')
      delete document.documentElement.dataset.workspaceStartup
      app.inert = false
      progress.dataset.state = 'complete'
      removal = setTimeout(() => {
        startup.remove()
        delete document.documentElement.dataset.startupTheme
      }, 250)
    },
    { immediate: true, flush: 'post' },
  )

  onScopeDispose(() => {
    clearTimeout(removal)
    clearInterval(trickle)
  })
}
