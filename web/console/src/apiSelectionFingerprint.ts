import type { APIRoute } from '../../shared/src/api'

export function apiSelectionFingerprint(api: APIRoute | undefined) {
  return api
    ? JSON.stringify([
        api.id,
        api.name,
        api.method,
        api.path,
        api.group_id,
        api.upstream_id,
        api.revision,
      ])
    : ''
}
