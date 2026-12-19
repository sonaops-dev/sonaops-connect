import type { APIListItem } from './consoleAPI'

export function apiSelectionFingerprint(api: APIListItem | undefined) {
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
        api.generation,
      ])
    : ''
}
