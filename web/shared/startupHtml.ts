import { readFileSync } from 'node:fs'
import type { Plugin } from 'vite'

const style = readFileSync(new URL('./startup.css', import.meta.url), 'utf8')

const startup = `
  <section id="workspace-startup" role="status" aria-label="Loading Sonaops Connect">
    <div class="workspace-startup-brand">
      <div class="workspace-startup-mark" aria-hidden="true">
        <img src="/logo.svg" width="52" height="52" alt="" />
      </div>
      <strong class="workspace-startup-wordmark">Sonaops Connect</strong>
      <div class="workspace-startup-signal" aria-hidden="true">
        <span></span><span></span><span></span><span></span><span></span>
      </div>
    </div>
    <div class="workspace-startup-error" hidden>
      <span></span><button type="button"></button>
    </div>
  </section>
  <div id="workspace-progress" data-state="loading" aria-hidden="true"></div>
`

export function workspaceStartupHtml(): Plugin {
  return {
    name: 'workspace-startup-html',
    transformIndexHtml(html) {
      return {
        html: html.replace('<body>', '<body>' + startup),
        tags: [
          {
            tag: 'link',
            attrs: { rel: 'icon', sizes: '16x16 32x32 48x48', href: '/favicon.ico?v=2' },
          },
          {
            tag: 'link',
            attrs: { rel: 'icon', type: 'image/svg+xml', sizes: 'any', href: '/favicon.svg?v=2' },
          },
          { tag: 'style', children: style, injectTo: 'head-prepend' },
          { tag: 'script', attrs: { src: '/workspace-startup.js' }, injectTo: 'head-prepend' },
        ],
      }
    },
  }
}
