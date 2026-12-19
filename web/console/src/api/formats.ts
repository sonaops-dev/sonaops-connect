import { setRequestMode, setResponseMode } from './bodyModes'
import type { APIRoute, RequestSpec, WebSocketMessage } from '../../../shared/src/api'
export function responseMode(route: APIRoute, format: APIRoute['public_response']['format']) {
  if (
    format !== 'json' &&
    format !== 'websocket' &&
    route.request_mode !== 'transform' &&
    route.public_request.format === 'json'
  )
    setRequestMode(route, 'transform')
  route.response_mode = format === 'raw' ? 'passthrough' : 'transform'
  delete route.outcome.error_statuses
  if (format === 'websocket') {
    route.request_mode = 'transform'
    const message = (): WebSocketMessage => ({
      input: { type: 'object', properties: {} },
      output: { type: 'object', properties: {} },
      mapping: { from: '$', properties: {} },
    })
    route.method = 'GET'
    route.upstream_method = 'GET'
    route.public_request = { format: 'none' }
    route.upstream_request = { format: 'none' }
    route.bindings = []
    route.public_response = { mode: 'session', format, status: 101 }
    route.outcome = { success_statuses: [101], errors: [] }
    route.websocket_policy = {
      client_to_upstream: message(),
      upstream_to_client: message(),
      max_message_bytes: 65536,
      max_messages: 10000,
      max_bytes: 16777216,
      max_duration_ms: 300000,
      idle_timeout_ms: 30000,
      heartbeat_interval_ms: 10000,
      write_timeout_ms: 5000,
    }
    delete route.inbound_webhook
    delete route.call_policy
    delete route.task
    delete route.transfer_policy
    delete route.stream_policy
    return
  }
  if (route.websocket_policy) {
    delete route.websocket_policy
    route.outcome.success_statuses = [200]
  }
  if ((format !== 'json' || route.public_request.format === 'raw') && route.call_policy)
    delete route.call_policy.retry
  route.public_response =
    format === 'sse'
      ? { mode: 'events', format: 'sse', status: 200, events: {} }
      : format === 'raw'
        ? {
            mode: 'single',
            format: 'raw',
            status: 200,
            raw: { media_types: ['application/octet-stream'], max_bytes: 16777216 },
          }
        : format === 'ndjson'
          ? {
              mode: 'records',
              format: 'ndjson',
              status: 200,
              schema: { type: 'object', properties: {} },
              mapping: { properties: {} },
            }
          : { mode: 'single', format: 'json', status: 200 }
  route.stream_policy =
    format === 'sse'
      ? {
          kind: 'finite',
          completion_event: 'done',
          error_event: 'stream_error',
          resume: 'none',
          first_event_timeout_ms: 30000,
          idle_timeout_ms: 45000,
          heartbeat_interval_ms: 15000,
          max_duration_ms: 300000,
          max_event_bytes: 262144,
          max_events: 10000,
          max_bytes: 16777216,
        }
      : format === 'ndjson'
        ? {
            kind: 'finite',
            completion:
              route.method === 'GET' && route.upstream_method === 'GET' ? 'eof' : 'record',
            resume: 'none',
            first_event_timeout_ms: 0,
            idle_timeout_ms: 45000,
            heartbeat_interval_ms: 0,
            max_duration_ms: 300000,
            max_event_bytes: 262144,
            max_events: 10000,
            max_bytes: 16777216,
          }
        : undefined
  if (format === 'sse' || format === 'ndjson') {
    route.outcome.success_statuses = [200]
    delete route.outcome.success
  }
  if (format === 'raw') {
    delete route.outcome.success
    for (const rule of route.outcome.errors) delete rule.business
  }
}
export function requestFormat(
  route: APIRoute,
  direction: 'public' | 'upstream',
  format: RequestSpec['format'],
  fromToggle = false,
) {
  const source = direction === 'public' ? route.public_request : route.upstream_request
  const target = direction === 'public' ? route.upstream_request : route.public_request
  const wasRaw = source.format === 'raw'
  source.format = format
  delete source.raw
  if (format === 'raw') {
    delete source.body
    source.raw = { media_types: ['application/octet-stream'], max_bytes: 16777216 }
    source.body_required = true
  } else if (format === 'json') {
    source.body ||= { type: 'object', properties: {} }
    if (fromToggle) source.body_required = true
  } else {
    delete source.body
    delete source.body_required
  }
  if (
    format === 'raw' &&
    route.public_response.format === 'json' &&
    route.response_mode !== 'transform'
  )
    setResponseMode(route, 'transform')
  if (
    format === 'json' &&
    route.public_response.format !== 'json' &&
    route.request_mode !== 'transform'
  )
    route.request_mode = 'transform'
  if (format !== 'raw' && wasRaw) route.request_mode = 'transform'
  if (format !== 'raw' && route.request_mode !== 'transform') {
    if (format === 'json' && route.call_policy) delete route.call_policy.idempotency
    route.public_request.format = format
    route.upstream_request = { format }
    if (format === 'none') {
      delete route.public_request.body
      delete route.public_request.body_required
      route.request_mode = 'passthrough'
    } else if (route.request_mode === 'passthrough') delete route.public_request.body
    return
  }
  if (format === 'raw') {
    route.request_mode = 'passthrough'
    target.format = 'raw'
    target.raw = source.raw
      ? JSON.parse(JSON.stringify(source.raw))
      : { media_types: ['application/octet-stream'], max_bytes: 16777216 }
    target.body_required = source.body_required
    delete target.body
    route.bindings = route.bindings.filter(
      (binding) =>
        !binding.target.startsWith('body') &&
        !(binding.source.kind === 'public' && binding.source.ref?.startsWith('body')),
    )
    if (route.call_policy) {
      delete route.call_policy.retry
      delete route.call_policy.idempotency
    }
  } else if (target.format === 'raw') {
    target.format = 'none'
    delete target.raw
    delete target.body_required
  }
}

export function enableWebhook(route: APIRoute) {
  route.request_mode = 'transform'
  route.response_mode = 'transform'
  route.inbound_webhook = {
    protocol: 'standard_webhooks',
    profile_key: '',
    tolerance_seconds: 300,
    retention_seconds: 86400,
    max_body_bytes: 262144,
  }
  route.method = 'POST'
  route.upstream_method = 'POST'
  if (!route.path.startsWith('/api/webhooks/') || /[{}]/.test(route.path))
    route.path = '/api/webhooks/'
  const previous = route.public_request.body ?? { type: 'object', properties: {} }
  route.public_request = { format: 'json', body_required: true, body: previous }
  const upstream = route.upstream_request.body ?? { type: 'object', properties: {} }
  route.upstream_request = { format: 'json', body_required: true, body: upstream }
  route.bindings = route.bindings.filter((binding) => binding.target.startsWith('body.'))
  route.public_response = { mode: 'single', format: 'json', status: 204 }
  route.outcome = { success_statuses: [204], errors: [] }
  delete route.stream_policy
  delete route.transfer_policy
  delete route.call_policy
  delete route.task
}
