import { onMounted, onUnmounted, ref, watchEffect } from 'vue'
import { request } from './api'

export interface PlatformBrand {
  title: string
  support_email: string
}

const defaultBrand: PlatformBrand = { title: 'Sonaops Open API', support_email: '' }

export function usePlatform(workspaceTitle: string) {
  const platform = ref(defaultBrand)
  watchEffect(() => {
    document.title = workspaceTitle + ' · ' + platform.value.title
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
