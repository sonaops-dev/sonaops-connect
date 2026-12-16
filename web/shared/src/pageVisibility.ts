import { computed, inject, provide, ref, type InjectionKey, type Ref } from 'vue'
import type { LoadStatus } from './pageData'

export const pageVisibilityKey: InjectionKey<Readonly<Ref<boolean>>> = Symbol('pageVisibility')
export interface PageRefreshContext {
  status: Readonly<Ref<LoadStatus>>
  retry: () => unknown
}
export const pageRefreshKey: InjectionKey<PageRefreshContext> = Symbol('pageRefresh')

export function providePageVisibility(status: Readonly<Ref<LoadStatus>>, retry?: () => unknown) {
  const parentVisible = inject(pageVisibilityKey, ref(true))
  provide(
    pageVisibilityKey,
    computed(() => parentVisible.value && ['ready', 'refreshing', 'stale'].includes(status.value)),
  )
  if (retry) provide(pageRefreshKey, { status, retry })
}
