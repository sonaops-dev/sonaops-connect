export type SocketEntry = {
  direction: 'queued' | 'received'
  time: string
  text: string
  bytes: number
  retainedBytes: number
}

// Preserve number lexemes, duplicate keys and escaped characters. The message
// has already been validated on send or receive. Cap indentation work.
export function formatSocketMessage(text: string) {
  if (text.length > 65536) return text
  let depth = 0
  let previous = ''
  let formatted = ''
  const indent = () => '\n' + '  '.repeat(depth)
  for (const [token] of text.matchAll(/"(?:[^"\\]|\\.)*"|[{}\[\],:]|[^\s"{}\[\],:]+/gu)) {
    const close = token === '}' || token === ']'
    const open = previous === '{' || previous === '['
    if (close && --depth < 0) return text
    if (previous === ',' || open !== close) formatted += indent()
    formatted += token === ':' ? ': ' : token
    if ((token === '{' || token === '[') && ++depth > 32) return text
    if (formatted.length > 262144) return text
    previous = token
  }
  return depth === 0 ? formatted : text
}

// Use a positive allowlist. Even field names, free text and filter terms can
// contain secrets. Do not serialize the entry or the connection object.
export function socketReport(entries: SocketEntry[]) {
  return JSON.stringify(
    entries.map(({ direction, time, bytes }) => ({ direction, time, bytes })),
    null,
    2,
  )
}
