import { test } from 'node:test'
import assert from 'node:assert/strict'
import { compareManifests, type Manifest } from '../web/console/src/compareManifests.ts'

test('portable comparison distinguishes dependency drift and one-sided resources', () => {
  const api = {
    key: 'orders',
    product: 'store',
    group: 'grp',
    service: 'service',
    schemas: ['foo@1'],
    sections: { timeout_ms: 'a' },
  }
  const base: Manifest = {
    name: 'bundle',
    digest: 'digest1',
    groups: { grp: 'g' },
    products: { store: 'metadata1' },
    schemas: { 'foo@1': 's' },
    apis: [api, { ...api, key: 'removed' }],
  }
  const next: Manifest = {
    ...base,
    digest: 'digest2',
    apis: [
      { ...api, service: 'prod', schemas: ['foo@2'], sections: { timeout_ms: 'b' } },
      { ...api, key: 'added' },
    ],
  }
  const t = (key: string) => key
  const report = compareManifests(base, next, t, false, '')
  assert.deepEqual(
    report.rows.map((r) => r.label),
    ['drift.onlyRight', 'drift.changed', 'drift.onlyLeft'],
  )
  assert.deepEqual(report.rows[1].changes, ['drift.policy', 'drift.environment', 'drift.schema'])
  assert.deepEqual(report.rows[1].fields, ['timeout_ms'])
  assert.equal(report.changed, 3)
  assert.equal(compareManifests(base, next, t, true, 'foo@2').rows.length, 1)
  const same = compareManifests(base, base, t, true, '')
  assert.equal(same.equal, true)
  assert.deepEqual(same.rows, [])
  const renamed = { ...base, digest: 'digest3', products: { store: 'metadata2' } }
  const productChanges = compareManifests(base, renamed, t, true, 'store')
  assert.equal(productChanges.rows.length, 2)
  assert.deepEqual(productChanges.rows[0].changes, ['drift.product'])
})
