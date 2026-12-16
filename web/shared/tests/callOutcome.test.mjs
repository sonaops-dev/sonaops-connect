import test from 'node:test'
import assert from 'node:assert/strict'
import {callOutcome} from '../src/callOutcome.ts'
test('an accepted HTTP handshake does not conceal failed stream completion',()=>{
  assert.equal(callOutcome({status:200,code:'UPSTREAM_RESPONSE_INVALID'}),'failure')
  assert.equal(callOutcome({status:200,code:'STREAM_IDLE_TIMEOUT'}),'failure')
  assert.equal(callOutcome({status:200,code:'OK'}),'success')
})
test('cancellation and ordinary subscription closure are neutral',()=>{
  assert.equal(callOutcome({status:200,code:'CLIENT_CANCELLED'}),'neutral')
  assert.equal(callOutcome({status:200,code:'STREAM_CLOSED'}),'neutral')
  assert.equal(callOutcome({status:503,code:'AUTHORIZATION_UNAVAILABLE'}),'failure')
})
