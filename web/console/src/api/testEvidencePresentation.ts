import type { TestEvidenceStatus } from '../../../shared/src/api'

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
} as const

export function testEvidenceTone(status: TestEvidenceStatus): 'normal' | 'success' | 'warning' {
  if (status === 'none') return 'normal'
  if (status === 'passed') return 'success'
  return 'warning'
}
