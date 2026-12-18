import { shallowRef, watch } from 'vue'
import type { Schema } from '../../../shared/src/api'
import { useConsoleAccess } from '../access'
import { admin, type SharedSchema, type SharedSchemaRevision } from '../consoleAPI'
import { resolveSchemaPreview } from './schemaReference'

function children(node: Schema) {
  return [...Object.values(node.properties ?? {}), ...(node.items ? [node.items] : [])]
}

function usesReferences(schema: Schema, depth = 0): boolean {
  return (
    depth <= 8 &&
    (!!schema.reference || children(schema).some((node) => usesReferences(node, depth + 1)))
  )
}

export function useTestSchemaCatalog(
  roots: () => Schema[],
  supplied: () => Map<string, Schema> | undefined,
) {
  const access = useConsoleAccess()
  const loaded = shallowRef(new Map<string, Schema>())
  watch(
    [roots, supplied],
    async ([schemas, provided], _previous, onCleanup) => {
      if (provided) {
        loaded.value = provided
        return
      }
      loaded.value = new Map()
      if (!schemas.some((schema) => usesReferences(schema)) || !access.can('schemas:read')) return
      let current = true
      onCleanup(() => (current = false))
      const catalog = new Map<string, Schema>()
      const versions = new Map<string, Promise<SharedSchemaRevision[]>>()
      try {
        const resources = await admin.list<SharedSchema>('schemas')
        if (!current) return
        const ids = new Map(resources.map((schema) => [schema.key, schema.id]))
        async function load(node: Schema, depth: number): Promise<void> {
          if (!current || depth > 8 || catalog.size >= 64) return
          if (node.reference) {
            const { key, revision } = node.reference
            const reference = key + '\0' + revision
            const id = ids.get(key)
            if (!id || catalog.has(reference)) return
            const available =
              versions.get(id) ?? admin.list<SharedSchemaRevision>('schemas/' + id + '/versions')
            versions.set(id, available)
            const match = (await available).find((entry) => entry.revision === revision)
            if (!current || !match || catalog.has(reference)) return
            catalog.set(reference, match.definition)
            await load(match.definition, depth + 1)
          }
          for (const child of children(node)) await load(child, depth + 1)
        }
        for (const schema of schemas) await load(schema, 0)
      } catch {
        // Previously resolved fields remain usable. Missing references use the advanced editor.
      }
      if (current) loaded.value = catalog
    },
    { immediate: true },
  )
  return (schema: Schema): Schema => {
    try {
      return resolveSchemaPreview(schema, loaded.value)
    } catch {
      return {
        ...schema,
        properties: schema.properties
          ? Object.fromEntries(
              Object.entries(schema.properties).map(([name, child]) => {
                try {
                  return [name, resolveSchemaPreview(child, loaded.value)]
                } catch {
                  return [name, child]
                }
              }),
            )
          : undefined,
      }
    }
  }
}
