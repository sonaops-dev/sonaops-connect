<script setup lang="ts">
import { computed, ref } from 'vue'
import { Alert, Button, Checkbox, Input, Upload } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import WorkspaceDrawer from '../../shared/src/WorkspaceDrawer.vue'
import { admin } from './consoleAPI'
interface PortableAPI {
  key: string
  upstream: string
  group: string
  schemas: string[]
  sections: Record<string, string>
}
interface Manifest {
  name: string
  digest: string
  apis: PortableAPI[]
  groups: Record<string, string>
  schemas: Record<string, string>
}
const open = ref(false)
const files = ref<{ name: string; manifest: Manifest }[]>([])
const loading = ref(false)
const error = ref(false)
const search = ref('')
const changesOnly = ref(true)
async function inspect(index: number, file?: File) {
  if (!file || loading.value) return
  loading.value = true
  error.value = false
  delete files.value[index]
  try {
    if (file.size > 4 * 1024 * 1024) throw new Error()
    files.value[index] = {
      name: file.name,
      manifest: await admin.send<Manifest>('bundles/manifest', 'POST', file),
    }
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}
const report = computed(() => {
  const a = files.value[0]?.manifest,
    b = files.value[1]?.manifest
  if (!a || !b) return
  const left = new Map(a.apis.map((api) => [api.key, api])),
    right = new Map(b.apis.map((api) => [api.key, api]))
  const rows = [...new Set([...left.keys(), ...right.keys()])].sort().map((key) => {
    const before = left.get(key),
      after = right.get(key)
    const fields =
      before && after
        ? [...new Set([...Object.keys(before.sections), ...Object.keys(after.sections)])]
            .filter((field) => before.sections[field] !== after.sections[field])
            .sort()
        : []
    const dependencies = (api?: PortableAPI) =>
      api ? [api.group, api.upstream, ...api.schemas].join(' · ') : '-'
    const groupChanged =
      before &&
      after &&
      (before.group !== after.group || a.groups[before.group] !== b.groups[after.group])
    const schemaChanged =
      before &&
      after &&
      (JSON.stringify(before.schemas) !== JSON.stringify(after.schemas) ||
        before.schemas.some((k) => a.schemas[k] !== b.schemas[k]))
    const upstreamChanged = before && after && before.upstream !== after.upstream
    const changes = [
      ...(fields.some((f) =>
        ['public_request', 'public_response', 'method', 'path', 'consumer_version'].includes(f),
      )
        ? [t('drift.contract')]
        : []),
      ...(fields.some((f) =>
        [
          'governance',
          'rate_per_minute',
          'timeout_ms',
          'call_policy',
          'transfer_policy',
          'stream_policy',
        ].includes(f),
      )
        ? [t('drift.policy')]
        : []),
      ...(fields.some((f) =>
        ['bindings', 'outcome', 'upstream_request', 'upstream_method', 'upstream_path'].includes(f),
      )
        ? [t('drift.mapping')]
        : []),
      ...(upstreamChanged ? [t('drift.environment')] : []),
      ...(groupChanged ? [t('drift.group')] : []),
      ...(schemaChanged ? [t('drift.schema')] : []),
    ]
    const changed = !!(fields.length || changes.length)
    const label = !before
      ? t('drift.onlyRight')
      : !after
        ? t('drift.onlyLeft')
        : changed
          ? t('drift.changed')
          : t('drift.equal')
    return {
      key,
      fields,
      changes,
      from: dependencies(before),
      to: dependencies(after),
      label,
      changed: changed || !before || !after,
    }
  })
  return {
    equal: a.digest === b.digest,
    total: rows.length,
    changed: rows.filter((r) => r.changed).length,
    rows: rows.filter(
      (r) =>
        (!changesOnly.value || r.changed) &&
        [r.key, r.from, r.to, ...r.fields]
          .join(' ')
          .toLowerCase()
          .includes(search.value.trim().toLowerCase()),
    ),
  }
})
function close() {
  files.value = []
  error.value = false
  search.value = ''
  changesOnly.value = true
  open.value = false
}
</script>
<template>
  <Button @click="open = true">{{ t('drift.title') }}</Button>
  <WorkspaceDrawer
    v-if="open"
    visible
    :title="t('drift.title')"
    width="min(820px,100vw)"
    :busy="loading"
    @cancel="close"
  >
    <p>{{ t('drift.hint') }}</p>
    <div
      v-for="(label, index) in [t('drift.left'), t('drift.right')]"
      :key="index"
      class="line"
    >
      <Upload
        :file-list="[]"
        :auto-upload="false"
        :show-file-list="false"
        :limit="1"
        accept=".json,application/json"
        :disabled="loading"
        @change="(_, item) => inspect(index, item.file)"
      >
        <template #upload-button
          ><Button :disabled="loading">{{ label }}</Button></template
        >
      </Upload>
      <span v-if="files[index]"
        >{{ files[index].name }} · {{ files[index].manifest.name }} ·
        {{ files[index].manifest.digest }}</span
      >
    </div>
    <Alert
      v-if="error"
      type="error"
      >{{ t('drift.failed') }}</Alert
    >
    <template v-if="report">
      <Alert :type="report.equal ? 'success' : 'info'">{{
        report.equal
          ? t('drift.identical')
          : t('drift.summary', { changed: report.changed, total: report.total })
      }}</Alert>
      <Input
        v-model="search"
        allow-clear
        :placeholder="t('drift.filter')"
        :aria-label="t('drift.filter')"
      />
      <Checkbox v-model="changesOnly">{{ t('drift.onlyChanges') }}</Checkbox>
      <p>{{ t('drift.dependencies') }}</p>
      <article
        v-for="row in report.rows"
        :key="row.key"
      >
        <strong>{{ row.key }} · {{ row.label }}</strong>
        <div v-if="row.changes.length">{{ row.changes.join(' · ') }}</div>
        <code v-if="row.fields.length">{{ row.fields.join(', ') }}</code>
        <div>{{ row.from }}</div>
        <div v-if="row.from !== row.to">→ {{ row.to }}</div>
      </article>
      <p v-if="!report.rows.length">{{ t('drift.noRows') }}</p>
    </template>
  </WorkspaceDrawer>
</template>
<style scoped>
.line,
article {
  display: grid;
  gap: 8px;
  overflow-wrap: anywhere;
}
article {
  border-top: 1px solid var(--color-border-2);
  padding-top: 12px;
}
strong {
  font-weight: 500;
}
p {
  margin: 0;
  color: var(--color-text-2);
}
</style>
