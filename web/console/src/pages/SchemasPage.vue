<script setup lang="ts">
import PageRefreshNotice from '../../../shared/src/PageRefreshNotice.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Button, Input, Textarea, Alert, Tag } from '@arco-design/web-vue'
import PageView from '../../../shared/src/PageView.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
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
const listPage = ref(1)
const schemaWorkspace = ref<HTMLElement>()
let listPosition: { top: number; trigger: string | null } | undefined
watch(draft, (value, previous) => {
  if (value && !previous) {
    listPosition = {
      top: window.scrollY,
      trigger: document.activeElement?.getAttribute('aria-label') ?? null,
    }
    void nextTick(() => {
      window.scrollTo(0, 0)
      schemaWorkspace.value?.focus({ preventScroll: true })
    })
  } else if (!value && previous && listPosition) {
    const { top, trigger } = listPosition
    listPosition = undefined
    void nextTick(() => {
      Array.from(document.querySelectorAll<HTMLButtonElement>('button[aria-label]'))
        .find((button) => button.getAttribute('aria-label') === trigger)
        ?.focus({ preventScroll: true })
      window.scrollTo(0, top)
    })
  }
})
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
    :title="draft ? draft.name || t('schemas.create') : heading.title"
    :description="heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
    ><template #actions
      ><Button
        v-if="draft"
        :disabled="saving"
        @click="closeEditor"
        >{{ t('schemas.backToList') }}</Button
      >
      <Button
        v-else-if="access.can('schemas:write')"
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
    <section
      v-if="!draft"
      class="panel"
    >
      <EmptyState
        v-if="!data.length"
        :description="t('schemas.empty')"
      >
        <Button
          v-if="access.can('schemas:write')"
          type="text"
          :disabled="!ready"
          @click="edit()"
          >{{ t('schemas.create') }}</Button
        >
      </EmptyState>
      <DataTable
        v-else
        v-model:page="listPage"
        :rows="data"
        :columns="[t('common.name'), t('schemas.revision'), t('common.actions')]"
        ><template #default="{ row, column }"
          ><template v-if="column === 0"
            ><strong>{{ row.name }}</strong
            ><small>{{ row.key }}</small></template
          ><code v-if="column === 1">{{ row.published_revision ?? '-' }}</code>
          <div
            v-if="column === 2"
            class="action-row"
          >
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
              >{{ t('schemas.inspect') }}</Button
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
              >{{ t('schemas.publish') }}</Button
            >
          </div></template
        ></DataTable
      >
    </section>
    <section
      v-else
      ref="schemaWorkspace"
      tabindex="-1"
      class="panel padded schema-workspace"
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
      <form
        id="shared-schema-form"
        @submit.prevent="save"
      >
        <fieldset
          class="schema-draft"
          :disabled="!!draft.id && !access.can('schemas:write', 'schema', draft.id)"
        >
          <div class="form-grid">
            <label
              >{{ t('common.name')
              }}<Input
                :placeholder="t('forms.nameExample')"
                v-model="draft.name"
                :input-attrs="{ 'aria-label': t('common.name'), required: true }" /></label
            ><label
              >{{ t('schemas.key')
              }}<Input
                v-model="draft.key"
                placeholder="orders.details"
                :readonly="!!draft.id"
                :input-attrs="{ 'aria-label': t('schemas.key'), required: !draft.id }" /></label
            ><label class="full"
              >{{ t('common.description')
              }}<Textarea
                :placeholder="t('forms.descriptionExample')"
                v-model="draft.description"
            /></label>
          </div>
          <SchemaEditor
            v-if="!draft.id || access.can('schemas:write', 'schema', draft.id)"
            :schema="draft.definition"
            :label="t('schemas.definition')"
          />
          <pre
            v-else
            class="code-block"
            >{{ JSON.stringify(draft.definition, null, 2) }}</pre
          >
        </fieldset>
      </form>
      <Alert
        v-if="actionError"
        type="error"
        >{{ actionError }}</Alert
      >
      <section v-if="impact">
        <h3>{{ t('schemas.impact') }}</h3>
        <p>{{ t('schemas.noAutoUpdate') }}</p>
        <pre class="code-block">{{ JSON.stringify(impact, null, 2) }}</pre>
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
          <pre class="code-block">{{ JSON.stringify(version.definition, null, 2) }}</pre>
        </details>
      </section>
      <footer
        v-if="!draft.id || access.can('schemas:write', 'schema', draft.id)"
        class="action-row schema-actions"
      >
        <Button
          :disabled="saving"
          @click="closeEditor"
          >{{ t('common.cancel') }}</Button
        >
        <Button
          :loading="saving"
          :disabled="!ready || recordChanged"
          type="primary"
          form="shared-schema-form"
          html-type="submit"
          >{{ t('apIs.saveDraft') }}</Button
        >
      </footer>
    </section>
  </PageView>
</template>

<style scoped>
.schema-workspace {
  display: grid;
  width: min(100%, 960px);
  gap: 16px;
}
.schema-actions {
  position: sticky;
  bottom: 0;
  justify-content: end;
  background: var(--color-bg-2);
  border-top: 1px solid var(--line);
  padding-block: 12px;
}
@media (max-height: 600px) {
  .schema-actions {
    position: static;
  }
}
.schema-draft {
  display: grid;
  gap: 16px;
  min-width: 0;
}
</style>
