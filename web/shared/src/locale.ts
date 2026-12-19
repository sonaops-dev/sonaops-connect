import { computed, watch, createApp, type Component } from 'vue'
import { createI18n } from 'petite-vue-i18n'
import enUS from '@arco-design/web-vue/es/locale/lang/en-us'
import zhCN from '@arco-design/web-vue/es/locale/lang/zh-cn'
import type { messages } from './locales'

export type Locale = keyof typeof messages
export type MessageKey = keyof (typeof messages)['en']

const loaders = {
  en: () => import('./locales/en'),
  'zh-CN': () => import('./locales/zh-CN'),
} satisfies Record<Locale, () => Promise<{ default: Record<MessageKey, string> }>>
const supported = (value: string): value is Locale => Object.hasOwn(loaders, value)
const i18n = createI18n({
  legacy: false,
  globalInjection: false,
  locale: 'en' as Locale,
  fallbackLocale: 'en',
  messages: {} as Partial<typeof messages>,
})
export const { locale } = i18n.global
const arcoLocales = { en: enUS, 'zh-CN': zhCN }
export const arcoLocale = computed(() => arcoLocales[locale.value])

export function t(key: MessageKey, values?: Record<string, string | number>, plural?: number) {
  if (plural !== undefined) return i18n.global.t(key, values ?? {}, plural)
  return values ? i18n.global.t(key, values) : i18n.global.t(key)
}

async function loadMessages(language: Locale) {
  const { default: copy } = await loaders[language]()
  i18n.global.setLocaleMessage(language, copy)
}

export async function mountWorkspace(root: Component) {
  try {
    await initializeLocale()
    createApp(root).use(i18n).mount('#app')
  } catch {
    window.dispatchEvent(new Event('workspace-startup-failed'))
  }
}

async function initializeLocale() {
  const language = document.documentElement.lang
  const selected = supported(language) ? language : 'en'
  await loadMessages(selected)
  locale.value = selected
  watch(
    locale,
    (value) => {
      document.documentElement.lang = value
    },
    { immediate: true },
  )
}

export async function setLocale(value: string) {
  if (!supported(value)) return
  await loadMessages(value)
  locale.value = value
  document.cookie =
    document.documentElement.dataset.localeCookie +
    '=' +
    value +
    '; Path=/; Max-Age=31536000; SameSite=Lax' +
    (location.protocol === 'https:' ? '; Secure' : '')
}
