import { clientExamples } from './clientExamples.ts'
import type { PublicAPI, Schema } from '../../shared/src/api'

function shellWord(value: string) {
  return "'" + value.replaceAll("'", "'\"'\"'") + "'"
}

// Use only the shape of the published contract. Never copy defaults, logged
// requests, credentials or editor input into generated examples.
function placeholder(schema: Schema, budget = { left: 48 }): unknown {
  if (--budget.left < 0) return '…'
  const type = Array.isArray(schema.type) ? schema.type[0] : schema.type
  if (type === 'object') {
    const entries: [string, unknown][] = []
    for (const name of schema.required ?? []) {
      if (budget.left <= 0) break
      const field = schema.properties?.[name]
      if (field) entries.push([name, placeholder(field, budget)])
    }
    return Object.fromEntries(entries)
  }
  if (type === 'array') return schema.items ? [placeholder(schema.items, budget)] : []
  if (type === 'boolean') return false
  if (type === 'number' || type === 'integer') return 1
  if (type === 'null') return null
  return 'VALUE'
}

export function publicRequest(api: PublicAPI) {
  const request = api.public_request
  const path = api.path.replace(/\{([^}]+)\}/g, (_, name) => encodeURIComponent(name.toUpperCase()))
  const query = new URLSearchParams()
  for (const [name, parameter] of Object.entries(request.query ?? {})) {
    if (parameter.required) query.set(name, 'VALUE')
  }
  const target = path + (query.size ? '?' + query : '')
  const headers = Object.entries(request.headers ?? {})
    .filter(([, parameter]) => parameter.required)
    .map(([name]) => name + ': VALUE')
  if (api.websocket_policy) {
    return {
      ...clientExamples(
        target,
        headers,
        api.method,
        JSON.stringify(placeholder(api.websocket_policy.client_message)),
        false,
        true,
      ),
      command: '',
      http: '',
    }
  }

  const streaming = api.public_response.mode !== 'single'
  const accept =
    api.public_response.mode === 'records'
      ? 'application/x-ndjson'
      : streaming
        ? 'text/event-stream'
        : api.public_response.raw?.media_types.join(', ') || 'application/json'
  headers.unshift('Accept: ' + accept)
  if (api.call_policy?.idempotency) headers.push('Idempotency-Key: ORIGINAL_KEY')
  if (api.task?.role === 'submit' && api.task.file_input === 'raw_sha256_atomic')
    headers.push('Content-Digest: sha-256=:BASE64_SHA256:')
  let body = ''
  let payload = ''
  if (request.raw) {
    const type = request.raw.media_types[0]
    const boundary = type === 'multipart/form-data' ? '; boundary=EXACT_BODY_BOUNDARY' : ''
    headers.push('Content-Type: ' + type + boundary)
    body = '<body.bin>'
    payload = '--data-binary @body.bin'
  } else if (request.format === 'json') {
    headers.push('Content-Type: application/json')
    const sample = request.body ? placeholder(request.body) : {}
    body = JSON.stringify(sample, null, 2)
    payload = '--data-raw ' + shellWord(JSON.stringify(sample))
  }
  const command = [
    'curl --disable --fail-with-body --globoff' +
      (streaming ? ' --no-buffer' : '') +
      ' --request ' +
      shellWord(api.method),
    '--url "$API_ORIGIN"' + shellWord(target),
    '--header @-',
    ...headers
      .filter(
        (header) => !header.startsWith('Idempotency-Key:') && !header.startsWith('Content-Digest:'),
      )
      .map((header) => '--header ' + shellWord(header)),
    ...(api.call_policy?.idempotency ? ['--header "Idempotency-Key: ${IDEMPOTENCY_KEY:?}"'] : []),
    ...(headers.some((header) => header.startsWith('Content-Digest:'))
      ? [
          '--header "Content-Digest: sha-256=:$(openssl dgst -sha256 -binary body.bin | openssl base64 -A):"',
        ]
      : []),
    ...(payload ? [payload] : []),
  ].join(' \\\n  ')
  return {
    ...clientExamples(target, headers, api.method, body, !!request.raw),
    command: `printf 'Authorization: Bearer %s\\n' "$ACCESS_TOKEN" |\n  ${command}`,
    http: [
      api.method + ' ' + target + ' HTTP/1.1',
      'Host: <API_HOST>',
      'Authorization: Bearer <ACCESS_TOKEN>',
      ...headers,
      '',
      body,
    ].join('\r\n'),
  }
}
