import type { MessageKey } from '../../shared/src/locale'
import type { ReleaseKind } from '../../shared/src/managementContracts.generated'

export const releaseKindLabels = {
  api: 'versions.changeKindApi',
  bundle: 'versions.changeKindBundle',
  rollback: 'versions.changeKindRollback',
  inbound: 'versions.changeKindInbound',
  service: 'versions.changeKindService',
  policy: 'versions.changeKindPolicy',
  system: 'versions.changeKindSystem',
} as const satisfies Record<ReleaseKind, MessageKey>
