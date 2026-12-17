import { onMounted, onUnmounted, ref, watchEffect } from 'vue'
import { request } from './api'
import { t } from './locale'

export interface PlatformBrand {
  title: string
  support_email: string
}

const defaultBrand: PlatformBrand = { title: 'Sonaops Connect', support_email: '' }

export function usePlatform(
  workspaceTitle: 'common.adminConsole' | 'common.developerPortal',
  pageTitle: () => string,
) {
  const platform = ref(defaultBrand)
  watchEffect(() => {
    document.title = [pageTitle(), t(workspaceTitle), platform.value.title]
      .filter(Boolean)
      .join(' · ')
  })
  async function refreshPlatform() {
    try {
      platform.value = await request<PlatformBrand>('/platform')
    } catch {
      // Keep the last readable brand if the platform is temporarily unreachable.
    }
  }
  onMounted(() => {
    void refreshPlatform()
    window.addEventListener('focus', refreshPlatform)
  })
  onUnmounted(() => window.removeEventListener('focus', refreshPlatform))
  return { platform, refreshPlatform }
}
