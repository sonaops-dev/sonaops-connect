import type { MessageKey } from '../../../shared/src/locale'
import type { TestEvidenceStatus } from '../../../shared/src/managementContracts.generated'

export const testEvidenceLabels = {
  none: 'evidence.untested',
  candidate: 'evidence.candidate',
  compiler_changed: 'evidence.compilerChanged',
  policy_changed: 'evidence.policyChanged',
  api_changed: 'evidence.apiChanged',
  service_changed: 'evidence.serviceChanged',
  pending: 'apiTesting.pendingRecord',
  passed: 'evidence.passed',
  failed: 'evidence.failed',
} as const satisfies Record<TestEvidenceStatus, MessageKey>

export function testEvidenceTone(status: TestEvidenceStatus): 'normal' | 'success' | 'warning' {
  if (status === 'none') return 'normal'
  if (status === 'passed') return 'success'
  return 'warning'
}
