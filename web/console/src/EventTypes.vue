<script setup lang="ts">
import { downloadWebhookBundle, readWebhookBundle } from './webhookBundles'
import { computed, ref } from 'vue'
import { Button, Checkbox, Input, Select } from '@arco-design/web-vue'
import { admin } from './consoleAPI'
import { useConsoleAccess } from './access'
import { t } from '../../shared/src/locale'
import { usePageData, useAction, type PageHeading } from '../../shared/src/pageData'
import { type ManagedEvent, eventLabel } from '../../shared/src/webhook'
import { confirmDiscard } from '../../shared/src/decision'
import { providePageVisibility } from '../../shared/src/pageVisibility'
import Modal from '../../shared/src/Modal.vue'
import CodePreview from '../../shared/src/CodePreview.vue'
import SchemaEditor from './api/SchemaEditor.vue'
import DataTable from '../../shared/src/DataTable.vue'
import PageView from '../../shared/src/PageView.vue'
defineProps<{ heading: PageHeading }>()
type Choice = { id: string; name: string }
const access = useConsoleAccess()
const { data, status, refresh, error } = usePageData(
  () => admin.list<ManagedEvent>('event-types'),
  [],
)
providePageVisibility(status, refresh)
const { run, busy, error: issue } = useAction()
const action = ref<'importType' | 'publisher' | 'create' | 'grants' | 'publish' | 'details'>()
const draft = ref<ManagedEvent>()
const groups = ref<Choice[]>([])
const sources = ref<Choice[]>([])
const developers = ref<Choice[]>([])
const applications = ref<Choice[]>([])
type Permission = { scope: string; resource_kind: string; resource_id: string }
const publisher = ref({ enabled: false, developers: [] as string[], applications: [] as string[] })
const snapshot = () => JSON.stringify([draft.value, publisher.value])
function permissionPath(source: string) {
  return 'management-clients/' + source + '/resource-permissions'
}
function publisherScope(items: Permission[], id: string) {
  const ids = (kind: string) =>
    items
      .filter((item) => item.scope === 'events:publish' && item.resource_kind === kind)
      .map((item) => item.resource_id)
  return {
    enabled: ids('event_type').includes(id),
    developers: ids('developer'),
    applications: ids('application'),
  }
}
let original = ''
async function savePublisher(id: string, source: string) {
  const latest = await admin.list<Permission>(permissionPath(source))
  if (original !== JSON.stringify(publisherScope(latest, id))) throw new Error(t('wh.conflict'))
  const permissions = latest.filter(
    (p) =>
      p.scope !== 'events:publish' ||
      (!['developer', 'application'].includes(p.resource_kind) &&
        !(p.resource_kind === 'event_type' && p.resource_id === id)),
  )
  function add(resource_kind: string, ids: string[]) {
    for (const resource_id of ids)
      permissions.push({ scope: 'events:publish', resource_kind, resource_id })
  }
  if (publisher.value.enabled) add('event_type', [id])
  add('developer', publisher.value.developers)
  add('application', publisher.value.applications)
  await admin.send('resource-permissions', 'PUT', {
    actor_type: 'management_client',
    actor_key: source,
    permissions,
  })
}
let baseline = ''
const ready = computed(() => status.value === 'ready')
const choices = (items: Choice[]) => items.map((i) => ({ label: i.name, value: i.id }))
async function canLeave() {
  return (
    !busy.value &&
    (!action.value || baseline === snapshot() || (await confirmDiscard(t('draftSafety.discard'))))
  )
}
defineExpose({
  canLeave,
  hasUnsaved: () => busy.value || (!!action.value && baseline !== snapshot()),
})
async function close() {
  if (await canLeave()) {
    action.value = undefined
    draft.value = undefined
    issue.value = ''
  }
}
const imported = ref<Record<string, unknown>>()
function inspect(event: Event) {
  imported.value = undefined
  const file = (event.currentTarget as HTMLInputElement).files?.[0]
  if (!file) return
  return run(async () => {
    imported.value = await readWebhookBundle(file, 'EventType')
  })
}
function download(row: ManagedEvent) {
  return run(() => downloadWebhookBundle('event-types/' + row.id, row.key + '.' + row.version))
}
function open(next: NonNullable<typeof action.value>, item?: ManagedEvent) {
  return run(async () => {
    if (next === 'create' || next === 'importType') {
      imported.value = undefined
      ;[groups.value, sources.value] = await Promise.all([
        admin.list<Choice>('api-groups'),
        admin
          .list<Choice & { scopes: string[]; enabled: boolean }>('management-clients')
          .then((items) => items.filter((c) => c.enabled && c.scopes.includes('events:publish'))),
      ])
    }
    if (next === 'publisher' && item?.source_id) {
      const [items, devs, apps] = await Promise.all([
        admin.list<Permission>(permissionPath(item.source_id)),
        admin.list<Choice>('developers'),
        admin.list<Choice>('applications'),
      ])
      publisher.value = publisherScope(items, item.id)
      original = JSON.stringify(publisher.value)
      developers.value = devs
      applications.value = apps
    }
    if (next === 'grants') developers.value = await admin.list<Choice>('developers')
    draft.value = item
      ? JSON.parse(JSON.stringify(item))
      : {
          id: '',
          key: '',
          version: 'v1',
          group_id: '',
          source_id: '',
          schema: { type: 'object', properties: {} },
          developer_ids: [],
          published: false,
        }
    if (next === 'create' && item) {
      draft.value!.version = ''
      draft.value!.id = ''
    }
    if (next === 'grants') draft.value!.developer_ids ??= []
    baseline = snapshot()
    action.value = next
  })
}
function save() {
  const row = draft.value
  if (!row || !ready.value) return
  return run(async () => {
    const { key, version, group_id, source_id, schema, developer_ids } = row
    switch (action.value) {
      case 'importType':
        if (!imported.value) return
        await admin.send('event-types/import', 'POST', {
          bundle: imported.value,
          group_id,
          source_id,
        })
        imported.value = undefined
        break
      case 'create':
        await admin.send('event-types', 'POST', { key, version, group_id, source_id, schema })
        break
      case 'publisher':
        if (!source_id) return
        await savePublisher(row.id, source_id)
        break
      case 'publish':
        await admin.send('event-types/' + row.id + '/publish', 'POST', {})
        break
      case 'grants':
        await admin.send('event-types/' + row.id + '/grants', 'PUT', { developer_ids })
        break
      default:
        return
    }
    action.value = undefined
    draft.value = undefined
    await refresh()
  })
}
</script>
<template>
  <PageView
    :title="heading.title"
    :load-status="status"
    :load-error="error"
    :error="action ? '' : issue"
    :reload="refresh"
    :reload-disabled="!!action || busy"
  >
    <template #actions
      ><Button
        v-if="access.isAdmin()"
        type="primary"
        :disabled="!ready || busy"
        @click="open('create')"
        >{{ t('wh.create') }}</Button
      ><Button
        v-if="access.isAdmin()"
        :disabled="busy || !ready"
        @click="open('importType')"
        >{{ t('wh.importType') }}</Button
      ></template
    >
    <DataTable
      :rows="data"
      :columns="[
        t('wh.key'),
        t('wh.version'),
        t('wh.source'),
        t('wh.grants'),
        t('common.status'),
        t('common.actions'),
      ]"
    >
      <template #default="{ row, column }">
        <code v-if="column === 0">{{ row.key }}</code>
        <code v-if="column === 1">{{ row.version }}</code>
        <code v-if="column === 2">{{ row.source_id || '-' }}</code>
        <span v-if="column === 3">{{
          access.isAdmin() ? (row.developer_ids?.length ?? 0) : '-'
        }}</span>
        <span v-if="column === 4">{{ t(row.published ? 'wh.published' : 'wh.draft') }}</span>
        <div
          v-if="column === 5"
          class="action-row"
        >
          <Button
            v-if="access.isAdmin() && row.published"
            :disabled="busy || !ready"
            @click="download(row)"
            >{{ t('apiBundles.downloadBundle') }}</Button
          >
          <Button
            :disabled="busy || !ready"
            @click="open('details', row)"
            >{{ t('wh.details') }}</Button
          >
          <Button
            v-if="!row.published && access.can('events:manage', 'event_type', row.id)"
            :disabled="busy || !ready"
            @click="open('publish', row)"
            >{{ t('wh.publish') }}</Button
          >
          <Button
            v-if="access.isAdmin()"
            :disabled="busy || !ready"
            @click="open('publisher', row)"
            >{{ t('wh.publisher') }}</Button
          >
          <Button
            v-if="row.published && access.isAdmin()"
            :disabled="busy || !ready"
            @click="open('grants', row)"
            >{{ t('wh.grants') }}</Button
          >
        </div>
      </template></DataTable
    >
    <template #dialogs>
      <Modal
        v-if="draft && action"
        wide
        :busy="busy"
        :title="t(`wh.${action}`)"
        :submit="
          action === 'details'
            ? undefined
            : action === 'publish'
              ? t('wh.publish')
              : t('common.save')
        "
        :submit-disabled="
          !ready ||
          (action === 'importType' && !imported) ||
          ((action === 'create' || action === 'importType') &&
            (!draft.group_id || !draft.source_id))
        "
        :error="issue"
        @close="close"
        @submit="save"
      >
        <template v-if="action === 'create' || action === 'importType'">
          <template v-if="action === 'importType'">
            <p>{{ t('wh.importTypeHint') }}</p>
            <input
              type="file"
              accept="application/json,.json"
              :disabled="busy"
              @change="inspect"
            />
            <CodePreview
              v-if="imported"
              :title="t('wh.schema')"
              :value="JSON.stringify(imported, null, 2)"
            />
          </template>
          <template v-else>
            <label
              >{{ t('wh.key')
              }}<Input
                v-model.trim="draft.key"
                placeholder="order.created"
                :input-attrs="{ required: true }"
            /></label>
            <label
              >{{ t('wh.version')
              }}<Input
                v-model.trim="draft.version"
                placeholder="v1"
                :input-attrs="{ required: true, pattern: '[a-zA-Z0-9][a-zA-Z0-9._\\-]{0,39}' }"
            /></label>
          </template>
          <div class="control-field">
            <span>{{ t('wh.apiGroup') }}</span>
            <Select
              :aria-label="t('wh.apiGroup')"
              allow-search
              v-model="draft.group_id"
              :options="choices(groups)"
            />
          </div>
          <div class="control-field">
            <span>{{ t('wh.source') }}</span>
            <Select
              :aria-label="t('wh.source')"
              allow-search
              v-model="draft.source_id"
              :options="choices(sources)"
            />
          </div>
          <p>{{ t('wh.sourceHint') }}</p>
          <SchemaEditor
            v-if="action === 'create'"
            :schema="draft.schema"
            :label="t('wh.schema')"
          />
        </template>
        <template v-else>
          <h3>{{ eventLabel(draft) }}</h3>
          <template v-if="action === 'publisher'">
            <p>{{ t('wh.source') }} · {{ draft.source_id }}</p>
            <p>{{ t('wh.publisherHint') }}</p>
            <Checkbox v-model="publisher.enabled">{{ eventLabel(draft) }}</Checkbox>
            <div class="control-field">
              <span>{{ t('wh.developer') }}</span>
              <Select
                :aria-label="t('wh.developer')"
                allow-search
                multiple
                v-model="publisher.developers"
                :options="choices(developers)"
              />
            </div>
            <div class="control-field">
              <span>{{ t('wh.apps') }}</span>
              <Select
                :aria-label="t('wh.apps')"
                allow-search
                multiple
                v-model="publisher.applications"
                :options="choices(applications)"
              />
            </div>
          </template>
          <template v-else-if="action === 'grants'">
            <p>{{ t('wh.grantHint') }}</p>
            <Select
              multiple
              allow-search
              v-model="draft.developer_ids"
              :options="choices(developers)"
              :placeholder="t('wh.developer')"
            />
          </template>
          <template v-else>
            <p>{{ t('wh.apiGroup') }} · {{ draft.group_id }}</p>
            <p v-if="draft.source_id">{{ t('wh.source') }} · {{ draft.source_id }}</p>
            <p>{{ t('wh.immutable') }}</p>
            <CodePreview
              :value="JSON.stringify(draft.schema, null, 2)"
              :title="t('wh.schema')"
            />
            <Button
              v-if="action === 'details' && access.isAdmin()"
              @click="open('create', draft)"
              >{{ t('wh.nextVersion') }}</Button
            >
          </template>
        </template>
      </Modal>
    </template>
  </PageView>
</template>
