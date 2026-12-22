import { locale, t } from './locale'
import type { MessageKey } from './locale'
import type {
  APIPublicationStatus,
  RecordedTestEvidenceStatus,
} from './managementContracts.generated'

const problemMessages = new Map<string, MessageKey>([
  ['API_COPY_PATH_CONFLICT', 'workspace.copyPathConflict'],
  ['API_COPY_RECOVERY_UNAVAILABLE', 'workspace.copyRecoveryUnavailable'],
  ['API_COPY_SCHEMA_REVIEW_REQUIRED', 'workspace.copySchemaReviewRequired'],
  ['API_COPY_SCHEMA_UNAVAILABLE', 'workspace.copySchemaUnavailable'],
  ['API_COPY_SOURCE_CHANGED', 'workspace.copySourceChanged'],
  ['API_REPLACEMENT_UNAVAILABLE', 'apiVersion.replacementUnavailable'],
  ['API_TASK_DEPENDENCY_DEPRECATION', 'apiVersion.taskDependencyDeprecation'],
  ['API_TASK_DEPENDENCY_RETIREMENT', 'apiVersion.taskDependencyRetirement'],
  ['DEVELOPER_ACCOUNT_CONFLICT', 'errors.developerAccountConflict'],
  ['DEVELOPER_INPUT_INVALID', 'errors.developerInputInvalid'],
  ['IDENTITY_UNAVAILABLE', 'errors.identityUnavailable'],
])

export class APIError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code?: string,
    readonly details?: unknown,
  ) {
    super(message)
  }
}

export async function request<T>(path: string, method = 'GET', data?: unknown): Promise<T> {
  const response = await requestResponse(path, method, data)
  return (response.status === 204 ? undefined : await response.json()) as T
}

export async function requestResponse(
  path: string,
  method = 'GET',
  data?: unknown,
): Promise<Response> {
  const response = await fetch(path, {
    method,
    credentials: 'same-origin',
    redirect: 'error',
    headers:
      data === undefined
        ? { Accept: 'application/json' }
        : {
            Accept: 'application/json',
            'Content-Type': 'application/json',
          },
    body: data === undefined ? undefined : data instanceof File ? data : JSON.stringify(data),
  })
  if (!response.ok) {
    const value = await response.json().catch(() => null)
    throw new APIError(
      response.status,
      value?.message || 'common.requestFailed',
      value?.code,
      value,
    )
  }
  return response
}

export function message(error: unknown) {
  if (error instanceof Error && error.message.startsWith('raw.'))
    return t(error.message as MessageKey)
  if (error instanceof APIError && error.code)
    return problemMessages.get(error.code) || error.message
  return error instanceof Error ? error.message : 'common.requestFailed'
}

const localizedErrors = new Set<string>([
  'common.sessionExpired',
  'common.requestFailed',
  ...problemMessages.values(),
])

export function uiMessage(error: string) {
  return localizedErrors.has(error) ? t(error as MessageKey) : error
}

export function timestamp(value?: string) {
  return value
    ? new Date(value).toLocaleString(locale.value, { timeZone: 'UTC', hourCycle: 'h23' }) + ' UTC'
    : '-'
}

export interface Session {
  scopes?: string[]
  permissions?: { scope: string; resource_kind: string; resource_id: string }[]
  id: string
  email: string
  role: string
  developer_id?: string
}

export interface GovernanceLimits {
  application_rate_per_minute?: number
  api_rate_per_minute?: number
  service_rate_per_minute?: number
  instance_rate_per_minute?: number
  rate_per_minute?: number
  timeout_ms?: number
  max_streams_per_application?: number
  max_streams_per_api?: number
  max_streams_per_service?: number
  max_streams_per_instance?: number
  max_stream_bytes?: number
  max_stream_duration_ms?: number
}
export interface EffectiveGovernance {
  limits: Required<GovernanceLimits>
  sources: Record<string, 'platform' | 'service' | 'api' | 'application'>
}
export interface CallPolicy {
  public_semantics: 'safe' | 'idempotent' | 'write'
  service_semantics: 'safe' | 'idempotent' | 'write'
  idempotency?: { required: true; retention_seconds: number; result_path?: string }
  retry?: { max_attempts: number; backoff_ms: number; budget_ms: number }
}
export interface Application {
  governance?: GovernanceLimits
  id: string
  developer_id: string
  name: string
  description: string
  enabled: boolean
  ip_allowlist: string[]
  api_ids: string[]
  created_at: string
}

export type SchemaType = 'string' | 'integer' | 'number' | 'boolean' | 'object' | 'array' | 'null'

export interface Schema {
  reference?: { key: string; revision: string }
  type?: SchemaType | [SchemaType, 'null']
  properties?: Record<string, Schema>
  required?: string[]
  items?: Schema
  minimum?: number
  maximum?: number
  minLength?: number
  maxLength?: number
  minItems?: number
  maxItems?: number
  format?: string
  enum?: unknown[]
  description?: string
  default?: unknown
  additionalProperties?: false
}

export interface Parameter {
  schema: Schema
  required?: boolean
  default?: unknown
}

export interface RawBodySpec {
  media_types: string[]
  max_bytes: number
  filename?: string
}
export interface TransferPolicy {
  max_duration_ms: number
  idle_timeout_ms: number
  write_timeout_ms: number
}
export interface RawSample {
  content_type: string
  base64: string
}

export interface RequestSpec {
  raw?: RawBodySpec
  format: 'none' | 'json' | 'raw'
  path?: Record<string, Parameter>
  query?: Record<string, Parameter>
  headers?: Record<string, Parameter>
  body?: Schema
  body_required?: boolean
}

export interface Conversion {
  kind: 'string' | 'integer' | 'number' | 'boolean' | 'date' | 'enum' | 'mask'
  values?: Record<string, unknown>
}

export interface Expression {
  code: string
  inputs: Record<string, { ref: string; schema: Schema }>
}

export interface Predicate {
  path?: string
  equals?: unknown
  expression?: Expression
}

export interface Source {
  kind: 'public' | 'fixed' | 'context' | 'credential' | 'concat' | 'expression'
  expression?: Expression
  ref?: string
  value?: unknown
  parts?: Source[]
  conversion?: Conversion
}

export interface Projection {
  expression?: Expression
  from?: string
  properties?: Record<string, Projection>
  items?: Projection
  conversion?: Conversion
  when?: Predicate
}

export interface PublicError {
  status: number
  code: string
  message: string
}

export interface ErrorRule extends PublicError {
  service_status: number
  business?: Predicate
}

export interface APIIdentity {
  product_id?: string
  product?: string
  id?: string
  name: string
  description?: string
  group_id: string
  group?: string
  service_id?: string
  service?: string
  method: string
  path: string
}

export type TaskResultMode = 'none' | 'inline' | 'resource'
export type TaskFileInput = 'reference' | 'raw_sha256_atomic'

export interface PublicTaskOperation {
  family: string
  version: string
  role: 'submit' | 'status' | 'lookup' | 'cancel' | 'result' | 'events'
  result_mode: TaskResultMode
  retry_after_seconds: number
  status_retention_seconds: number
  result_retention_seconds?: number
  file_input?: TaskFileInput
}

export interface TaskOperation extends PublicTaskOperation {
  base_path: string
}

export interface PublicConsumerVersion {
  family_id: string
  version: string
  state: 'active' | 'deprecated' | 'retired'
  deprecated_at?: string
  sunset_at?: string
  migration_guide?: string
  replacement_api_id?: string
}

export interface ConsumerVersion extends Omit<PublicConsumerVersion, 'replacement_api_id'> {
  replacement_version?: string
  drain_evidence?: string
}

export type BodyMode = 'passthrough' | 'validate' | 'transform'
export interface PublicAPI extends APIIdentity {
  product_id: string
  product: string
  success_statuses?: number[]
  error_statuses?: number[]
  websocket_policy?: PublicWebSocketPolicy
  consumer_version?: PublicConsumerVersion
  call_policy?: {
    semantics: string
    idempotency?: { required: boolean; retention_seconds: number; result_path?: string }
  }
  task?: PublicTaskOperation
  transfer_policy?: TransferPolicy
  stream_policy?: Pick<
    StreamPolicy,
    | 'kind'
    | 'completion_event'
    | 'error_event'
    | 'resume'
    | 'cursor_retention_seconds'
    | 'completion'
    | 'terminal_field'
    | 'terminal_value'
    | 'emit_error_record'
  >
  request_mode: BodyMode
  response_mode: BodyMode
  public_request: RequestSpec
  public_response: {
    mode: 'single' | 'events' | 'records' | 'session'
    format: 'json' | 'sse' | 'raw' | 'ndjson' | 'websocket'
    raw?: RawBodySpec
    status: number
    schema?: Schema
    events?: Record<string, { schema: Schema }>
  }
  error_responses: PublicError[]
}

export interface WebSocketLimits {
  allowed_origins?: string[]
  max_message_bytes: number
  max_messages: number
  max_bytes: number
  max_duration_ms: number
  idle_timeout_ms: number
  heartbeat_interval_ms: number
  write_timeout_ms: number
}

export interface PublicWebSocketPolicy extends WebSocketLimits {
  client_message: Schema
  server_message: Schema
}

export interface WebSocketMessage {
  input: Schema
  output: Schema
  mapping: Projection
}

export interface WebSocketPolicy extends WebSocketLimits {
  client_to_service: WebSocketMessage
  service_to_client: WebSocketMessage
}

export interface StreamPolicy {
  kind: 'finite' | 'subscription'
  completion_event?: string
  error_event?: string
  resume: 'none' | 'service_cursor'
  cursor_retention_seconds?: number
  completion?: 'eof' | 'record'
  terminal_field?: string
  terminal_value?: string
  emit_error_record?: boolean
  first_event_timeout_ms: number
  idle_timeout_ms: number
  heartbeat_interval_ms: number
  max_duration_ms: number
  max_event_bytes: number
  max_events: number
  max_bytes: number
}

export interface TestEvidence {
  status: RecordedTestEvidenceStatus
  service_target: 'applied' | 'pending'
  service_digest: string
  asserted: boolean
  successful_case: boolean
  case_key?: string
  change_set_id?: string
  id: string
  api_revision_id: string
  service_revision_id: string
  api_digest: string
  compiler_digest: string
  policy_digest: string
  created_at: string
  mode: string
  passed: boolean
}

export interface APIRoute extends APIIdentity {
  websocket_policy?: WebSocketPolicy
  consumer_version?: ConsumerVersion
  task?: TaskOperation
  transfer_policy?: TransferPolicy
  governance?: GovernanceLimits
  call_policy?: CallPolicy
  test_evidence?: TestEvidence | null
  key?: string
  revision?: string
  group_key?: string
  published_product_id?: string
  published_product?: string
  published_group_id?: string
  published_group?: string
  service_id: string
  service_method: string
  service_path: string
  timeout_ms: number
  rate_per_minute: number
  request_mode: BodyMode
  response_mode: BodyMode
  public_request: RequestSpec
  service_request: RequestSpec
  bindings: { target: string; source: Source }[]
  public_response: {
    mode: 'single' | 'events' | 'records' | 'session'
    format: 'json' | 'sse' | 'raw' | 'ndjson' | 'websocket'
    raw?: RawBodySpec
    status: number
    schema?: Schema
    mapping?: Projection
    events?: Record<string, { from: string; schema: Schema; mapping: Projection }>
  }
  stream_policy?: StreamPolicy
  generation?: number
  publication_status?: APIPublicationStatus
  validation_error?: string
  outcome: {
    success_statuses: number[]
    error_statuses?: number[]
    success?: Predicate
    errors: ErrorRule[]
  }
  enabled?: boolean
  published?: boolean
}

export type PublicCompatibility = 'compatible' | 'review_required' | 'unknown' | 'breaking'

export type PublicComparison = {
  classification: PublicCompatibility
  changes: { classification: PublicCompatibility; path: string; reason: string }[]
}

export interface ReviewablePlan {
  id: string
  revision: string
  source?: { signer: string; digest: string; count: number }
  candidates: {
    api_id: string
    source_api_id?: string
    name: string
    definition: APIRoute
    synthetic_cases?: {
      case_key: string
      definition: {
        input: Record<string, unknown>
        expectation: { kind: 'validation_error'; validation: { field: string; message: string } }
      }
    }[]
  }[]
  changed?: {
    id: string
    name: string
    compatibility?: PublicComparison
  }[]
  api_versions?: {
    api_id: string
    name: string
    version: string
    previous_version?: string
    method: string
    path: string
    compatibility?: PublicComparison
  }[]
}

export const callOutcomes = [
  'success',
  'rejected',
  'cancelled',
  'disconnected',
  'revoked',
  'expired',
  'resource_limit',
  'service_failure',
  'dependency_failure',
  'internal_failure',
] as const
export const callReasons = [
  'completed',
  'stream_closed',
  'request_rejected',
  'business_rejected',
  'authentication',
  'authorization',
  'rate_limit',
  'concurrency_limit',
  'client_cancelled',
  'client_disconnected',
  'authorization_revoked',
  'token_expired',
  'evaluation_budget',
  'upload_limit',
  'transfer_budget',
  'stream_budget',
  'lifetime_limit',
  'upload_idle',
  'service_response_limit',
  'invalid_service_response',
  'service_status',
  'service_timeout',
  'service_transport',
  'service_idle',
  'first_event_timeout',
  'stream_incomplete',
  'upload_incomplete',
  'service_unavailable',
  'dependency_unavailable',
  'service_authentication',
  'internal_failure',
] as const
export const callProtocols = ['http', 'stream', 'websocket', 'unmatched'] as const
export const callResultGroups = ['success', 'rejected', 'canceled', 'errors'] as const

export interface CallDiagnostics {
  trace_id: string
  span_id: string
  version_id: number | null
  timing: {
    authentication_us: number | null
    authorization_us: number | null
    admission_us: number | null
    request_mapping_us: number | null
    response_mapping_us: number | null
    downstream_write_us: number | null
    attempts: {
      offset_us: number
      first_byte_us: number | null
      headers_us: number | null
      duration_us: number
      retry_wait_us: number | null
      reused: boolean | null
      status: number | null
      result: 'response' | 'transport_error'
    }[]
  }
}

export interface CallLog {
  diagnostics?: CallDiagnostics
  can_debug: boolean
  cursor: string
  app_name: string
  api_name: string
  api_path: string
  event_count: number
  protocol: (typeof callProtocols)[number]
  response_format: 'json' | 'raw' | 'sse' | 'ndjson' | 'websocket' | 'unmatched'
  result_group: (typeof callResultGroups)[number]
  outcome: (typeof callOutcomes)[number]
  service_observation?: 'success' | 'failure' | 'ignored'
  termination_reason: (typeof callReasons)[number]
  write_outcome_unknown: boolean
  response_bytes: number
  first_event_ms: number
  request_id: string
  app_id: string
  api_id: string
  method: string
  status: number
  code: string
  latency_ms: number
  occurred_at: string
}
