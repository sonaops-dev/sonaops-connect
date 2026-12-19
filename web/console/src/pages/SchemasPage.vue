<script setup lang="ts">
import { confirmDiscard } from '../../../shared/src/decision'
import SuggestKey from '../SuggestKey.vue'
import { captureWorkspacePosition } from '../../../shared/src/workspaceScroll'
import PageRefreshNotice from '../../../shared/src/PageRefreshNotice.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Button, Input, Textarea, Alert, Tag } from '@arco-design/web-vue'
import CopyButton from '../../../shared/src/CopyButton.vue'
import CodePreview from '../../../shared/src/CodePreview.vue'
import { useListPosition } from '../../../shared/src/useListPosition'
import PageView from '../../../shared/src/PageView.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import { useAction, usePageData, type PageHeading } from '../../../shared/src/pageData'
import { admin, type SharedSchema, type SharedSchemaRevision } from '../consoleAPI'
import SchemaEditor from '../api/SchemaEditor.vue'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { ui } from '../api/schemaTools'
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
const writable = computed(
  () => draft.value && (!draft.value.id || access.can('schemas:write', 'schema', draft.value.id)),
)
const referencedAPIs = ref<{ id: string; name: string }[]>([])
function shortRevision(revision: string) {
  return revision.replace(/^sha256:/, '').slice(0, 12)
}
const initialDraft = ref('')
const originalRow = ref('')
const ready = computed(() => status.value === 'ready')
const recordChanged = computed(() => {
  if (!draft.value?.id) return false
  const current = data.value.find((item) => item.id === draft.value!.id)
  return !current || JSON.stringify(current) !== originalRow.value
})
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== initialDraft.value)
async function canLeave() {
  return !saving.value && (!dirty.value || (await confirmDiscard(t('draftGuard.schema'))))
}
defineExpose({ canLeave })
const listPage = ref(1)
const listPageSize = ref(10)
let listPosition: ReturnType<typeof captureWorkspacePosition> | undefined
watch(draft, (value, previous) => {
  if (value && !previous) {
    listPosition = captureWorkspacePosition()
    listPosition.reset()
  } else if (!value && previous) {
    listPosition?.restore()
    listPosition = undefined
  }
})
async function closeEditor() {
  if (await canLeave()) draft.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value || saving.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onUnmounted(() => window.removeEventListener('beforeunload', beforeUnload))
async function edit(row?: SharedSchema) {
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
  referencedAPIs.value = []
  if (row)
    void run(async () => {
      ;[versions.value, impact.value] = await Promise.all([
        admin.list<SharedSchemaRevision>('schemas/' + row.id + '/versions'),
        admin.get<{ api_ids: string[]; schema_keys: string[] }>('schemas/' + row.id + '/impact'),
      ])
      if (impact.value.api_ids.length && access.can('apis:read')) {
        const ids = new Set(impact.value.api_ids)
        referencedAPIs.value = (await admin.list<{ id: string; name: string }>('apis')).filter(
          (row) => ids.has(row.id),
        )
      }
    })
}
async function save() {
  const value = draft.value
  if (
    !value ||
    (value.id && !dirty.value) ||
    !writable.value ||
    !ready.value ||
    recordChanged.value
  )
    return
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
async function publish(row: SharedSchema) {
  if (!ready.value) return
  return run(async () => {
    await admin.send('schemas/' + row.id + '/publish', 'POST', { generation: row.generation })
    await refresh()
  })
}
const listSurface = useListPosition(() => !!draft.value)
</script>
<template>
  <PageView
    :parent="draft ? { title: heading.title, href: '#schemas', back: closeEditor } : undefined"
    :class="{ 'schema-page': draft }"
    :layout="draft ? 'editor' : 'list'"
    :title="
      draft ? (draft.id ? draft.name || t('schemas.create') : t('schemas.create')) : heading.title
    "
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="!draft || status === 'stale' || status === 'initial-error' ? refresh : undefined"
    :reload-disabled="saving"
  >
    <template #actions
      ><template v-if="!draft && access.can('schemas:write')">
        <Button
          type="primary"
          :disabled="!ready"
          @click="edit()"
          >{{ t('schemas.create') }}</Button
        > </template
      ><template v-else-if="writable">
        <span
          v-if="dirty"
          class="muted"
          >{{ ui('有未保存的修改', 'Unsaved changes') }}</span
        >
        <Button
          :loading="saving"
          :disabled="!ready || recordChanged || (!!draft?.id && !dirty)"
          type="primary"
          form="shared-schema-form"
          html-type="submit"
          >{{ t('apIs.saveDraft') }}</Button
        >
      </template></template
    >
    <Alert
      v-if="actionError"
      type="error"
      >{{ actionError }}</Alert
    >
    <section
      v-if="!draft"
      ref="listSurface"
      class="panel list-surface"
    >
      <DataTable
        :action-column-width="152"
        v-model:page="listPage"
        v-model:page-size="listPageSize"
        :rows="data"
        :columns="[t('common.name'), t('schemas.revision'), t('common.actions')]"
        ><template #default="{ row, column }"
          ><template v-if="column === 0">{{ row.name }}</template
          ><template v-if="column === 1"
            ><template v-if="row.published_revision"
              ><code>{{ shortRevision(row.published_revision) }}</code
              ><CopyButton
                :value="row.published_revision"
                :name="t('schemas.revision')" /></template
            ><span
              class="muted"
              v-else
              >{{ ui('未发布', 'Unpublished') }}</span
            ></template
          >
          <template v-if="column === 2">
            <Button
              type="text"
              :disabled="!ready"
              :aria-label="
                t('rowActions.resource', {
                  action: t('schemas.inspect'),
                  name: row.name,
                  id: row.key,
                })
              "
              @click="edit(row)"
              >{{ t('rowActions.details') }}</Button
            ><Button
              type="text"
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
              >{{ t('workspace.publish') }}</Button
            >
          </template></template
        ><template #empty><EmptyState :description="t('schemas.empty')" /></template
      ></DataTable>
    </section>
    <section
      v-else
      tabindex="-1"
      class="panel padded schema-workspace"
      :aria-label="t('schemas.schema')"
    >
      <PageRefreshNotice :disabled="saving" />

      <Alert
        v-if="!ready || recordChanged"
        type="warning"
        role="status"
      >
        {{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}
      </Alert>
      <form
        id="shared-schema-form"
        @submit.prevent="save"
      >
        <fieldset
          class="schema-draft"
          :disabled="!writable || saving"
        >
          <div class="form-grid">
            <label
              >{{ t('common.name')
              }}<Input
                :placeholder="t('forms.nameExample')"
                v-model="draft.name"
                :input-attrs="{ 'aria-label': t('common.name'), required: true }"
            /></label>
            <div
              v-if="draft.id"
              class="stack"
            >
              <span>{{ t('schemas.key') }}</span>
              <div class="action-row">
                <code>{{ draft.key }}</code
                ><CopyButton
                  :value="draft.key"
                  :name="t('schemas.key')"
                />
              </div>
            </div>
            <label v-else
              >{{ t('schemas.key')
              }}<Input
                v-model="draft.key"
                placeholder="orders.details"
                :input-attrs="{ 'aria-label': t('schemas.key'), required: true }"
                ><template #suffix
                  ><SuggestKey
                    v-model="draft.key"
                    :name="draft.name"
                    :disabled="saving"
                    prefix="schema" /></template></Input></label
            ><label class="full"
              >{{ t('common.description')
              }}<Textarea
                :placeholder="t('forms.descriptionExample')"
                v-model="draft.description"
                :auto-size="{ minRows: 1, maxRows: 5 }"
            /></label>
          </div>
          <p class="muted">{{ t('schemas.pinHelp') }}</p>
          <SchemaEditor
            v-if="writable"
            inline
            workspace
            :schema="draft.definition"
            :label="t('schemas.definition')"
          />
          <CodePreview
            v-else
            :value="JSON.stringify(draft.definition, null, 2)"
            :title="t('schemas.definition')"
          />
        </fieldset>
      </form>
      <section
        v-if="impact && (impact.api_ids.length || impact.schema_keys.length)"
        class="schema-history"
      >
        <h2>{{ t('schemas.impact') }}</h2>
        <div
          class="action-row"
          v-if="impact.api_ids.length"
        >
          <span>API ({{ impact.api_ids.length }})</span>
          <Tag
            v-for="item in referencedAPIs"
            :key="item.id"
            >{{ item.name }}</Tag
          >
        </div>
        <div
          class="action-row"
          v-if="impact.schema_keys.length"
        >
          <span>Schema ({{ impact.schema_keys.length }})</span>
          <Tag
            v-for="key in impact.schema_keys"
            :key="key"
            >{{ data.find((row) => row.key === key)?.name ?? key }}</Tag
          >
        </div>
      </section>
      <section
        v-if="versions.length"
        class="schema-history"
      >
        <h2>{{ t('schemas.revisions') }} ({{ versions.length }})</h2>
        <details
          v-for="version in versions"
          :key="version.revision"
        >
          <summary>
            <code>{{ shortRevision(version.revision) }}</code>
          </summary>
          <div class="action-row">
            {{ t('schemas.revision')
            }}<CopyButton
              :value="version.revision"
              :name="t('schemas.revision')"
            />
          </div>
          <CodePreview
            :value="JSON.stringify(version.definition, null, 2)"
            :title="t('schemas.revisions')"
          />
        </details>
      </section>
    </section>
  </PageView>
</template>

<style scoped>
.schema-page {
  max-width: 1520px;
  width: 100%;
}
.schema-workspace,
.schema-draft,
.schema-history {
  display: grid;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
}
.schema-draft {
  margin: 0;
  border: 0;
  padding: 0;
  container: definition / inline-size;
}
.schema-draft .form-grid {
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 280px), 1fr));
}
.schema-draft .muted {
  margin: 0;
  line-height: 22px;
}
.schema-history,
.schema-draft > .schema-editor {
  border-top: 1px solid var(--color-border-2);
  padding-top: 20px;
}
@container definition (min-width:1080px) {
  .schema-draft .form-grid {
    grid-template-columns: 1fr 1fr 1.2fr;
  }
  .schema-draft .form-grid .full {
    grid-column: auto;
  }
}
</style>
