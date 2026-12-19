import type { APIRoute, Predicate, Projection, Schema } from '../../../shared/src/api'
import { objectValue, sampleValue, schemaKind } from './testSchemaTools'

function setPath(value: unknown, selector: string | undefined, next: unknown): unknown {
  if (selector === undefined || selector === '' || selector === '$') {
    if (value === undefined || JSON.stringify(value) === JSON.stringify(next)) return next
    throw new Error('Conflicting fixture values')
  }
  const [key, ...tail] = selector.split('.')
  if (!/^[-_A-Za-z0-9]{1,80}$/.test(key) || ['__proto__', 'constructor', 'prototype'].includes(key))
    throw new Error('Invalid fixture path')
  if (value !== undefined && !objectValue(value)) throw new Error('Conflicting fixture shape')
  const result = { ...(objectValue(value) ? value : {}) }
  result[key] = setPath(result[key], tail.join('.'), next)
  return result
}

function upstreamValue(
  schema: Schema,
  mapping: Projection,
  budget: { remaining: number },
  override?: { name: string; value: string },
): unknown {
  if (--budget.remaining < 0) throw new Error('Fixture example is too large')
  if (schema.reference || mapping.expression || mapping.when)
    throw new Error('Projection requires a supplied response')
  const kind = schemaKind(schema)
  let value: unknown
  if (kind === 'object') {
    for (const [key, property] of Object.entries(schema.properties ?? {})) {
      if (!schema.required?.includes(key)) continue
      const child = mapping.properties?.[key]
      if (!child) throw new Error('Required projection is unavailable')
      const sample =
        override?.name === key ? override.value : upstreamValue(property, child, budget)
      value = setPath(value, child.from, sample)
    }
    return value ?? {}
  }
  if (kind === 'array') {
    const items = schema.items
    const itemMapping = mapping.items
    if (!items || !itemMapping) throw new Error('Array projection is unavailable')
    const count = Math.min(schema.maxItems ?? 256, Math.max(1, schema.minItems ?? 0))
    return Array.from({ length: count }, () =>
      setPath(undefined, itemMapping.from, upstreamValue(items, itemMapping, budget)),
    )
  }
  value = sampleValue(schema)
  if (mapping.conversion?.kind === 'enum') {
    const option = Object.entries(mapping.conversion.values ?? {}).find(
      ([, mapped]) => JSON.stringify(mapped) === JSON.stringify(value),
    )
    if (!option) throw new Error('Enum projection is unavailable')
    return option[0]
  }
  if (mapping.conversion?.kind === 'mask' && value !== '***')
    throw new Error('Masked projection requires a supplied response')
  return value
}

function applyPredicate(body: unknown, predicate?: Predicate): unknown {
  if (!predicate) return body
  if (predicate.expression || !Object.hasOwn(predicate, 'equals'))
    throw new Error('Business condition requires a supplied response')
  return setPath(body, predicate.path, predicate.equals)
}

export function testFixtureExample(
  route: APIRoute,
  status: number,
  resolve: (schema: Schema) => Schema,
  errorScenario = false,
): { available: boolean; data?: unknown } {
  const response = route.public_response
  if (response.raw || response.mode === 'session') return { available: false }
  const budget = { remaining: 512 }
  try {
    if (route.response_mode !== 'transform' && response.format === 'json') {
      if (status === 204 || status === 205) return { available: true }
      return { available: true, data: response.schema ? sampleValue(resolve(response.schema)) : {} }
    }
    const successStatus =
      response.mode === 'events'
        ? status === 200
        : (route.outcome.success_statuses ?? [200]).includes(status)
    if (errorScenario || !successStatus) {
      const rules = route.outcome.errors?.filter((error) => error.upstream_status === status) ?? []
      const [rule] = rules
      if (response.mode === 'events') return { available: false }
      if (rules.length > 1 || (successStatus && !rule?.business)) return { available: false }
      return { available: true, data: applyPredicate(undefined, rule?.business) }
    }
    if (response.mode === 'events') {
      const events = Object.entries(response.events ?? {})
      const completion = route.stream_policy?.completion_event
      const ordered = [
        ...events.filter(([key]) => key !== completion),
        ...events.filter(([key]) => key === completion),
      ]
      if (!ordered.length) return { available: false }
      return {
        available: true,
        data: ordered.map(([, event]) => ({
          event: event.from,
          data: setPath(
            undefined,
            event.mapping.from,
            upstreamValue(resolve(event.schema), event.mapping, budget),
          ),
        })),
      }
    }
    if (!response.schema || !response.mapping) {
      return { available: true, data: applyPredicate(undefined, route.outcome.success) }
    }
    const schema = resolve(response.schema)
    const terminal =
      response.mode === 'records' && route.stream_policy?.completion === 'record'
        ? {
            name: route.stream_policy.terminal_field ?? '',
            value: route.stream_policy.terminal_value ?? '',
          }
        : undefined
    const data = setPath(
      undefined,
      response.mapping.from,
      upstreamValue(schema, response.mapping, budget, terminal),
    )
    return {
      available: true,
      data: response.mode === 'records' ? [data] : applyPredicate(data, route.outcome.success),
    }
  } catch {
    return { available: false }
  }
}
