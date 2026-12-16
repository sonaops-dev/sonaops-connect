import assert from 'node:assert/strict'
import test from 'node:test'
import { debugContract } from '../../portal/src/debugContract.ts'

function route() {
  return {
    id: 'one',
    name: 'Old name',
    description: 'Old notes',
    group_id: 'group',
    group: 'Old group',
    method: 'POST',
    path: '/api/example',
    public_request: {
      format: 'json',
      body: {
        type: 'object',
        description: 'Old schema text',
        properties: {
          description: { type: 'string', description: 'field notes' },
          examples: { type: 'string', enum: [{ description: 'real enum value' }] },
          title: { type: 'integer' },
        },
      },
    },
    public_response: {
      mode: 'single',
      format: 'json',
      status: 200,
      schema: {
        type: 'object',
        description: 'response text',
        properties: { description: { type: 'string' } },
      },
    },
    error_responses: [],
    task: { family: 'tasks', version: '1', role: 'submit' },
  }
}

test('debug contract ignores labels and schema annotations while preserving property names and values', () => {
  const original = route()
  const changed = structuredClone(original)
  changed.name = 'New name'
  changed.description = 'New notes'
  changed.group = 'New group'
  changed.group_id = 'new-group'
  changed.public_request.body.description = 'New schema text'
  changed.public_request.body.properties.description.description = 'new field notes'
  changed.public_response.schema.description = 'new response text'
  assert.equal(debugContract(original), debugContract(changed))
  changed.public_request.body.properties.description.type = 'number'
  assert.notEqual(debugContract(original), debugContract(changed))
  changed.public_request.body.properties.description.type = 'string'
  changed.public_request.body.properties.examples.enum[0].description = 'different enum value'
  assert.notEqual(debugContract(original), debugContract(changed))
})

test('debug contract reacts to request, response, protocol and task changes but ignores key order', () => {
  const original = route()
  const reordered = structuredClone(original)
  reordered.public_request.body.properties = Object.fromEntries(
    Object.entries(reordered.public_request.body.properties).reverse(),
  )
  assert.equal(debugContract(original), debugContract(reordered))
  original.public_request.body.required = ['title', 'description']
  reordered.public_request.body.required = ['description', 'title']
  original.public_request.body.properties.examples.enum = [
    { description: 'real enum value' },
    'other',
  ]
  reordered.public_request.body.properties.examples.enum = [
    'other',
    { description: 'real enum value' },
  ]
  assert.equal(debugContract(original), debugContract(reordered))
  for (const change of [
    (item) => {
      item.method = 'PUT'
    },
    (item) => {
      item.path = '/api/other'
    },
    (item) => {
      item.public_request.body.required = ['title']
    },
    (item) => {
      item.public_response.status = 201
    },
    (item) => {
      item.stream_policy = { kind: 'finite', completion: 'eof' }
    },
    (item) => {
      item.call_policy = { semantics: 'write', idempotency: { required: true } }
    },
    (item) => {
      item.task.version = '2'
    },
  ]) {
    const next = structuredClone(original)
    change(next)
    assert.notEqual(debugContract(original), debugContract(next))
  }
})
