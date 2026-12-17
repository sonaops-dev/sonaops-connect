const workspaceRoot = document.documentElement

try {
  workspaceRoot.dataset.startupTheme =
    localStorage.getItem('sonaops-theme') === 'dark' ? 'dark' : 'light'
} catch {
  workspaceRoot.dataset.startupTheme = 'light'
}

window.addEventListener(
  'error',
  (event) => {
    if (!(event.target instanceof HTMLScriptElement) || event.target.type !== 'module') return
    const startup = document.getElementById('workspace-startup')
    const error = startup?.querySelector('.workspace-startup-error')
    if (!error || startup.hasAttribute('data-leaving')) return

    const chinese =
      document.documentElement.lang.startsWith('zh') ||
      (!document.cookie.includes('sonaops_locale_' + workspaceRoot.dataset.workspace + '=en') &&
        (document.cookie.includes('sonaops_locale_' + workspaceRoot.dataset.workspace + '=zh-CN') ||
          navigator.languages[0]?.startsWith('zh')))
    error.querySelector('span').textContent = chinese
      ? '页面加载失败，请重试。'
      : 'Could not load the page.'
    const retry = error.querySelector('button')
    retry.textContent = chinese ? '重试' : 'Retry'
    retry.onclick = () => location.reload()
    error.hidden = false
    startup.querySelector('.workspace-startup-brand').hidden = true
    startup.removeAttribute('aria-label')
    startup.setAttribute('role', 'alert')
    document.getElementById('workspace-progress').dataset.state = 'complete'
  },
  true,
)
