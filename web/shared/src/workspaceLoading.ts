import { onScopeDispose, ref, watch, type Ref } from 'vue'
import { t } from './locale'

const pending = ref(0)
const minimumStartupTime = 800

export function beginWorkspaceLoad() {
  pending.value++
  let active = true
  return () => {
    if (!active) return
    active = false
    pending.value--
  }
}

export function useWorkspaceLoading(restoringSession: Ref<boolean>) {
  const startup = document.getElementById('workspace-startup')
  const progress = document.getElementById('workspace-progress')
  const app = document.getElementById('app')
  if (!startup || !progress || !app) return

  let starting = true
  const setupTime = performance.now()
  let timeout: ReturnType<typeof setTimeout> | undefined
  let removal: ReturnType<typeof setTimeout> | undefined
  let trickle: ReturnType<typeof setInterval> | undefined
  startup.setAttribute('aria-label', t('common.loading'))

  function animateProgress(progress: HTMLElement) {
    let value = 30
    progress.style.setProperty('--progress-offset', '-70%')
    trickle = setInterval(() => {
      value += (94 - value) * 0.06
      progress.style.setProperty('--progress-offset', `${value - 100}%`)
    }, 200)
  }

  function completeProgress(progress: HTMLElement) {
    clearInterval(trickle)
    progress.dataset.state = 'complete'
    progress.setAttribute('aria-hidden', 'true')
  }

  function startupTimeRemaining() {
    const firstPaint =
      performance.getEntriesByName('first-contentful-paint')[0]?.startTime ?? setupTime
    return firstPaint + minimumStartupTime - performance.now()
  }

  animateProgress(progress)

  watch(
    [restoringSession, pending],
    ([restoring, loads]) => {
      clearTimeout(timeout)
      const busy = restoring || loads > 0
      if (starting) {
        if (busy) return
        // Let the destination mount its data skeleton before revealing the workspace.
        const reveal = () => {
          // A fast response can arrive before the browser records first paint.
          const remaining = startupTimeRemaining()
          if (remaining > 0) {
            timeout = setTimeout(reveal, remaining)
            return
          }
          starting = false
          startup.dataset.leaving = ''
          startup.setAttribute('aria-hidden', 'true')
          delete document.documentElement.dataset.workspaceStartup
          app.inert = false
          completeProgress(progress)
          removal = setTimeout(() => {
            startup.remove()
            delete document.documentElement.dataset.startupTheme
          }, 250)
        }
        timeout = setTimeout(reveal, Math.max(32, startupTimeRemaining()))
      } else if (busy && progress.dataset.state !== 'loading') {
        timeout = setTimeout(() => {
          animateProgress(progress)
          progress.dataset.state = 'loading'
          progress.setAttribute('role', 'progressbar')
          progress.setAttribute('aria-label', t('common.loading'))
          progress.removeAttribute('aria-hidden')
        }, 150)
      } else if (!busy && progress.dataset.state === 'loading') {
        completeProgress(progress)
      }
    },
    { immediate: true, flush: 'post' },
  )

  onScopeDispose(() => {
    clearTimeout(timeout)
    clearTimeout(removal)
    clearInterval(trickle)
  })
}
