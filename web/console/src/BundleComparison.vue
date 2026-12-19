<script setup lang="ts">
import { computed, ref } from 'vue'
import { Alert, Button, Checkbox, Input, Upload } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import WorkspaceDrawer from '../../shared/src/WorkspaceDrawer.vue'
import { admin } from './consoleAPI'
import { compareManifests, type Manifest } from './compareManifests'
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
  return compareManifests(a, b, t, changesOnly.value, search.value)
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
