import type { RawBodySpec, RawSample } from './api'

export interface OpaqueDraft {
  mediaType: string
  mode: 'file' | 'text'
  text: string
  file?: File
  fieldName: string
}

export function opaqueDraft(spec?: RawBodySpec): OpaqueDraft {
  const mediaType = spec?.media_types[0] || 'application/octet-stream'
  return {
    mediaType,
    mode: mediaType === 'application/x-www-form-urlencoded' ? 'text' : 'file',
    text: '',
    fieldName: 'file',
  }
}

export function opaqueBody(
  draft: OpaqueDraft,
  spec: RawBodySpec,
): { body?: BodyInit; contentType?: string } {
  if (!spec.media_types.includes(draft.mediaType)) throw new Error('raw.invalidMedia')
  if (draft.file && draft.file.size > spec.max_bytes) throw new Error('raw.tooLarge')
  if (draft.mediaType === 'multipart/form-data') {
    const form = new FormData()
    for (const [key, value] of new URLSearchParams(draft.text)) form.append(key, value)
    if (draft.file) form.append(draft.fieldName || 'file', draft.file)
    return { body: form }
  }
  if (draft.mode === 'text') {
    const body = new TextEncoder().encode(draft.text)
    if (body.byteLength > spec.max_bytes) throw new Error('raw.tooLarge')
    return { body, contentType: draft.mediaType }
  }
  return { body: draft.file, contentType: draft.mediaType }
}

export async function opaqueSample(
  draft: OpaqueDraft,
  spec: RawBodySpec,
): Promise<RawSample | undefined> {
  const limit = Math.min(spec.max_bytes, 65536)
  if (draft.file && draft.file.size > limit) throw new Error('raw.sampleLimit')
  const { body, contentType } = opaqueBody(draft, { ...spec, max_bytes: limit })
  if (body === undefined) return undefined
  const response = new Response(body, {
    headers: contentType ? { 'Content-Type': contentType } : undefined,
  })
  const bytes = new Uint8Array(await response.arrayBuffer())
  if (bytes.byteLength > limit) throw new Error('raw.sampleLimit')
  let binary = ''
  for (const value of bytes) binary += String.fromCharCode(value)
  return {
    content_type: response.headers.get('Content-Type') || draft.mediaType,
    base64: btoa(binary),
  }
}

export async function boundedDownload(response: Response, limit = 16 * 1024 * 1024): Promise<Blob> {
  if (!response.body) throw new Error('raw.incomplete')
  const length = response.headers.get('Content-Length')
  if (length && Number(length) > limit) {
    await response.body.cancel()
    throw new Error('raw.debugLimit')
  }
  const reader = response.body.getReader()
  const parts: Uint8Array<ArrayBuffer>[] = []
  let size = 0
  try {
    while (true) {
      const { value, done } = await reader.read()
      if (done) break
      size += value.byteLength
      if (size > limit) {
        await reader.cancel()
        throw new Error('raw.debugLimit')
      }
      parts.push(new Uint8Array(value))
    }
  } finally {
    reader.releaseLock()
  }
  if (length && size !== Number(length)) throw new Error('raw.incomplete')
  return new Blob(parts, {
    type: response.headers.get('Content-Type') || 'application/octet-stream',
  })
}

export function downloadName(disposition: string | null): string {
  let name = disposition?.match(/filename\*=utf-8''([^;]+)/i)?.[1]
  if (name) {
    try {
      name = decodeURIComponent(name)
    } catch {
      name = undefined
    }
  }
  name ||= disposition
    ?.match(/filename="([^"\r\n]*)"|filename=([^;\s]+)/i)
    ?.slice(1)
    .find(Boolean)
  name = name
    ?.replaceAll('\\', '/')
    .split('/')
    .pop()
    ?.replace(/[\x00-\x1f\x7f]/g, '')
  return name && name !== '.' && name !== '..' ? name.slice(0, 120) : 'download'
}
