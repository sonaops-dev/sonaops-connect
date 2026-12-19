import type { APIIdentity } from './api'

export interface APIChoice extends APIIdentity {
  id: string
  key?: string
  published: boolean
  enabled: boolean
  selectable: boolean
  state: 'active' | 'deprecated' | 'retired' | 'disabled' | 'unpublished'
}

export interface APIChoiceQuery {
  search?: string
  cursor?: string
  limit?: number
  product_id?: string
  group_id?: string
  selected_ids?: string[]
}

export interface APIChoicePage {
  items: APIChoice[]
  next_cursor?: string
}

export type LoadAPIChoices = (query: APIChoiceQuery) => Promise<APIChoicePage>

export async function loadAPIChoiceLabels(ids: string[], load: LoadAPIChoices) {
  const labels = new Map<string, APIChoice>()
  const selected = [...new Set(ids)]
  for (let offset = 0; offset < selected.length; offset += 100) {
    const page = await load({ selected_ids: selected.slice(offset, offset + 100) })
    for (const row of page.items) labels.set(row.id, row)
  }
  return labels
}

export async function loadAPIChoiceScope(
  load: LoadAPIChoices,
  scope: { product_id: string } | { group_id: string },
) {
  const rows: APIChoice[] = []
  let cursor: string | undefined
  do {
    const page = await load({ ...scope, cursor, limit: 100 })
    rows.push(...page.items)
    cursor = page.next_cursor
  } while (cursor)
  return rows
}
