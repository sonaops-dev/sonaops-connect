import { onScopeDispose, ref, shallowRef } from 'vue'
import { message } from '../../../shared/src/api'

type Attempt = {
  current: () => boolean
  startStream: () => AbortSignal
}

export function useApiTestExecution() {
  const busy = ref(false)
  const error = ref('')
  const controller = shallowRef<AbortController>()
  let sequence = 0
  let disposed = false

  function invalidate() {
    sequence++
    controller.value?.abort()
    error.value = ''
  }

  onScopeDispose(() => {
    disposed = true
    invalidate()
  })

  async function run(test: (attempt: Attempt) => Promise<void>) {
    if (disposed || busy.value) return
    const id = ++sequence
    busy.value = true
    error.value = ''
    const current = () => sequence === id
    try {
      await test({
        current,
        startStream() {
          const owner = new AbortController()
          controller.value = owner
          if (!current()) owner.abort()
          return owner.signal
        },
      })
    } catch (cause) {
      if (current()) error.value = message(cause)
    } finally {
      controller.value = undefined
      busy.value = false
    }
  }

  return { busy, error, controller, run, invalidate, alive: () => !disposed }
}
