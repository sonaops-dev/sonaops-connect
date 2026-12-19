import { objectValue } from './testSchemaTools'

export interface MappedRequest {
  path: Record<string, string> | string
  method?: string
  query: Record<string, string[]>
  headers: Record<string, string[]>
  body?: unknown
  raw?: unknown
}
export interface MappedResponse {
  status: number
  code: string
  message: string
  data: unknown
  headers?: unknown
}

function parameters(value: unknown) {
  return Object.entries(objectValue(value) ? value : {}).flatMap(([key, values]) =>
    (Array.isArray(values) ? values : [values]).map(
      (value) => [key, String(value)] as [string, string],
    ),
  )
}

export function httpRequest(
  method: string,
  template: string,
  input: Record<string, unknown> | MappedRequest,
) {
  const path = input.path
  const target =
    typeof path === 'string'
      ? path
      : template.replace(/\{([^{}]+)\}/g, (token, key) =>
          objectValue(path) && Object.hasOwn(path, key)
            ? encodeURIComponent(String(path[key]))
            : token,
        )
  const query = new URLSearchParams(parameters(input.query)).toString()
  const lines = [method + ' ' + target + (query ? '?' + query : '')]
  for (const [key, value] of parameters(input.headers)) {
    if (/^x-api-param-/i.test(key)) lines.push(key + ': ' + value.replace(/[\r\n]/g, ' '))
  }
  if (input.body !== undefined)
    lines.push('Content-Type: application/json', '', JSON.stringify(input.body, null, 2))
  if (input.raw) lines.push('', JSON.stringify(input.raw, null, 2))
  return lines.join('\n')
}

export function httpResponse(status: number, body: unknown) {
  return [
    'HTTP ' + status,
    ...(body !== undefined
      ? ['Content-Type: application/json', '', JSON.stringify(body, null, 2)]
      : []),
  ].join('\n')
}

export function publicResponse({ status, code, message, data }: MappedResponse, direct: boolean) {
  if (direct && (code === 'OK' || code === 'UPSTREAM_BUSINESS_ERROR'))
    return httpResponse(status, status === 204 || status === 205 ? undefined : data)
  return httpResponse(status, { code, message, data })
}
