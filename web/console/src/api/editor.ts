import type { APIRoute, RequestSpec, Schema } from '../../../shared/src/api'

export function newKey<T>(records: Record<string, T>, base: string) {
  let i = 1
  while (Object.hasOwn(records, base + i)) i++
  return base + i
}

export function rename<T>(records: Record<string, T>, oldName: string, value: string) {
  const name = value.trim()
  if (!name || name === oldName || Object.hasOwn(records, name)) return records
  return Object.fromEntries(
    Object.entries(records).map(([key, entry]) => [key === oldName ? name : key, entry]),
  )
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
    for (const [name, child] of Object.entries(schema.properties ?? {}))
      walk(child, current + '.' + name)
  }
  if (spec.body) walk(spec.body, 'body')
  return paths
}

export function missingUpstreamTargets(spec: RequestSpec, assigned: Set<string>) {
  const missing: string[] = []
  for (const [location, parameters] of [
    ['path', spec.path],
    ['query', spec.query],
    ['header', spec.headers],
  ] as const) {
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
    if (schema.reference) {
      if (required && !hasBinding(field)) missing.push(field)
      return
    }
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

// Infer only undeclared template parameters. Existing declarations and bindings always win.
export function inferPathParameters(route: APIRoute) {
  for (const [template, spec] of [
    [route.path, route.public_request],
    [route.upstream_path, route.upstream_request],
  ] as const) {
    if (
      spec === route.upstream_request &&
      route.request_mode !== 'transform' &&
      route.public_request.format !== 'raw'
    )
      continue
    if (route.inbound_webhook && spec === route.public_request) continue
    for (const match of template.matchAll(/\{([-_A-Za-z0-9]+)\}/g)) {
      spec.path ??= {}
      spec.path[match[1]] ??= { schema: { type: 'string' }, required: true }
    }
  }
}

export function matchBindings(route: APIRoute) {
  const schemaAt = (spec: RequestSpec, field: string): Schema | undefined => {
    const [location, ...parts] = field.split('.')
    if (location !== 'body')
      return spec[location === 'header' ? 'headers' : (location as 'path' | 'query')]?.[parts[0]]
        ?.schema
    let node = spec.body
    for (const part of parts) node = node?.properties?.[part]
    return node
  }
  const publicFields = new Set(requestPaths(route.public_request))
  const existing = new Set(route.bindings.map((binding) => binding.target))
  for (const target of requestPaths(route.upstream_request)) {
    if (!publicFields.has(target) || existing.has(target)) continue
    if (
      JSON.stringify(schemaAt(route.public_request, target)) !==
      JSON.stringify(schemaAt(route.upstream_request, target))
    )
      continue
    route.bindings.push({ target, source: { kind: 'public', ref: target } })
  }
}

function referencesPath(
  source: import('../../../shared/src/api').Source,
  refs: Set<string>,
): boolean {
  return !!(
    (source.kind === 'public' && source.ref && refs.has(source.ref)) ||
    source.parts?.some((part) => referencesPath(part, refs)) ||
    Object.values(source.expression?.inputs ?? {}).some((input) => refs.has(input.ref))
  )
}

export function affectedPaths(route: APIRoute) {
  function stale(template: string, spec: RequestSpec) {
    return Object.keys(spec.path ?? {}).filter((name) => !template.includes('{' + name + '}'))
  }
  const incoming = stale(route.path, route.public_request)
  const outgoing = stale(route.upstream_path, route.upstream_request)
  const refs = new Set(incoming.map((name) => 'path.' + name))
  const targets = new Set(outgoing.map((name) => 'path.' + name))
  return {
    incoming,
    outgoing,
    names: [
      ...incoming.map((name) => 'public.path.' + name),
      ...outgoing.map((name) => 'upstream.path.' + name),
    ],
    bindings: route.bindings.filter(
      (binding) => targets.has(binding.target) || referencesPath(binding.source, refs),
    ),
  }
}

export function removePaths(route: APIRoute, changes: ReturnType<typeof affectedPaths>) {
  for (const name of changes.incoming) delete route.public_request.path?.[name]
  for (const name of changes.outgoing) delete route.upstream_request.path?.[name]
  route.bindings = route.bindings.filter((binding) => !changes.bindings.includes(binding))
}
