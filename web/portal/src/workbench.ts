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

export function advice(call: UnsuccessfulCall, zh: boolean) {
  switch (call.termination_reason) {
    case 'authentication':
    case 'token_expired':
      return zh
        ? '用该应用的凭证重新获取短期令牌。'
        : 'Get a fresh access token for this application.'
    case 'authorization':
    case 'authorization_revoked':
      return zh
        ? '检查应用状态、API 授权范围和 IP 白名单。'
        : 'Check application status, API access and the IP allowlist.'
    case 'rate_limit':
    case 'concurrency_limit':
      return zh
        ? '降低请求频率或并发数，遵循 Retry-After。'
        : 'Reduce request rate or concurrency and follow Retry-After.'
    case 'business_rejected':
    case 'request_rejected':
      return zh
        ? '对照文档核对必填参数与公开结果码。'
        : 'Check required inputs and the public result code in the API documentation.'
    case 'client_cancelled':
    case 'client_disconnected':
      return zh
        ? '检查客户端超时、取消操作和网络连接。'
        : 'Check client timeouts, cancellations and network connectivity.'
    case 'upload_limit':
    case 'upload_idle':
    case 'upload_incomplete':
      return zh
        ? '核对文件大小、媒体类型和上传是否完成。'
        : 'Check file size, media type and upload completion.'
    default:
      return zh
        ? '核实调用结果后再重试。持续异常请向管理员提供请求 ID。'
        : 'Verify the result before retrying. If this persists, send the request ID to support.'
  }
}
