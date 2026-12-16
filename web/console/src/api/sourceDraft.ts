import type { Source } from '../../../shared/src/api'

const defaultContext = 'application_id'

export function hasSourceContent(source: Source): boolean {
  if (source.conversion) return true
  switch (source.kind) {
    case 'public':
      return !!source.ref?.trim()
    case 'fixed':
      return source.value !== undefined
    case 'context':
      return !!source.ref && source.ref !== defaultContext
    case 'credential':
      return !!source.ref && source.ref !== 'upstream_identity'
    case 'expression':
      return (
        !!source.expression?.code.trim() || !!Object.keys(source.expression?.inputs ?? {}).length
      )
    case 'concat': {
      const parts = source.parts ?? []
      return (
        parts.length !== 2 ||
        parts[0]?.kind !== 'public' ||
        parts[1]?.kind !== 'fixed' ||
        parts.some(hasSourceContent)
      )
    }
  }
}

export function hasInvalidSourceInput(element?: Element | null): boolean {
  return Array.from(element?.querySelectorAll('textarea:invalid') ?? []).some((input) =>
    (input as HTMLTextAreaElement).value.trim(),
  )
}
