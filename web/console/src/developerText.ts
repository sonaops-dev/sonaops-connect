export function countCodePoints(text: string) {
  return [...text].length
}

export function sliceCodePoints(text: string, limit: number) {
  return [...text].slice(0, limit).join('')
}
