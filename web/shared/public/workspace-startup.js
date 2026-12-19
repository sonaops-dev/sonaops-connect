const workspaceRoot = document.documentElement
const messages = JSON.parse(document.getElementById('workspace-startup-messages').textContent)
const cookie = workspaceRoot.dataset.localeCookie + '='
const saved = document.cookie
  .split(/;\s*/)
  .find((entry) => entry.startsWith(cookie))
  ?.slice(cookie.length)
const supported = Object.keys(messages)
const preferred = navigator.languages
  .map((language) => {
    const tag = language.toLowerCase()
    return (
      supported.find((candidate) => candidate.toLowerCase() === tag) ??
      supported.find((candidate) => candidate.split('-')[0] === tag.split('-')[0])
    )
  })
  .find(Boolean)
workspaceRoot.lang = supported.includes(saved) ? saved : (preferred ?? workspaceRoot.lang)

// Start only the chosen translation in parallel with the application.
const languageModule = messages[workspaceRoot.lang].module
if (languageModule) {
  const link = document.createElement('link')
  link.rel = 'modulepreload'
  link.crossOrigin = 'anonymous'
  link.href = languageModule
  document.head.append(link)
}

document.addEventListener(
  'readystatechange',
  () => {
    const startup = document.getElementById('workspace-startup')
    if (startup?.getAttribute('role') === 'status')
      startup.setAttribute('aria-label', messages[workspaceRoot.lang].loading)
  },
  { once: true },
)

try {
  workspaceRoot.dataset.startupTheme =
    localStorage.getItem('sonaops-theme') === 'dark' ? 'dark' : 'light'
} catch {
  workspaceRoot.dataset.startupTheme = 'light'
}

window.addEventListener('workspace-startup-failed', showStartupError)
window.addEventListener(
  'error',
  (event) => {
    if (!(event.target instanceof HTMLScriptElement) || event.target.type !== 'module') return
    showStartupError()
  },
  true,
)
function showStartupError() {
  const startup = document.getElementById('workspace-startup')
  const error = startup?.querySelector('.workspace-startup-error')
  if (!error || startup.hasAttribute('data-leaving')) return

  const copy = messages[workspaceRoot.lang]
  error.querySelector('span').textContent = copy.failed
  const retry = error.querySelector('button')
  retry.textContent = copy.retry
  retry.onclick = () => location.reload()
  error.hidden = false
  startup.querySelector('.workspace-startup-brand').hidden = true
  startup.removeAttribute('aria-label')
  startup.setAttribute('role', 'alert')
  document.getElementById('workspace-progress').dataset.state = 'complete'
}
