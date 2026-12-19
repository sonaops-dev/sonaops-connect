// Call with singleton header values, the configured secret and the original request bytes.
export const examples = {
  Python: String.raw`import base64, hashlib, hmac, re, time

def verify(secret: str, event_id: str, stamp: str, signature: str, raw: bytes):
    if not secret.startswith("whsec_") or len(signature) > 384:
        return False
    if not re.fullmatch(r"[a-zA-Z0-9_-]{1,128}", event_id):
        return False
    if not re.fullmatch(r"[1-9][0-9]{0,11}", stamp) or abs(time.time() - int(stamp)) > 300:
        return False
    key = base64.b64decode(secret[6:], validate=True)
    if not 24 <= len(key) <= 64:
        return False
    message = f"{event_id}.{stamp}.".encode() + raw
    digest = hmac.digest(key, message, hashlib.sha256)
    expected = b"v1," + base64.b64encode(digest)
    return any(hmac.compare_digest(expected, token.encode()) for token in signature.split())
`,
  'Node.js': String.raw`import {createHmac, timingSafeEqual} from 'node:crypto'

export function verify(secret, id, stamp, signature, raw) {
  if (![secret, id, stamp, signature].every(v => typeof v === 'string')) return false
  if (!Buffer.isBuffer(raw) || !secret.startsWith('whsec_') || signature.length > 384) return false
  if (!/^[a-zA-Z0-9_-]{1,128}$/.test(id) || !/^[1-9][0-9]{0,11}$/.test(stamp)) return false
  if (Math.abs(Date.now() / 1000 - Number(stamp)) > 300) return false
  const key = Buffer.from(secret.slice(6), 'base64')
  if (key.length < 24 || key.length > 64 || key.toString('base64') !== secret.slice(6)) return false
  const mac = createHmac('sha256', key).update(id + '.' + stamp + '.').update(raw)
  const expected = Buffer.from('v1,' + mac.digest('base64'))
  return signature.split(' ').some(token => {
    const provided = Buffer.from(token)
    return provided.length === expected.length && timingSafeEqual(provided, expected)
  })
}
`,
}
