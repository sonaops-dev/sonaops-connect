<script setup lang="ts">
import { ref, watch, onMounted } from 'vue'
import { Select, Alert } from '@arco-design/web-vue'
import { admin, type SharedSchema, type SharedSchemaRevision } from '../consoleAPI'
import type { Schema } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { resolveSchemaPreview } from './schemaReference'
const preview = ref<Schema>()
let request = 0
async function loadPreview() {
  const current = ++request
  preview.value = undefined
  error.value = ''
  const root = props.schema.reference
  if (!root?.key || !root.revision) return
  try {
    const catalog = new Map<string, Schema>()
    async function load(node: Schema, depth: number): Promise<void> {
      if (depth > 8 || catalog.size > 64) throw new Error('Schema preview exceeds shape limits')
      if (node.reference) {
        const ref = node.reference,
          id = ref.key + '\0' + ref.revision
        if (catalog.has(id)) return
        const resource = choices.value.find((x) => x.key === ref.key)
        if (!resource) throw new Error('Pinned schema revision is unavailable')
        const revisions = await admin.list<SharedSchemaRevision>(
          'schemas/' + resource.id + '/versions',
        )
        const revision = revisions.find((x) => x.revision === ref.revision)
        if (!revision) throw new Error('Pinned schema revision is unavailable')
        catalog.set(id, revision.definition)
        await load(revision.definition, depth + 1)
      }
      for (const child of Object.values(node.properties ?? {})) await load(child, depth + 1)
      if (node.items) await load(node.items, depth + 1)
    }
    await load(props.schema, 0)
    if (current === request) preview.value = resolveSchemaPreview(props.schema, catalog)
  } catch (e) {
    if (current === request) error.value = (e as Error).message
  }
}
const props = defineProps<{ schema: Schema }>()
const choices = ref<SharedSchema[]>([]),
  versions = ref<SharedSchemaRevision[]>([]),
  error = ref('')
const selected = ref(props.schema.reference?.key ?? '')
watch(
  () => [props.schema.reference?.key, props.schema.reference?.revision, choices.value],
  loadPreview,
)
onMounted(async () => {
  try {
    choices.value = await admin.list<SharedSchema>('schemas')
  } catch (e) {
    error.value = (e as Error).message
  }
})
let versionRequest = 0
async function loadVersions() {
  const current = ++versionRequest,
    key = selected.value
  versions.value = []
  const item = choices.value.find((x) => x.key === key)
  if (!item) return
  try {
    const result = await admin.list<SharedSchemaRevision>('schemas/' + item.id + '/versions')
    if (current === versionRequest) versions.value = result
  } catch (e) {
    if (current === versionRequest) error.value = (e as Error).message
  }
}
watch([selected, choices], loadVersions, { immediate: true })
function choose(key: string) {
  selected.value = key
  props.schema.reference = { key, revision: '' }
}
</script>
<template>
  <div class="form-grid">
    <div>
      <span>{{ t('schemas.schema') }}</span
      ><Select
        :model-value="selected"
        :aria-label="t('schemas.schema')"
        :options="choices.map((x) => ({ value: x.key, label: x.name + ' · ' + x.key }))"
        @change="(value) => choose(String(value))"
      />
    </div>
    <div>
      <span>{{ t('schemas.revision') }}</span
      ><Select
        :model-value="schema.reference?.revision"
        :aria-label="t('schemas.revision')"
        :options="versions.map((x) => ({ value: x.revision, label: x.revision }))"
        @change="(value) => (schema.reference = { key: selected, revision: String(value) })"
      />
    </div>
    <small class="full">{{ t('schemas.pinHelp') }}</small>
    <details
      v-if="preview"
      class="full"
    >
      <summary>{{ t('schemas.resolved') }}</summary>
      <pre>{{ JSON.stringify(preview, null, 2) }}</pre>
    </details>
    <Alert
      v-if="error"
      type="error"
      >{{ error }}</Alert
    >
  </div>
</template>
