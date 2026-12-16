import test from 'node:test'
import assert from 'node:assert/strict'
import {readEvents} from '../src/sse.ts'
function stream(value, fragmented = true) {
  const bytes = new TextEncoder().encode(value)
  return new ReadableStream({start(c) { if(fragmented) {for (const b of bytes) c.enqueue(new Uint8Array([b]))} else c.enqueue(bytes); c.close() }})
}
test('parses fragmented UTF-8, CRLF, multiline data, ids and empty events', async () => {
  const events = []
  await readEvents(stream(':heartbeat\r\nid: 1\r\nevent: delta\r\ndata: 你好\r\ndata: world\r\n\r\ndata: next\n\n'), e => events.push(e))
  assert.deepEqual(events, [{event:'delta',data:'你好\nworld',id:'1'},{event:'message',data:'next',id:'1'}])
})
test('does not dispatch incomplete final events', async () => {
  const events = []
  await readEvents(stream('data: incomplete\n'), e => events.push(e))
  assert.deepEqual(events, [])
})
test('caps event buffering', async () => {
  await assert.rejects(readEvents(stream('data: '+ 'x'.repeat(262145), false),()=>{}), /limit/)
})
