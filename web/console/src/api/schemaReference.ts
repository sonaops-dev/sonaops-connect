import type { Schema } from '../../../shared/src/api'
export interface SchemaReference {
  key: string
  revision: string
}
export function replaceWithReference(schema: Schema, reference: SchemaReference) {
  for (const key of Object.keys(schema)) delete (schema as unknown as Record<string, unknown>)[key]
  schema.reference = { ...reference }
}
export function resolveSchemaPreview(schema: Schema, catalog: Map<string, Schema>): Schema {
  let nodes = 0
  function resolve(node: Schema, path: Set<string>, depth: number): Schema {
    if (++nodes > 256 || depth > 8) throw new Error('Schema preview exceeds shape limits')
    if (node.reference) {
      const id = node.reference.key + '\0' + node.reference.revision
      if (path.has(id)) throw new Error('Cyclic schema reference')
      const definition = catalog.get(id)
      if (!definition) throw new Error('Pinned schema revision is unavailable')
      return resolve(definition, new Set([...path, id]), depth)
    }
    const result: Schema = { ...node }
    if (node.properties)
      result.properties = Object.fromEntries(
        Object.entries(node.properties).map(([key, value]) => [
          key,
          resolve(value, path, depth + 1),
        ]),
      )
    if (node.items) result.items = resolve(node.items, path, depth + 1)
    return result
  }
  return resolve(schema, new Set(), 0)
}
