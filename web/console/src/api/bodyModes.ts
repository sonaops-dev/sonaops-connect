import type { APIRoute, BodyMode } from '../../../shared/src/api'
import { inferPathParameters, matchBindings } from './editor'

export function directRequest(route: APIRoute) {
  return route.request_mode !== 'transform' && route.public_request.format !== 'raw'
}
export function setRequestMode(route: APIRoute, mode: BodyMode) {
  const source = route.public_request
  route.request_mode = mode
  if (mode === 'validate') {
    source.format = 'json'
    source.body ??= { type: 'object', properties: {} }
  }
  if (mode === 'passthrough') delete source.body
  if (directRequest(route)) {
    if (source.format === 'json' && route.call_policy) delete route.call_policy.idempotency
    route.upstream_request = { format: source.format }
    route.bindings = []
  } else if (mode === 'transform') {
    if (source.format === 'json') source.body ??= { type: 'object', properties: {} }
    route.upstream_request = { format: source.format }
    if (source.format === 'json') route.upstream_request.body = { type: 'object', properties: {} }
    inferPathParameters(route)
    matchBindings(route)
  }
}
export function setResponseMode(route: APIRoute, mode: BodyMode) {
  const response = route.public_response
  route.response_mode = mode
  delete response.mapping
  if (mode === 'transform') {
    delete route.outcome.error_statuses
    if (response.schema) response.mapping = { properties: {} }
  } else {
    delete route.outcome.success
    route.outcome.errors = []
    route.outcome.success_statuses = route.outcome.success_statuses.filter((s) => s !== 206)
    if (!route.outcome.success_statuses.length) route.outcome.success_statuses = [200]
    response.status = route.outcome.success_statuses[0]
    if (mode === 'passthrough') delete response.schema
    else response.schema ??= { type: 'object', properties: {} }
  }
}
