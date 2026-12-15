export class APIError extends Error {
  constructor(
    readonly status: number,
    message: string,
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
    throw new APIError(response.status, value?.message || 'Request failed (HTTP ' + response.status + ')')
  }
  return (response.status === 204 ? undefined : await response.json()) as T
}

export function message(error: unknown) {
  return error instanceof Error ? error.message : 'Request failed. Try again.'
}

export function timestamp(value?: string) {
  return value ? new Date(value).toLocaleString('en', { hour12: false }) : '—'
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
  created_at: string
}

export interface Field {
  from: string
  to: string
  type?: string
  required?: boolean
}

export interface ErrorRule {
  upstream_status: number
  status: number
  code: string
  message: string
}

export interface APIRoute {
  id?: string
  name: string
  description?: string
  group_id: string
  group?: string
  upstream_id: string
  target?: string
  method: string
  path: string
  upstream_method: string
  upstream_path: string
  timeout_ms: number
  rate_per_minute: number
  request: Field[]
  response: Field[]
  errors: ErrorRule[]
  enabled?: boolean
  published?: boolean
}

export interface Permission {
  application_id: string
  application_name?: string
  api_id: string
  api_name?: string
  state: string
  note: string
  updated_at: string
}

export interface Overview {
  developers?: number
  applications: number
  apis: number
  pending: number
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

export const permissionLabels: Record<string, string> = {
  pending: 'Pending',
  granted: 'Granted',
  rejected: 'Rejected',
  revoked: 'Revoked',
}
