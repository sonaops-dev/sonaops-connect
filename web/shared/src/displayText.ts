import { t } from './locale'

export function countCodePoints(text: string) {
  return [...text].length
}

export function sliceCodePoints(text: string, limit: number) {
  return [...text].slice(0, limit).join('')
}

export const displayNameLimit = 120
export const displayDescriptionLimit = 4000
export const managementClientDescriptionLimit = 2000
export function displayTextIssue(value: string | undefined, limit: number) {
  const text = value?.trim() ?? ''
  if (text.includes('\0')) return t('metadata.invalidText')
  if (countCodePoints(text) > limit) return t('products.fieldTooLong', { limit })
  return ''
}
