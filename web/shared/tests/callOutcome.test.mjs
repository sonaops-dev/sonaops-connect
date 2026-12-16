import assert from 'node:assert/strict'
import { test } from 'node:test'
import { callOutcome } from '../src/callOutcome.ts'

test('terminal result governs completion across JSON, SSE and raw', () => {
  for (const outcome of [
    'revoked',
    'expired',
    'resource_limit',
    'upstream_failure',
    'dependency_failure',
    'rejected',
    'internal_failure',
  ]) {
    assert.equal(callOutcome({ outcome }), 'failure')
  }
  assert.equal(callOutcome({ outcome: 'success' }), 'success')
  assert.equal(callOutcome({ outcome: 'cancelled' }), 'neutral')
  assert.equal(callOutcome({ outcome: 'disconnected' }), 'neutral')
})
