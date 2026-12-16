import test from 'node:test'
import assert from 'node:assert/strict'
import {
  replaceWithReference,
  resolveSchemaPreview,
} from '../../console/src/api/schemaReference.ts'
test('choosing a schema revision removes inline constraints and copies its immutable reference', () => {
  const schema = {
    type: 'object',
    properties: { private: { type: 'string' } },
    required: ['private'],
  }
  const ref = { key: 'order', revision: 'sha256:one' }
  replaceWithReference(schema, ref)
  ref.revision = 'changed'
  assert.deepEqual(schema, { reference: { key: 'order', revision: 'sha256:one' } })
})
test('resolved previews use the exact revision and do not mutate the authored reference', () => {
  const schema = { reference: { key: 'order', revision: 'old' } }
  const catalog = new Map([
    ['order\0old', { type: 'string' }],
    ['order\0new', { type: 'integer' }],
  ])
  assert.deepEqual(resolveSchemaPreview(schema, catalog), { type: 'string' })
  assert.deepEqual(schema, { reference: { key: 'order', revision: 'old' } })
})
test('missing revisions and recursive references cannot silently preview other data', () => {
  assert.throws(
    () => resolveSchemaPreview({ reference: { key: 'missing', revision: 'one' } }, new Map()),
    /unavailable/,
  )
  const reference = { reference: { key: 'loop', revision: 'one' } }
  assert.throws(
    () => resolveSchemaPreview(reference, new Map([['loop\0one', reference]])),
    /Cyclic/,
  )
})
