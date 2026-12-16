import type { CallLog } from './api'

/** Use the gateway terminal result, independently of the committed HTTP status. */
export function callOutcome(call: Pick<CallLog, 'outcome'>): 'success' | 'neutral' | 'failure' {
  if (call.outcome === 'cancelled' || call.outcome === 'disconnected') return 'neutral'
  return call.outcome === 'success' ? 'success' : 'failure'
}
