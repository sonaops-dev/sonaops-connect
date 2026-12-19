import { readFileSync } from 'node:fs'
import type { Plugin } from 'vite'
import { messages } from './src/locales/index.ts'

const style = readFileSync(new URL('./startup.css', import.meta.url), 'utf8')
const localeMessages = Object.fromEntries(
  Object.entries(messages).map(([language, copy]) => [
    language,
    {
      loading: copy['common.loading'],
      failed: copy['startup.loadFailed'],
      retry: copy['startup.retry'],
    },
  ]),
)

const startup = `
  <section id="workspace-startup" role="status">
    <div class="workspace-startup-brand">
      <div class="workspace-startup-mark" aria-hidden="true">
        <img src="/logo.svg" width="52" height="52" alt="" />
      </div>
      <span class="workspace-startup-wordmark">Sonaops Connect</span>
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
    transformIndexHtml(html, { bundle }) {
      const startupMessages = Object.fromEntries(
        Object.entries(localeMessages).map(([language, copy]) => {
          const suffix = '/shared/src/locales/' + language + '.ts'
          const chunk = Object.values(bundle ?? {}).find(
            (file) => file.type === 'chunk' && file.facadeModuleId?.endsWith(suffix),
          )
          return [language, { ...copy, module: chunk && '/' + chunk.fileName }]
        }),
      )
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
          {
            tag: 'script',
            attrs: { id: 'workspace-startup-messages', type: 'application/json' },
            children: JSON.stringify(startupMessages).replace(/</g, '\\u003c'),
            injectTo: 'head-prepend',
          },
          { tag: 'script', attrs: { src: '/workspace-startup.js' }, injectTo: 'head-prepend' },
        ],
      }
    },
  }
}
