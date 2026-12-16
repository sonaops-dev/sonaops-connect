import test from 'node:test'
import assert from 'node:assert/strict'
import {inferPathParameters,matchBindings} from '../../console/src/api/editor.ts'
function route() {return {path:'/api/v1/users/{id}',upstream_path:'/users/{id}',public_request:{format:'none'},upstream_request:{format:'none'},bindings:[]}}
test('path inference is non-destructive and repeat matching is idempotent', () => {
  const api=route()
  inferPathParameters(api); matchBindings(api); inferPathParameters(api);matchBindings(api)
  assert.deepEqual(api.bindings,[{target:'path.id',source:{kind:'public',ref:'path.id'}}])
  api.public_request.path.id.schema.type='integer'
  inferPathParameters(api)
  assert.equal(api.public_request.path.id.schema.type,'integer')
})
test('matching preserves configured bindings and rejects different schemas',()=> {
  const api=route()
  api.public_request={format:'none',query:{a:{schema:{type:'integer'}},b:{schema:{type:'string'}}}}
  api.upstream_request={format:'none',query:{a:{schema:{type:'string'}},b:{schema:{type:'string'}}}}
  api.bindings=[{target:'query.b',source:{kind:'fixed',value:'fixed'}}]
  matchBindings(api)
  assert.deepEqual(api.bindings,[{target:'query.b',source:{kind:'fixed',value:'fixed'}}])
})
