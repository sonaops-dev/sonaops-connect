import { shallowRef } from 'vue'

type Decision = {
  message: string
  secret: boolean
  resolve: (approved: boolean) => void
}

export const pendingDecision = shallowRef<Decision>()

export function confirmDiscard(message: string, secret = false) {
  if (pendingDecision.value) return Promise.resolve(false)
  return new Promise<boolean>((resolve) => {
    pendingDecision.value = { message, secret, resolve }
  })
}

export function finishDecision(approved: boolean) {
  const decision = pendingDecision.value
  pendingDecision.value = undefined
  decision?.resolve(approved)
}
