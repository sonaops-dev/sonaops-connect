import { onScopeDispose, ref, shallowRef, watch, type ComputedRef } from 'vue'
import { message } from '../../shared/src/api'
import type { ServiceProbe } from './consoleAPI'
import { managementRequest } from './managementAPI'

export function useServiceProbe(serviceID: ComputedRef<string>, refresh: () => Promise<void>) {
  const evidence = shallowRef<{ result: ServiceProbe; testedAt: string }>()
  const busy = ref(false)
  const error = ref('')
  let sequence = 0
  let disposed = false

  function reset() {
    sequence++
    evidence.value = undefined
    error.value = ''
    busy.value = false
  }
  watch(serviceID, reset, { flush: 'sync' })
  onScopeDispose(() => {
    disposed = true
    sequence++
  })

  async function test(id: string) {
    if (disposed || id !== serviceID.value || busy.value) return
    reset()
    const request = sequence
    busy.value = true
    try {
      const result = await managementRequest('post', '/services/{id}/test', {
        path: { id },
        body: {},
      })
      if (request !== sequence) return
      evidence.value = { result, testedAt: new Date().toISOString() }
      await refresh()
    } catch (cause) {
      if (request === sequence) error.value = message(cause)
    } finally {
      if (request === sequence) busy.value = false
    }
  }

  return { evidence, busy, error, test }
}
