import type { Parameter, PublicAPI, RequestSpec, Schema } from '../../shared/src/api'

// Description text is documentation. Constraints, defaults and enum values remain
// part of the executable contract, including arbitrary JSON values inside enums.
function contractSchema(schema: Schema): Schema
function contractSchema(schema: Schema | undefined): Schema | undefined
function contractSchema(schema: Schema | undefined): Schema | undefined {
  if (!schema) return undefined
  const { description: _description, properties, items, required, enum: choices, ...rest } = schema
  return {
    ...rest,
    ...(required && { required: [...required].sort() }),
    ...(choices && {
      enum: [...choices].sort((left, right) =>
        (JSON.stringify(sorted(left)) ?? '').localeCompare(JSON.stringify(sorted(right)) ?? ''),
      ),
    }),
    ...(properties && {
      properties: Object.fromEntries(
        Object.entries(properties).map(([key, value]) => [key, contractSchema(value)]),
      ),
    }),
    ...(items && { items: contractSchema(items) }),
  }
}
function parameters(fields: Record<string, Parameter> | undefined) {
  return (
    fields &&
    Object.fromEntries(
      Object.entries(fields).map(([key, value]) => [
        key,
        { ...value, schema: contractSchema(value.schema) },
      ]),
    )
  )
}
function requestContract(request: RequestSpec) {
  return {
    ...request,
    path: parameters(request.path),
    query: parameters(request.query),
    headers: parameters(request.headers),
    body: contractSchema(request.body),
  }
}
function sorted(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(sorted)
  if (value && typeof value === 'object')
    return Object.fromEntries(
      Object.entries(value)
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([key, item]) => [key, sorted(item)]),
    )
  return value
}
export function debugContract(api: PublicAPI): string {
  const response = api.public_response
  return JSON.stringify(
    sorted({
      request_mode: api.request_mode,
      response_mode: api.response_mode,
      success_statuses: api.success_statuses,
      error_statuses: api.error_statuses,
      method: api.method,
      path: api.path,
      request: requestContract(api.public_request),
      response: {
        ...response,
        schema: contractSchema(response.schema),
        events:
          response.events &&
          Object.fromEntries(
            Object.entries(response.events).map(([key, event]) => [
              key,
              { ...event, schema: contractSchema(event.schema) },
            ]),
          ),
      },
      errors: api.error_responses,
      call: api.call_policy,
      task: api.task,
      transfer: api.transfer_policy,
      stream: api.stream_policy,
      websocket: api.websocket_policy,
    }),
  )
}
