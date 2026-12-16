import test from 'node:test'
import assert from 'node:assert/strict'
import { opaqueBody, opaqueDraft, opaqueSample, boundedDownload, downloadName } from '../src/opaque.ts'

test('opaque multipart samples keep the generated boundary and original file bytes', async () => {
  const file = new File([new Uint8Array([0, 255, 1, 2])], 'sample.bin')
  const value = await opaqueSample(
    {
      mediaType: 'multipart/form-data',
      mode: 'file',
      fieldName: 'upload',
      file,
      text: 'name=%E4%BD%A0%E5%A5%BD&enabled=false',
    },
    { media_types: ['multipart/form-data'], max_bytes: 4096 },
  )
  const boundary = value.content_type.split('boundary=')[1]
  const raw = Buffer.from(value.base64, 'base64')
  assert.ok(raw.includes(Buffer.from('--' + boundary)))
  assert.ok(raw.includes(Buffer.from('你好')))
  assert.ok(raw.includes(Buffer.from([0, 255, 1, 2])))
  assert.ok(raw.includes(Buffer.from('name="upload"; filename="sample.bin"')))
})

test('large production uploads retain a File body while test samples enforce their smaller budget', async () => {
  const file = new File([new Uint8Array(70000)], 'large.pdf', { type: 'application/pdf' })
  const draft = { mediaType: 'application/pdf', mode: 'file', fieldName: 'file', file, text: '' }
  const spec = { media_types: ['application/pdf'], max_bytes: 100000 }
  assert.equal(opaqueBody(draft, spec).body, file)
  await assert.rejects(opaqueSample(draft, spec), /raw.sampleLimit/)
})

test('debug downloads reject oversized, truncated and unknown-length overflowing responses', async () => {
  await assert.rejects(
    boundedDownload(new Response('abcdef', { headers: { 'Content-Length': '6' } }), 4),
    /raw.debugLimit/,
  )
  await assert.rejects(
    boundedDownload(new Response('abc', { headers: { 'Content-Length': '6' } })),
    /raw.incomplete/,
  )
  let cancelled = false
  const stream = new ReadableStream({
    start(controller) {
      controller.enqueue(new Uint8Array(10))
    },
    cancel() {
      cancelled = true
    },
  })
  await assert.rejects(boundedDownload(new Response(stream), 4), /raw.debugLimit/)
  assert.ok(cancelled)
})

test('download names use safe basenames and decode extended Unicode filenames', () => {
  assert.equal(downloadName('attachment; filename="../../report.pdf"'), 'report.pdf')
  assert.equal(downloadName("attachment; filename*=utf-8''%E6%8A%A5%E5%91%8A.pdf"), '报告.pdf')
  assert.equal(downloadName('attachment; filename=".."'), 'download')
})

test('exact file uploads preserve the supplied multipart bytes and boundary', async () => {
  const spec = { media_types: ['multipart/form-data'], max_bytes: 1024 }
  const body =
    '--known-boundary\r\nContent-Disposition: form-data; name="file"\r\n\r\nhello\r\n--known-boundary--\r\n'
  const draft = {
    ...opaqueDraft(spec),
    file: new File([body], 'multipart.body'),
    boundary: 'known-boundary',
  }
  const raw = opaqueBody(draft, spec, true)
  assert.equal(raw.body, draft.file)
  assert.equal(raw.contentType, 'multipart/form-data; boundary="known-boundary"')
  const sample = await opaqueSample(draft, spec, true)
  assert.equal(sample.content_type, raw.contentType)
  assert.equal(Buffer.from(sample.base64, 'base64').toString(), body)
  assert.throws(
    () => opaqueBody({ ...draft, boundary: 'bad"boundary' }, spec, true),
    /raw.invalidBoundary/,
  )
})
