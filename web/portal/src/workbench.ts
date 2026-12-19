import { t } from '../../shared/src/locale'
import type { CallLog, PublicAPI } from '../../shared/src/api'
import type { Rank, Traffic } from '../../shared/src/overview'

export interface WorkbenchApplication {
  id: string
  name: string
  enabled: boolean
  has_credentials: boolean
  apis: number
  api_ids: string[]
  total: number
  success: number
  first_success_at: string | null
  last_call_at: string | null
}

export type UnsuccessfulCall = Pick<
  CallLog,
  | 'request_id'
  | 'api_id'
  | 'api_name'
  | 'method'
  | 'occurred_at'
  | 'status'
  | 'code'
  | 'outcome'
  | 'termination_reason'
> & {
  application_id: string
  application_name: string
  category: 'rejected' | 'canceled' | 'errors'
}

export interface Workbench extends Traffic {
  apis: number
  applications: WorkbenchApplication[]
  first_success_at: string | null
  top_apis: Rank[]
  recent_failures: UnsuccessfulCall[]
  unavailable: string[]
}

export type PublishedAPI = PublicAPI & { id: string }
export function priority(api: PublishedAPI) {
  if (api.websocket_policy) return 4
  if (api.method !== 'GET' && api.method !== 'HEAD') return 3
  if (api.public_response.mode !== 'single') return 2
  return api.path.includes('{') || api.public_request.query ? 1 : 0
}

export function advice(call: UnsuccessfulCall) {
  switch (call.termination_reason) {
    case 'authentication':
    case 'token_expired':
      return t('overviewPortal.advice.authentication')
    case 'authorization':
    case 'authorization_revoked':
      return t('overviewPortal.advice.authorization')
    case 'rate_limit':
    case 'concurrency_limit':
      return t('overviewPortal.advice.rateLimit')
    case 'business_rejected':
    case 'request_rejected':
      return t('overviewPortal.advice.requestRejected')
    case 'client_cancelled':
    case 'client_disconnected':
      return t('overviewPortal.advice.clientDisconnected')
    case 'upload_limit':
    case 'upload_idle':
    case 'upload_incomplete':
      return t('overviewPortal.advice.uploadRejected')
    default:
      return t('overviewPortal.advice.generic')
  }
}
