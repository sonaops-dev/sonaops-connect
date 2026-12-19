import { computed, watch } from 'vue'
import { createI18n } from 'petite-vue-i18n'
import enUS from '@arco-design/web-vue/es/locale/lang/en-us'
import zhCN from '@arco-design/web-vue/es/locale/lang/zh-cn'
import { messages } from './locales'

export type Locale = keyof typeof messages
export type MessageKey = keyof (typeof messages)['en']

const supported = (value: string): value is Locale => Object.hasOwn(messages, value)
const i18n = createI18n({
  legacy: false,
  globalInjection: false,
  locale: 'en' as Locale,
  fallbackLocale: 'en',
  messages,
})
export const { locale } = i18n.global
const arcoLocales = { en: enUS, 'zh-CN': zhCN }
export const arcoLocale = computed(() => arcoLocales[locale.value])

export function t(key: MessageKey, values?: Record<string, string | number>, plural?: number) {
  if (plural !== undefined) return i18n.global.t(key, values ?? {}, plural)
  return values ? i18n.global.t(key, values) : i18n.global.t(key)
}

export function initializeLocale() {
  const language = document.documentElement.lang
  if (supported(language)) locale.value = language
  watch(
    locale,
    (value) => {
      document.documentElement.lang = value
    },
    { immediate: true },
  )
  return i18n
}

export function setLocale(value: string) {
  if (!supported(value)) return
  locale.value = value
  document.cookie =
    document.documentElement.dataset.localeCookie +
    '=' +
    value +
    '; Path=/; Max-Age=31536000; SameSite=Lax' +
    (location.protocol === 'https:' ? '; Secure' : '')
}
