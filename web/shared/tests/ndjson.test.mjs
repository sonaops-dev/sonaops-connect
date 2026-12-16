import assert from 'node:assert/strict'
import test from 'node:test'
import { readRecords } from '../src/ndjson.ts'

const encoder = new TextEncoder()
const signal = () => new AbortController().signal
function byteStream(...chunks) {
  return new ReadableStream({
    start(controller) {
      for (const chunk of chunks) controller.enqueue(chunk)
      controller.close()
    },
  })
}

test('reads NDJSON incrementally across UTF-8 and CRLF splits and stops at terminal record', async () => {
  const seen = []
  const bytes = encoder.encode('{"id":"雪"}\r\n{"done":true}\nignored-tail')
  await readRecords(
    byteStream(bytes.slice(0, 8), bytes.slice(8, 13), bytes.slice(13)),
    (value) => {
      seen.push(value)
      return !value.done
    },
    signal(),
  )
  assert.deepEqual(seen, [{ id: '雪' }, { done: true }])
})

test('rejects incomplete, malformed and oversized NDJSON records', async () => {
  for (const bytes of [
    encoder.encode('{"hello":1}'),
    encoder.encode('\n'),
    encoder.encode('{\r"x":1}\n'),
    Uint8Array.of(0x22, 0xff, 0x22, 0x0a),
  ]) {
    await assert.rejects(readRecords(byteStream(bytes), () => {}, signal()))
  }
  await assert.rejects(readRecords(byteStream(encoder.encode('false\n')), () => {}, signal(), 5))
  await readRecords(
    byteStream(encoder.encode('null\n')),
    (value) => assert.equal(value, null),
    signal(),
    5,
  )
})

test('abort releases the NDJSON reader without waiting for another record', async () => {
  let cancelled = false
  const controller = new AbortController()
  const stream = new ReadableStream({
    cancel: () => {
      cancelled = true
    },
  })
  const reading = readRecords(stream, () => assert.fail('No record expected'), controller.signal)
  controller.abort()
  await reading
  assert.ok(cancelled)
})
