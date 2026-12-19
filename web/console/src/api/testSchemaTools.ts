import type { Parameter, RequestSpec, Schema } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { sample } from './schemaTools'

export const locations = ['path', 'query', 'headers'] as const
export type Location = (typeof locations)[number]
export type TestInput = Record<string, unknown>

export function objectValue(value: unknown): value is TestInput {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

export function schemaKind(schema: Schema) {
  return Array.isArray(schema.type) ? schema.type[0] : schema.type
}

export function sampleValue(schema: Schema, budget = { remaining: 512 }): unknown {
  if (budget.remaining-- <= 0) return undefined
  if (schema.default !== undefined || schema.enum?.length) return sample(schema)
  const kind = schemaKind(schema)
  if (kind === 'object') {
    return Object.fromEntries(
      Object.entries(schema.properties ?? {})
        .filter(([key, item]) => schema.required?.includes(key) || item.default !== undefined)
        .map(([key, item]) => [key, sampleValue(item, budget)])
        .filter(([, value]) => value !== undefined),
    )
  }
  if (kind === 'array' && schema.items) {
    const count = Math.min(schema.maxItems ?? 256, Math.max(1, schema.minItems ?? 0))
    const entries: unknown[] = []
    for (let index = 0; index < count; index++) {
      const entry = sampleValue(schema.items, budget)
      if (entry === undefined) return undefined
      entries.push(entry)
    }
    return entries
  }
  if (kind === 'string') {
    const formatted: Record<string, string> = {
      date: '2026-01-01',
      uuid: '00000000-0000-4000-8000-000000000001',
      email: 'name@example.com',
    }
    if (schema.format && formatted[schema.format]) return formatted[schema.format]
    if (schema.format === 'date-time') return sample(schema)
    const text = 'example'.padEnd(schema.minLength ?? 0, 'x')
    return text.slice(0, schema.maxLength)
  }
  if (schema.reference) return undefined
  return sample(schema)
}

export function parseTestInput(text: string): TestInput {
  let value: unknown
  try {
    value = JSON.parse(text)
  } catch {
    throw new Error(t('testWorkbench.invalidJson', { label: t('testWorkbench.publicInput') }))
  }
  if (!objectValue(value)) throw new Error(t('testWorkbench.publicInputMustBeAJsonObject'))
  if (
    Object.keys(value).some((field) => !['path', 'query', 'headers', 'body', 'raw'].includes(field))
  )
    throw new Error(t('testWorkbench.publicInputAcceptsOnlyPathQueryHeadersAnd'))
  for (const location of locations) {
    if (value[location] !== undefined && !objectValue(value[location]))
      fieldError('testRequest.invalidField', location)
  }
  return value
}

export function parameterName(location: Location, fields: TestInput, name: string) {
  return location === 'headers'
    ? (Object.keys(fields).find((key) => key.toLowerCase() === name.toLowerCase()) ?? name)
    : name
}

const wireNumber = /^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?$/

export function fromWireValue(schema: Schema, value: unknown): unknown {
  if (value === undefined) return undefined
  if (schemaKind(schema) === 'array' && schema.items)
    return (Array.isArray(value) ? value : [value]).map((item) =>
      fromWireValue(schema.items!, item),
    )
  if (Array.isArray(value)) {
    if (value.length !== 1) return value
    value = value[0]
  }
  if (typeof value !== 'string') return value
  switch (schemaKind(schema)) {
    case 'integer':
    case 'number':
      return wireNumber.test(value) ? Number(value) : value
    case 'boolean':
      return value === 'true' ? true : value === 'false' ? false : value
    default:
      return value
  }
}

export function toWireValue(location: Location, value: unknown) {
  if (value === undefined) return undefined
  if (Array.isArray(value)) return value.map(String)
  return location === 'path' ? String(value) : [String(value)]
}

function fieldError(
  key: 'testRequest.invalidField' | 'testRequest.missingField',
  path: string,
): never {
  throw new Error(t(key, { field: path }))
}

function equalValue(a: unknown, b: unknown) {
  return JSON.stringify(a) === JSON.stringify(b)
}

function validateValue(schema: Schema, value: unknown, path: string, required: boolean): void {
  if (value === undefined) {
    if (required && schema.default === undefined) fieldError('testRequest.missingField', path)
    return
  }
  if (schema.reference) return
  const kind = schemaKind(schema)
  if (schema.enum?.length && !schema.enum.some((item) => equalValue(item, value)))
    fieldError('testRequest.invalidField', path)
  if (value === null) {
    if (kind !== 'null' && !Array.isArray(schema.type)) fieldError('testRequest.invalidField', path)
    return
  }
  switch (kind) {
    case 'object':
      if (!objectValue(value)) fieldError('testRequest.invalidField', path)
      for (const [key, child] of Object.entries(schema.properties ?? {})) {
        validateValue(
          child,
          Object.hasOwn(value, key) ? value[key] : undefined,
          path + '.' + key,
          !!schema.required?.includes(key),
        )
      }
      for (const key of Object.keys(value)) {
        if (!Object.hasOwn(schema.properties ?? {}, key))
          fieldError('testRequest.invalidField', path + '.' + key)
      }
      break
    case 'array':
      if (
        !Array.isArray(value) ||
        value.length < (schema.minItems ?? 0) ||
        value.length > (schema.maxItems ?? 256)
      )
        fieldError('testRequest.invalidField', path)
      if (schema.items)
        value.forEach((item, index) =>
          validateValue(schema.items!, item, path + '[' + index + ']', true),
        )
      break
    case 'string': {
      if (typeof value !== 'string') fieldError('testRequest.invalidField', path)
      const length = Array.from(value).length
      if (length < (schema.minLength ?? 0) || length > (schema.maxLength ?? 65536))
        fieldError('testRequest.invalidField', path)
      break
    }
    case 'integer':
    case 'number':
      if (
        typeof value !== 'number' ||
        !Number.isFinite(value) ||
        (kind === 'integer' && !Number.isInteger(value)) ||
        value < (schema.minimum ?? -Infinity) ||
        value > (schema.maximum ?? Infinity)
      )
        fieldError('testRequest.invalidField', path)
      break
    case 'boolean':
      if (typeof value !== 'boolean') fieldError('testRequest.invalidField', path)
      break
    case 'null':
      fieldError('testRequest.invalidField', path)
  }
}

function validateParameter(location: Location, name: string, field: Parameter, value: unknown) {
  const path = location + '.' + name
  if (value === undefined && field.required) fieldError('testRequest.missingField', path)
  if (value === undefined) return
  if (location === 'path') {
    if (
      typeof value !== 'string' ||
      !value ||
      value === '.' ||
      value === '..' ||
      /[/\\\r\n\0]/.test(value) ||
      new TextEncoder().encode(value).length > 256
    )
      fieldError('testRequest.invalidField', path)
  } else if (!Array.isArray(value) || !value.every((part) => typeof part === 'string'))
    fieldError('testRequest.invalidField', path)
  validateValue(field.schema, fromWireValue(field.schema, value), path, !!field.required)
}

export function validateTestInput(request: RequestSpec, input: TestInput) {
  for (const location of locations) {
    const values = (input[location] as TestInput | undefined) ?? {}
    if (location !== 'headers') {
      for (const name of Object.keys(values)) {
        if (!Object.hasOwn(request[location] ?? {}, name))
          fieldError('testRequest.invalidField', location + '.' + name)
      }
    }
    for (const [name, field] of Object.entries(request[location] ?? {})) {
      const key = parameterName(location, values, name)
      validateParameter(location, name, field, Object.hasOwn(values, key) ? values[key] : undefined)
    }
  }
  if (request.format === 'json') {
    if (request.body) validateValue(request.body, input.body, 'body', !!request.body_required)
    else if (request.body_required && input.body === undefined)
      fieldError('testRequest.invalidField', 'body')
  } else if (input.body !== undefined) fieldError('testRequest.invalidField', 'body')
  if (request.format !== 'raw' && input.raw !== undefined)
    fieldError('testRequest.invalidField', 'raw')
}

export function fillRequestExample(
  request: RequestSpec,
  input: TestInput,
  requiredOnly = false,
): TestInput {
  const next = { ...input }
  for (const location of locations) {
    const values = { ...(input[location] as TestInput | undefined) }
    for (const [name, field] of Object.entries(request[location] ?? {})) {
      const key = parameterName(location, values, name)
      if (Object.hasOwn(values, key) || field.schema.reference || (requiredOnly && !field.required))
        continue
      const example = field.default ?? sampleValue(field.schema)
      if (example !== undefined) values[key] = toWireValue(location, example)
    }
    if (Object.keys(values).length) next[location] = values
  }
  if (
    request.format === 'json' &&
    !request.body &&
    input.body === undefined &&
    (!requiredOnly || request.body_required)
  )
    next.body = {}
  if (request.format === 'json' && request.body && (!requiredOnly || request.body_required)) {
    const example = fillValueExample(request.body, next.body)
    if (example !== undefined) next.body = example
  }
  return next
}

function fillValueExample(schema: Schema, value: unknown): unknown {
  if (value === undefined) return sampleValue(schema)
  if (schemaKind(schema) === 'object' && objectValue(value)) {
    const filled = { ...value }
    for (const [key, child] of Object.entries(schema.properties ?? {})) {
      if (!schema.required?.includes(key) && !Object.hasOwn(filled, key)) continue
      const childValue = fillValueExample(child, filled[key])
      if (childValue !== undefined) filled[key] = childValue
    }
    return filled
  }
  if (schemaKind(schema) === 'array' && Array.isArray(value) && schema.items)
    return value.map((item) => fillValueExample(schema.items!, item))
  return value
}
