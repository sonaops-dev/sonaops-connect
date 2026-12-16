import assert from 'node:assert/strict'
import test from 'node:test'
import { taskApplication, taskPeers } from '../../portal/src/taskOperations.ts'

function operation(id, family, version, role) {
  return { id, task: { family, version, role } }
}

test('related operations are scoped by explicit application IDs and task version', () => {
  const submit = operation('submit-v1', 'orders', 'v1', 'submit')
  const status = operation('status-v1', 'orders', 'v1', 'status')
  const lookup = operation('lookup-v1', 'orders', 'v1', 'lookup')
  const otherVersion = operation('lookup-v2', 'orders', 'v2', 'lookup')
  const otherFamily = operation('other', 'invoices', 'v1', 'lookup')
  const catalog = [submit, status, lookup, otherVersion, otherFamily]

  assert.deepEqual(taskPeers(catalog, submit), [submit, status, lookup])
  assert.deepEqual(taskPeers(catalog, submit, [status.id, otherVersion.id]), [status])
  assert.deepEqual(taskPeers(catalog, submit, []), [])
  assert.deepEqual(taskPeers(catalog, undefined), [])
})

test('the task debugger matches only a known enabled application to the pasted token', () => {
  const one = { id: 'app-one', enabled: true }
  const two = { id: 'app-two', enabled: true }
  const disabled = { id: 'app-disabled', enabled: false }
  const applications = [one, two, disabled]
  const token = (sub) =>
    'header.' + Buffer.from(JSON.stringify({ sub })).toString('base64url') + '.signature'

  assert.equal(taskApplication(token(one.id), applications), one)
  assert.equal(taskApplication(token(two.id), applications), two)
  assert.equal(taskApplication(token(disabled.id), applications), undefined)
  assert.equal(taskApplication(token('unknown'), applications), undefined)
  assert.equal(taskApplication('not a token', applications), undefined)
})
