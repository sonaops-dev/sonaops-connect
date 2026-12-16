import { locale, t } from './locale'
import type { MessageKey } from './locale'

const problemMessages = new Map<string, MessageKey>([
  ['DEVELOPER_ACCOUNT_CONFLICT', 'errors.developerAccountConflict'],
  ['DEVELOPER_INPUT_INVALID', 'errors.developerInputInvalid'],
  ['IDENTITY_UNAVAILABLE', 'errors.identityUnavailable'],
])

export class APIError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code?: string,
  ) {
    super(message)
  }
}

export async function request<T>(path: string, method = 'GET', data?: unknown): Promise<T> {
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
    body: data === undefined ? undefined : JSON.stringify(data),
  })
  if (!response.ok) {
    const value = await response.json().catch(() => null)
    throw new APIError(response.status, value?.message || 'common.requestFailed', value?.code)
  }
  return (response.status === 204 ? undefined : await response.json()) as T
}

export function message(error: unknown) {
  if (error instanceof APIError && error.code) return problemMessages.get(error.code) || error.message
  return error instanceof Error ? error.message : 'common.requestFailed'
}

const localizedErrors = new Set<string>(['common.sessionExpired', 'common.requestFailed', ...problemMessages.values()])

export function uiMessage(error: string) {
  return localizedErrors.has(error) ? t(error as MessageKey) : error
}

export function timestamp(value?: string) {
  return value ? new Date(value).toLocaleString(locale.value, { hour12: false }) : '—'
}

export interface Session {
  id: string
  email: string
  role: string
  developer_id?: string
}

export interface Application {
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
  type: SchemaType | [SchemaType, 'null']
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

export interface RequestSpec {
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
  upstream_status: number
  business?: Predicate
}

export interface APIIdentity {
  id?: string
  name: string
  description?: string
  group_id: string
  group?: string
  upstream_id?: string
  upstream?: string
  method: string
  path: string
}

export interface PublicAPI extends APIIdentity {
  stream_policy?: Pick<StreamPolicy, 'kind'|'completion_event'|'error_event'|'resume'>
  public_request: RequestSpec
  public_response: { mode: 'single' | 'events'; format: 'json' | 'sse'; status: number; schema?: Schema; events?: Record<string, {schema: Schema}> }
  error_responses: PublicError[]
}

export interface StreamPolicy {
  kind: 'finite' | 'subscription'
  completion_event?: string
  error_event?: string
  resume: 'none'
  first_event_timeout_ms: number
  idle_timeout_ms: number
  heartbeat_interval_ms: number
  max_duration_ms: number
  max_event_bytes: number
  max_events: number
  max_bytes: number
}

export interface TestEvidence {
  id: string
  api_revision_id: string
  upstream_revision_id: string
  api_digest?: string
  upstream_revision?: string
  compiler_digest: string
  policy_digest: string
  created_at: string
  mode: string
  passed: boolean
}

export interface APIRoute extends APIIdentity {
  test_evidence?: TestEvidence | null
  key?: string
  revision?: string
  group_key?: string
  upstream_id: string
  upstream_revision?: string
  upstream_method: string
  upstream_path: string
  timeout_ms: number
  rate_per_minute: number
  public_request: RequestSpec
  upstream_request: RequestSpec
  bindings: { target: string; source: Source }[]
  public_response: { mode: 'single' | 'events'; format: 'json' | 'sse'; status: number; schema?: Schema; mapping?: Projection; events?: Record<string, {from: string; schema: Schema; mapping: Projection}> }
  stream_policy?: StreamPolicy
  generation?: number
  publication_status?: 'draft' | 'published' | 'unpublished_changes'
  validation_error?: string
  outcome: { success_statuses: number[]; success?: Predicate; errors: ErrorRule[] }
  enabled?: boolean
  published?: boolean
}

export interface Overview {
  developers?: number
  applications: number
  apis: number
  calls: number
  errors: number
  active_version?: number | null
}

export interface CallLog {
  request_id: string
  app_id: string
  api_id: string
  method: string
  status: number
  code: string
  latency_ms: number
  occurred_at: string
}
