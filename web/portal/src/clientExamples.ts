import { compiledExamples } from './compiledExamples.ts'
// Only contract-derived values enter generated source. Serialize every literal
// as JSON, including nested bodies, to keep names and values out of syntax.
export function clientExamples(
  target: string,
  headers: string[],
  method: string,
  body: string,
  raw: boolean,
  socket = false,
) {
  const literal = JSON.stringify
  const fields = Object.fromEntries(
    headers.map((line) => {
      const i = line.indexOf(':')
      return [line.slice(0, i), line.slice(i + 1).trim()]
    }),
  )
  const origin = socket ? 'WEBSOCKET_ORIGIN' : 'API_ORIGIN'
  const py = [
    'import os',
    socket ? 'from websocket import create_connection' : 'import requests',
    '',
    'url = os.environ["' + origin + '"].rstrip("/") + ' + literal(target),
    'headers = ' + literal(fields, null, 4),
    'headers["Authorization"] = "Bearer " + os.environ["ACCESS_TOKEN"]',
  ]
  const js = [
    ...(socket
      ? ["import WebSocket from 'ws'"]
      : raw
        ? ["import { readFile } from 'node:fs/promises'"]
        : []),
    'const url = process.env.' + origin + ' + ' + literal(target),
    'const headers = ' + literal(fields, null, 2),
    'headers.Authorization = "Bearer " + process.env.ACCESS_TOKEN',
  ]
  if (Object.hasOwn(fields, 'Idempotency-Key')) {
    py.push('headers["Idempotency-Key"] = os.environ["IDEMPOTENCY_KEY"]')
    js.push(
      'if (!process.env.IDEMPOTENCY_KEY) throw new Error("IDEMPOTENCY_KEY")',
      'headers["Idempotency-Key"] = process.env.IDEMPOTENCY_KEY',
    )
  }
  if (socket) {
    py.push(
      'ws = create_connection(url, header=headers, timeout=30, redirect_limit=0)',
      'try:',
      '    ws.send(' + literal(body) + ')',
      '    print(ws.recv())',
      'finally:',
      '    ws.close()',
    )
    js.push(
      'const ws = new WebSocket(url, { headers, followRedirects: false })',
      'ws.once("open", () => ws.send(' + literal(body) + '))',
      'ws.once("message", value => {',
      '  console.log(value.toString())',
      '  ws.close()',
      '})',
      'ws.on("error", () => { process.exitCode = 1 })',
    )
  } else {
    if (raw) py.push('from pathlib import Path', 'payload = Path("body.bin").read_bytes()')
    else if (body) py.push('payload = ' + literal(body) + '.encode("utf-8")')
    if (raw) js.push('const payload = await readFile("body.bin")')
    if (Object.hasOwn(fields, 'Content-Digest')) {
      py.push(
        'import hashlib, base64',
        'headers["Content-Digest"] = "sha-256=:" + base64.b64encode(hashlib.sha256(payload).digest()).decode() + ":"',
      )
      js.push(
        'import { createHash } from "node:crypto"',
        'headers["Content-Digest"] = "sha-256=:" + createHash("sha256").update(payload).digest("base64") + ":"',
      )
    }
    py.push(
      'import sys',
      'with requests.request(',
      '    ' + literal(method) + ', url, headers=headers,',
      ...(body ? ['    data=payload,'] : []),
      '    allow_redirects=False, stream=True, timeout=(5, 60)',
      ') as response:',
      '    if not 200 <= response.status_code < 300: raise RuntimeError(response.status_code)',
      '    for chunk in response.iter_content(chunk_size=None):',
      '        sys.stdout.buffer.write(chunk); sys.stdout.buffer.flush()',
    )
    js.push(
      'const response = await fetch(url, {',
      '  method: ' + literal(method) + ',',
      '  headers,',
      '  redirect: "error",',
      ...(body ? ['  body: ' + (raw ? 'payload' : literal(body)) + ','] : []),
      '})',
      'if (!response.ok) throw new Error(String(response.status))',
      'if (response.body) {',
      '  for await (const chunk of response.body) process.stdout.write(chunk)',
      '}',
    )
  }
  return {
    ...compiledExamples(target, fields, method, body, raw, socket),
    python: py.join('\n'),
    node: js.join('\n'),
  }
}
