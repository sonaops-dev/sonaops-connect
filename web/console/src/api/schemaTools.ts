import type { Schema } from '../../../shared/src/api'

export class SchemaValidationError extends Error {
  constructor(
    readonly key:
      | 'schemaEditor.invalidOrUnsupportedDefinition'
      | 'schemaEditor.invalidShapeOrStructureLimitExceeded',
    readonly values: Record<string, string>,
  ) {
    super(key)
  }
}

export function sample(node: Schema): unknown {
  if (node.default !== undefined) return node.default
  if (node.enum?.length) return node.enum[0]
  if (node.reference) return '<' + node.reference.key + '>'
  switch (Array.isArray(node.type) ? node.type[0] : node.type) {
    case 'object':
      return Object.fromEntries(
        Object.entries(node.properties ?? {}).map(([name, item]) => [name, sample(item)]),
      )
    case 'array':
      return node.items && node.maxItems !== 0 ? [sample(node.items)] : []
    case 'integer':
    case 'number':
      return node.minimum ?? Math.min(1, node.maximum ?? 1)
    case 'boolean':
      return true
    case 'string':
      return node.format === 'date-time'
        ? '2026-01-01T00:00:00Z'
        : 'example'.slice(0, node.maxLength)
    default:
      return null
  }
}

function record(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

export function parseSchema(text: string): Schema {
  const root: unknown = JSON.parse(text)
  let count = 0
  function check(node: unknown, path: string, depth: number): void {
    const fail = (key: string) => {
      throw new SchemaValidationError('schemaEditor.invalidOrUnsupportedDefinition', { path, key })
    }
    if (!record(node) || depth > 8 || ++count > 256)
      throw new SchemaValidationError('schemaEditor.invalidShapeOrStructureLimitExceeded', { path })
    if ('reference' in node) {
      const ref = node.reference
      if (
        Object.keys(node).length !== 1 ||
        !record(ref) ||
        Object.keys(ref).length !== 2 ||
        typeof ref.key !== 'string' ||
        !ref.key ||
        typeof ref.revision !== 'string' ||
        !/^sha256:[0-9a-f]{64}$/.test(ref.revision)
      )
        fail('reference')
      return
    }
    const kind = Array.isArray(node.type) ? node.type[0] : node.type
    if (
      typeof kind !== 'string' ||
      !['string', 'integer', 'number', 'boolean', 'null', 'object', 'array'].includes(kind) ||
      (Array.isArray(node.type) &&
        (node.type.length !== 2 || node.type[1] !== 'null' || kind === 'null'))
    )
      fail('type')
    if (kind === 'array') check(node.items, path + '[]', depth + 1)
    for (const [key, v] of Object.entries(node)) {
      if (key === 'type' || key === 'default' || (key === 'description' && typeof v === 'string'))
        continue
      if (kind === 'object') {
        if (key === 'additionalProperties' && v === false) continue
        if (key === 'properties' && record(v) && Object.keys(v).length <= 64) {
          for (const [k, child] of Object.entries(v)) check(child, path + '.' + k, depth + 1)
          continue
        }
        if (
          key === 'required' &&
          Array.isArray(v) &&
          new Set(v).size === v.length &&
          v.every(
            (name) =>
              typeof name === 'string' &&
              record(node.properties) &&
              Object.hasOwn(node.properties, name),
          )
        )
          continue
      }
      if (kind === 'array' && key === 'items') continue
      if (kind === 'string' && key === 'format' && typeof v === 'string') continue
      if (
        ((kind === 'string' && ['minLength', 'maxLength'].includes(key)) ||
          (kind === 'array' && ['minItems', 'maxItems'].includes(key))) &&
        typeof v === 'number' &&
        Number.isSafeInteger(v) &&
        v >= 0
      )
        continue
      if (
        (kind === 'integer' || kind === 'number') &&
        ['minimum', 'maximum'].includes(key) &&
        typeof v === 'number' &&
        Number.isFinite(v)
      )
        continue
      if (
        kind !== 'array' &&
        kind !== 'object' &&
        key === 'enum' &&
        Array.isArray(v) &&
        v.length <= 64
      )
        continue
      fail(key)
    }
  }
  check(root, '$', 0)
  return root as Schema
}
