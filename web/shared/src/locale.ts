import { computed, watch } from 'vue'
import { createI18n } from 'petite-vue-i18n'
import enUS from '@arco-design/web-vue/es/locale/lang/en-us'
import zhCN from '@arco-design/web-vue/es/locale/lang/zh-cn'
import en from './locales/en'
import zh from './locales/zh-CN'

export type Locale = 'en' | 'zh-CN'
type Workspace = 'console' | 'portal'
export type MessageKey = keyof typeof en

const supported = (value: string | undefined): value is Locale => value === 'en' || value === 'zh-CN'
const i18n = createI18n<false>({
  globalInjection: false,
  locale: 'en' as Locale,
  fallbackLocale: 'en',
  messages: { en, 'zh-CN': zh },
})
export const { locale } = i18n.global
export const arcoLocale = computed(() => locale.value === 'zh-CN' ? zhCN : enUS)

export function t(key: MessageKey, values?: Record<string, string | number>) {
  return values ? i18n.global.t(key, values) : i18n.global.t(key)
}

let preferenceCookie: string

export function initializeLocale(workspace: Workspace) {
  preferenceCookie = 'sonaops_locale_' + workspace
  const saved = document.cookie.split(/;\s*/)
    .find(cookie => cookie.startsWith(preferenceCookie + '='))?.split('=')[1]
  const preferred = navigator.languages.map(language => language.split('-')[0].toLowerCase())
    .map(language => language === 'zh' ? 'zh-CN' : language)
    .find(supported)
  locale.value = supported(saved) ? saved : preferred ?? 'en'
  watch(locale, value => { document.documentElement.lang = value }, { immediate: true })
  return i18n
}

export function setLocale(value: string) {
  if (!supported(value)) return
  locale.value = value
  document.cookie = preferenceCookie + '=' + value + '; Path=/; Max-Age=31536000; SameSite=Lax' +
    (location.protocol === 'https:' ? '; Secure' : '')
}
