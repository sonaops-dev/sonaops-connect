import test from 'node:test'
import assert from 'node:assert/strict'
import {sessionCan} from '../../console/src/access.ts'
test('operator actions require both scope and exact resource permission',()=>{
  const user={role:'operator',scopes:['apis:read','apis:write'],permissions:[{scope:'apis:write',resource_kind:'api',resource_id:'allowed'}]}
  assert.equal(sessionCan(user,'apis:write','api','allowed'),true)
  assert.equal(sessionCan(user,'apis:write','api','other'),false)
  assert.equal(sessionCan(user,'releases:publish'),false)
  assert.equal(sessionCan(user,'apis:read','api','allowed'),false)
})
test('missing sessions deny access while administrators have console access',()=>{
  assert.equal(sessionCan(undefined,'apis:read'),false)
  assert.equal(sessionCan({role:'operator',scopes:[],permissions:[]},'apis:read'),false)
  assert.equal(sessionCan({role:'admin'},'apis:write','api','resource'),true)
})
