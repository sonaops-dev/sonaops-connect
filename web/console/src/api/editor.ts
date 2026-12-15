import type { RequestSpec, Schema } from '../../../shared/src/api'

export function newKey<T>(records: Record<string, T>, base: string) {
  let i = 1
  while (Object.hasOwn(records, base + i)) i++
  return base + i
}

export function rename<T>(records: Record<string, T>, oldName: string, value: string) {
  const name = value.trim()
  if (!name || name === oldName || Object.hasOwn(records, name)) return records
  return Object.fromEntries(Object.entries(records).map(([key, entry]) => [key === oldName ? name : key, entry]))
}
export function requestPaths(spec: RequestSpec) {
  const paths = [
    ...Object.keys(spec.path ?? {}).map((name) => 'path.' + name),
    ...Object.keys(spec.query ?? {}).map((name) => 'query.' + name),
    ...Object.keys(spec.headers ?? {}).map((name) => 'header.' + name),
  ]
  function walk(schema: Schema, current: string) {
    const kind = Array.isArray(schema.type) ? schema.type[0] : schema.type
    if (kind !== 'object') {
      paths.push(current)
      return
    }
    for (const [name, child] of Object.entries(schema.properties ?? {})) walk(child, current + '.' + name)
  }
  if (spec.body) walk(spec.body, 'body')
  return paths
}


export function missingUpstreamTargets(spec: RequestSpec, assigned: Set<string>) {
  const missing: string[] = []
  for (const [location, parameters] of [['path', spec.path], ['query', spec.query], ['header', spec.headers]] as const) {
    for (const [name, parameter] of Object.entries(parameters ?? {})) {
      const field = location + '.' + name
      if (parameter.required && !assigned.has(field)) missing.push(field)
    }
  }
  function hasBinding(field: string) {
    return [...assigned].some((target) => target === field || target.startsWith(field + '.'))
  }
  function walk(schema: Schema, field: string, required: boolean) {
    if (!required && !hasBinding(field)) return
    const kind = Array.isArray(schema.type) ? schema.type[0] : schema.type
    if (kind !== 'object') {
      if (required && !assigned.has(field)) missing.push(field)
      return
    }
    for (const [name, child] of Object.entries(schema.properties ?? {})) {
      const childField = field + '.' + name
      const required = Boolean(schema.required?.includes(name))
      if (required && !hasBinding(childField)) missing.push(childField)
      else walk(child, childField, required)
    }
  }
  if (spec.body) walk(spec.body, 'body', Boolean(spec.body_required))
  return missing
}
