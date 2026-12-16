export interface SSEEvent { event: string; data: string; id: string }

/** Incremental WHATWG event parsing. HTTP chunks and UTF-8 boundaries are independent. */
export async function readEvents(
  body: ReadableStream<Uint8Array>,
  receive: (event: SSEEvent) => void,
  signal?: AbortSignal,
) {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let line = ''
  let cr = false
  let data: string[] = []
  let name = ''
  let id = ''
  let size = 0
  const accept = (value: string) => {
    if (!value) {
      if (data.length) receive({ event: name || 'message', data: data.join('\n'), id })
      data = []; name = ''; size = 0
      return
    }
    if (value.startsWith(':')) return
    const colon = value.indexOf(':')
    const field = colon < 0 ? value : value.slice(0, colon)
    const content = colon < 0 ? '' : value.slice(colon + 1).replace(/^ /, '')
    if (field === 'data') data.push(content)
    if (field === 'event') name = content
    if (field === 'id' && !content.includes('\0')) id = content
  }
  const abort = () => { void reader.cancel().catch(() => {}) }
  signal?.addEventListener('abort', abort, { once: true })
  try {
    while (true) {
      if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
      const chunk = await reader.read()
      const value = chunk.done ? decoder.decode() : decoder.decode(chunk.value, { stream: true })
      for (const char of value) {
        if (cr) { cr = false; if (char === '\n') continue }
        if (char === '\r' || char === '\n') {
          accept(line); line = ''; cr = char === '\r'
        } else {
          line += char
          size += char.length
          if (size > 262144) throw new Error('SSE event exceeds the display limit')
        }
      }
      if (chunk.done) break
    }
    // EOF does not dispatch an unterminated event.
  } finally {
    signal?.removeEventListener('abort', abort)
    await reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}
