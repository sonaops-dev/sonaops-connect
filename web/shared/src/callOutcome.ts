import type { CallLog } from './api'

/** HTTP status describes the committed response, while code records the terminal outcome. */
export function callOutcome(call: Pick<CallLog, 'code' | 'status'>): 'success' | 'neutral' | 'failure' {
  if (call.code === 'CLIENT_CANCELLED' || call.code === 'STREAM_CLOSED') return 'neutral'
  return call.code === 'OK' && call.status >= 200 && call.status < 400 ? 'success' : 'failure'
}
