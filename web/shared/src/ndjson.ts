export async function readRecords(
  stream: ReadableStream<Uint8Array>,
  onRecord: (record: unknown) => boolean | void,
  signal: AbortSignal,
  maxRecordBytes = 1048576,
) {
  const reader = stream.getReader()
  const buffer = new Uint8Array(maxRecordBytes)
  const decoder = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true })
  let length = 0
  const cancel = () => {
    void reader.cancel().catch(() => {})
  }
  signal.addEventListener('abort', cancel, { once: true })
  try {
    while (!signal.aborted) {
      const { value, done } = await reader.read()
      if (signal.aborted) return
      if (done) {
        if (length) throw new Error('NDJSON requires a newline after the final record.')
        return
      }
      let start = 0
      while (start < value.length) {
        const newline = value.indexOf(10, start)
        const end = newline === -1 ? value.length : newline
        const part = value.subarray(start, end)
        if (length + part.length > buffer.length)
          throw new Error('NDJSON record exceeds the byte limit.')
        buffer.set(part, length)
        length += part.length
        if (newline === -1) break
        if (length + 1 > maxRecordBytes) throw new Error('NDJSON record exceeds the byte limit.')
        if (buffer[length - 1] === 13) length--
        const line = buffer.subarray(0, length)
        if (!line.length || line.includes(13)) throw new Error('Invalid NDJSON framing.')
        const record: unknown = JSON.parse(decoder.decode(line))
        if (onRecord(record) === false) return
        length = 0
        start = newline + 1
      }
    }
  } finally {
    signal.removeEventListener('abort', cancel)
    await reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}
