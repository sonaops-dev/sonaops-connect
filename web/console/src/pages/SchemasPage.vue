<script setup lang="ts">
import PageRefreshNotice from '../../../shared/src/PageRefreshNotice.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { vDialogFocus } from '../../../shared/src/dialogFocus'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Button, Input, Textarea, Drawer, Alert, Tag } from '@arco-design/web-vue'
import PageView from '../../../shared/src/PageView.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import { useAction, usePageData, type PageHeading } from '../../../shared/src/pageData'
import { admin, type SharedSchema, type SharedSchemaRevision } from '../consoleAPI'
import SchemaEditor from '../api/SchemaEditor.vue'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
defineProps<{ heading: PageHeading }>()
const access = useConsoleAccess()
const { data, busy, error, status, refresh } = usePageData(
  () => admin.list<SharedSchema>('schemas'),
  [],
)
providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const draft = ref<SharedSchema>(),
  versions = ref<SharedSchemaRevision[]>([]),
  impact = ref<{ api_ids: string[]; schema_keys: string[] }>()
const initialDraft = ref('')
const originalRow = ref('')
const ready = computed(() => status.value === 'ready')
const recordChanged = computed(() => {
  if (!draft.value?.id) return false
  const current = data.value.find((item) => item.id === draft.value!.id)
  return !current || JSON.stringify(current) !== originalRow.value
})
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== initialDraft.value)
function canLeave() {
  return !saving.value && (!dirty.value || window.confirm(t('draftGuard.schema')))
}
defineExpose({ canLeave })
function closeEditor() {
  if (canLeave()) draft.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value || saving.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onUnmounted(() => window.removeEventListener('beforeunload', beforeUnload))
function edit(row?: SharedSchema) {
  if (!ready.value) return
  originalRow.value = row ? JSON.stringify(row) : ''
  draft.value = row
    ? JSON.parse(JSON.stringify(row))
    : {
        id: '',
        key: '',
        name: '',
        description: '',
        generation: 0,
        definition: { type: 'object', properties: {} },
      }
  initialDraft.value = JSON.stringify(draft.value)
  versions.value = []
  impact.value = undefined
  if (row)
    void run(async () => {
      ;[versions.value, impact.value] = await Promise.all([
        admin.list<SharedSchemaRevision>('schemas/' + row.id + '/versions'),
        admin.get<{ api_ids: string[]; schema_keys: string[] }>('schemas/' + row.id + '/impact'),
      ])
    })
}
function save() {
  const value = draft.value
  if (!value || !ready.value || recordChanged.value) return
  return run(async () => {
    const body = {
      name: value.name,
      description: value.description,
      definition: value.definition,
      ...(value.id ? { generation: value.generation } : { key: value.key }),
    }
    await admin.send(value.id ? 'schemas/' + value.id : 'schemas', value.id ? 'PUT' : 'POST', body)
    draft.value = undefined
    await refresh()
  })
}
function publish(row: SharedSchema) {
  if (!ready.value) return
  return run(async () => {
    await admin.send('schemas/' + row.id + '/publish', 'POST', { generation: row.generation })
    await refresh()
  })
}
</script>
<template>
  <PageView
    :title="heading.title"
    :description="heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
    ><template #actions
      ><Button
        v-if="access.can('schemas:write')"
        type="primary"
        :disabled="!ready"
        @click="edit()"
        >{{ t('schemas.create') }}</Button
      ></template
    ><Alert
      v-if="actionError"
      type="error"
      >{{ actionError }}</Alert
    >
    <section class="panel">
      <DataTable
        :rows="data"
        :columns="[t('common.name'), t('schemas.revision'), t('common.actions')]"
        ><template #default="{ row, column }"
          ><template v-if="column === 0"
            ><strong>{{ row.name }}</strong
            ><small>{{ row.key }}</small></template
          ><code v-if="column === 1">{{ row.published_revision ?? '—' }}</code>
          <div
            v-if="column === 2"
            class="action-row"
          >
            <Button
              :disabled="!ready"
              :aria-label="
                t('rowActions.resource', {
                  action: t('schemas.inspect'),
                  name: row.name,
                  id: row.key,
                })
              "
              @click="edit(row)"
              >{{ t('schemas.inspect') }}</Button
            ><Button
              :disabled="saving || !ready"
              v-if="access.can('schemas:publish', 'schema', row.id)"
              :aria-label="
                t('rowActions.resource', {
                  action: t('schemas.publish'),
                  name: row.name,
                  id: row.key,
                })
              "
              @click="publish(row)"
              >{{ t('schemas.publish') }}</Button
            >
          </div></template
        ></DataTable
      >
    </section>
    <template #dialogs
      ><Drawer
        v-if="draft"
        :visible="['ready', 'refreshing', 'stale'].includes(status)"
        :unmount-on-close="false"
        :width="'min(900px,100vw)'"
        :footer="false"
        :closable="false"
        :esc-to-close="!saving"
        :title="t('schemas.schema')"
        :mask-closable="false"
        @cancel="closeEditor"
        ><section
          v-dialog-focus="['ready', 'refreshing', 'stale'].includes(status)"
          tabindex="-1"
          role="dialog"
          aria-modal="true"
          :aria-label="t('schemas.schema')"
        >
          <PageRefreshNotice :disabled="saving" />
          <Alert>{{ t('schemas.pinHelp') }}</Alert>
          <Alert
            v-if="!ready || recordChanged"
            type="warning"
            role="status"
          >
            {{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}
          </Alert>
          <fieldset :disabled="!!draft.id && !access.can('schemas:write', 'schema', draft.id)">
            <div class="form-grid">
              <label
                >{{ t('common.name')
                }}<Input
                  v-model="draft.name"
                  :input-attrs="{ 'aria-label': t('common.name') }" /></label
              ><label
                >{{ t('schemas.key')
                }}<Input
                  v-model="draft.key"
                  :readonly="!!draft.id"
                  :input-attrs="{ 'aria-label': t('schemas.key') }" /></label
              ><label class="full"
                >{{ t('common.description') }}<Textarea v-model="draft.description"
              /></label>
            </div>
            <SchemaEditor
              v-if="!draft.id || access.can('schemas:write', 'schema', draft.id)"
              :schema="draft.definition"
              :label="t('schemas.definition')"
            />
            <pre v-else>{{ JSON.stringify(draft.definition, null, 2) }}</pre>
            <Button
              v-if="!draft.id || access.can('schemas:write', 'schema', draft.id)"
              :loading="saving"
              :disabled="!ready || recordChanged"
              type="primary"
              @click="save"
              >{{ t('apIs.saveDraft') }}</Button
            >
          </fieldset>
          <Alert
            v-if="actionError"
            type="error"
            >{{ actionError }}</Alert
          >
          <section v-if="impact">
            <h3>{{ t('schemas.impact') }}</h3>
            <p>{{ t('schemas.noAutoUpdate') }}</p>
            <pre>{{ JSON.stringify(impact, null, 2) }}</pre>
          </section>
          <section>
            <h3>{{ t('schemas.revisions') }}</h3>
            <details
              v-for="version in versions"
              :key="version.revision"
            >
              <summary>
                <code>{{ version.revision }}</code>
              </summary>
              <pre>{{ JSON.stringify(version.definition, null, 2) }}</pre>
            </details>
          </section>
          <div class="dialog-actions">
            <Button
              :disabled="saving"
              @click="closeEditor"
              >{{ t('common.close') }}</Button
            >
          </div>
        </section></Drawer
      ></template
    ></PageView
  >
</template>
