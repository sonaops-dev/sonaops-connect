export const firstPublicRoutePrefix = '/api/v1/'

const versionedPrefix = /^\/api\/v[1-9]\d*\//

export function publicRoutePrefix(path: string) {
  return path.match(versionedPrefix)?.[0] ?? firstPublicRoutePrefix
}

export function businessPath(path: string) {
  return path.replace(versionedPrefix, '')
}

// Full-segment api and vN names belong to the managed URL prefix.
export const businessPathPattern = String.raw`(?!(?:[^\/]+\/)*(?:[Aa][Pp][Ii]|[Vv]\d+)(?:\/|$))(?!\/)(?!.*\/\/)(?!.*\/$)\S+`
