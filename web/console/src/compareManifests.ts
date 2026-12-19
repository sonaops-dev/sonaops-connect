import type { MessageKey } from '../../shared/src/locale'
interface PortableAPI {
  key: string
  product: string
  service: string
  group: string
  schemas: string[]
  sections: Record<string, string>
}
export interface Manifest {
  name: string
  digest: string
  apis: PortableAPI[]
  products: Record<string, string>
  groups: Record<string, string>
  schemas: Record<string, string>
}

export function compareManifests(
  a: Manifest,
  b: Manifest,
  t: (key: MessageKey) => string,
  changesOnly: boolean,
  search: string,
) {
  const left = new Map(a.apis.map((api) => [api.key, api])),
    right = new Map(b.apis.map((api) => [api.key, api]))
  const rows = [...new Set([...left.keys(), ...right.keys()])].sort().map((key) => {
    const before = left.get(key),
      after = right.get(key)
    const fields =
      before && after
        ? [...new Set([...Object.keys(before.sections), ...Object.keys(after.sections)])]
            .filter((field) => before.sections[field] !== after.sections[field])
            .sort()
        : []
    const dependencies = (api?: PortableAPI) =>
      api ? [api.product, api.group, api.service, ...api.schemas].join(' · ') : '-'
    const productChanged =
      before &&
      after &&
      (before.product !== after.product || a.products[before.product] !== b.products[after.product])
    const groupChanged =
      before &&
      after &&
      (before.group !== after.group || a.groups[before.group] !== b.groups[after.group])
    const schemaChanged =
      before &&
      after &&
      (JSON.stringify(before.schemas) !== JSON.stringify(after.schemas) ||
        before.schemas.some((k) => a.schemas[k] !== b.schemas[k]))
    const serviceChanged = before && after && before.service !== after.service
    const changes = [
      ...(fields.some((f) =>
        [
          'request_mode',
          'response_mode',
          'public_request',
          'public_response',
          'method',
          'path',
          'consumer_version',
        ].includes(f),
      )
        ? [t('drift.contract')]
        : []),
      ...(fields.some((f) =>
        [
          'governance',
          'rate_per_minute',
          'timeout_ms',
          'call_policy',
          'transfer_policy',
          'stream_policy',
        ].includes(f),
      )
        ? [t('drift.policy')]
        : []),
      ...(fields.some((f) =>
        ['bindings', 'outcome', 'service_request', 'service_method', 'service_path'].includes(f),
      )
        ? [t('drift.mapping')]
        : []),
      ...(serviceChanged ? [t('drift.environment')] : []),
      ...(productChanged ? [t('drift.product')] : []),
      ...(groupChanged ? [t('drift.group')] : []),
      ...(schemaChanged ? [t('drift.schema')] : []),
    ]
    const changed = !!(fields.length || changes.length)
    const label = !before
      ? t('drift.onlyRight')
      : !after
        ? t('drift.onlyLeft')
        : changed
          ? t('drift.changed')
          : t('drift.equal')
    return {
      key,
      fields,
      changes,
      from: dependencies(before),
      to: dependencies(after),
      label,
      changed: changed || !before || !after,
    }
  })
  return {
    equal: a.digest === b.digest,
    total: rows.length,
    changed: rows.filter((r) => r.changed).length,
    rows: rows.filter(
      (r) =>
        (!changesOnly || r.changed) &&
        [r.key, r.from, r.to, ...r.fields]
          .join(' ')
          .toLowerCase()
          .includes(search.trim().toLowerCase()),
    ),
  }
}
