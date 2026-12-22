export const firstPublicRoutePrefix = '/api/v1/'

const versionedPrefix = /^\/api\/v([1-9][0-9]{0,19})\//
const maxMajorVersion = 18446744073709551615n

export function publicRoutePrefix(path: string) {
  return path.match(versionedPrefix)?.[0] ?? firstPublicRoutePrefix
}

export function businessPath(path: string) {
  return path.replace(versionedPrefix, '')
}

const identifier = /^[-_A-Za-z0-9]{1,80}$/
const versionSegment = /^[vV][0-9]+$/
const invalidLiteral = /[\\\u0000\r\n?#%{} \uD800-\uDFFF]/u
const utf8 = new TextEncoder()

export function validBusinessPath(path: string, prefix: string, literal = false) {
  const version = prefix.match(versionedPrefix)
  if (!version || version[0] !== prefix || BigInt(version[1]) > maxMajorVersion) return false
  if (!path || utf8.encode(prefix + path).length > 512) return false
  const segments = path.split('/')
  if (/^api$/i.test(segments[0])) return false

  const parameters = new Set<string>()
  for (const segment of segments) {
    if (versionSegment.test(segment)) return false
    if (!literal && segment.startsWith('{') && segment.endsWith('}')) {
      const name = segment.slice(1, -1)
      if (!identifier.test(name) || parameters.has(name)) return false
      parameters.add(name)
    } else if (
      !identifier.test(segment) &&
      (!segment.includes('.') ||
        segment === '.' ||
        segment === '..' ||
        invalidLiteral.test(segment) ||
        utf8.encode(segment).length > 256)
    ) {
      return false
    }
  }
  return true
}
