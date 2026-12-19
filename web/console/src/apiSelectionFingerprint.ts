import type { APIRoute } from '../../shared/src/api'

export function apiSelectionFingerprint(api: APIRoute | undefined) {
  return api
    ? JSON.stringify([
        api.id,
        api.name,
        api.method,
        api.path,
        api.product_id,
        api.group_id,
        api.published_product_id,
        api.published_group_id,
        api.service_id,
        api.revision,
      ])
    : ''
}
