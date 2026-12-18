// Parse only an origin-form example. Never issue a request or import transport credentials.
export function parseHttpExample(text: string, method: string, path: string, headers: string[]) {
  const normalized = text.replace(/\r\n/g, '\n')
  const boundary = normalized.indexOf('\n\n')
  const [line, ...fields] = (boundary < 0 ? normalized : normalized.slice(0, boundary)).split('\n')
  const match = /^([A-Z]+) (\/[^#\s]*)(?: HTTP\/\d(?:\.\d)?)?$/.exec(line)
  if (!match || match[1] !== method) throw new Error('request')
  const [pathname, ...search] = match[2].split('?')
  const segments = pathname.split('/')
  const template = path.split('/')
  if (segments.length !== template.length) throw new Error('path')
  const values = new Map<string, string>()
  for (const [index, token] of template.entries()) {
    const key = /^\{([^{}]+)\}$/.exec(token)?.[1]
    if (key && segments[index]) values.set(key, decodeURIComponent(segments[index]))
    else if (token !== segments[index]) throw new Error('path')
  }
  const query = new URLSearchParams(search.join('?'))
  const selected = new Map<string, string[]>()
  const omitted = new Set<string>()
  for (const field of fields) {
    const colon = field.indexOf(':')
    if (colon <= 0) throw new Error('header')
    const name = field.slice(0, colon).trim().toLowerCase()
    const key = headers.find((k) => k.toLowerCase() === name)
    if (
      !key ||
      !name.startsWith('x-api-param-') ||
      /auth|cookie|secret|token|password|api[-_]?key/.test(name.slice(12))
    ) {
      omitted.add(name)
      continue
    }
    selected.set(key, [...(selected.get(key) ?? []), field.slice(colon + 1).trim()])
  }
  const body = boundary < 0 ? '' : normalized.slice(boundary + 2).trim()
  return {
    omitted: [...omitted],
    sample: {
      path: Object.fromEntries(values),
      query: Object.fromEntries(
        Array.from(new Set(query.keys()), (key) => [key, query.getAll(key)]),
      ),
      headers: Object.fromEntries(selected),
      ...(body ? { body: JSON.parse(body) } : {}),
    },
  }
}
