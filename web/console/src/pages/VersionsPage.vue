<script setup lang="ts">
import { ref } from 'vue'
import { Button, Card, Collapse, CollapseItem, Spin, Tag, Textarea } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Version } from '../consoleAPI'
const { data: versions, busy, error, refresh } = usePageData(() => admin.list<Version>('versions'), [])
const { busy: saving, error: actionError, run } = useAction()
const record = ref<{ id?: number; note: string }>()
type RouteChange = { id: string; name: string; method: string; path: string; fields?: string[]; exposed_fields?: string[] }
interface ReleaseDiff {
  active_version: number
  version_id?: number
  added: RouteChange[]
  changed: RouteChange[]
  removed: RouteChange[]
  validation_error?: string
}
const diff = ref<ReleaseDiff>()
function openRelease(id?: number) {
  diff.value = undefined
  record.value = { id, note: '' }
  return run(async () => {
    diff.value = await admin.get(id ? 'versions/' + id + '/diff' : 'publish/diff')
  })
}
function save() {
  const entry = record.value
  if (!entry || !diff.value || diff.value.validation_error) return
  return run(async () => {
    await admin.send(entry.id ? 'versions/' + entry.id + '/rollback' : 'publish', 'POST', {
      note: entry.note,
    })
    record.value = undefined
    void refresh()
  }, 'Changes saved')
}
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <template #actions>
      <Button type="primary" @click="openRelease()">Publish release</Button>
    </template>
    <Card title="Release history" :body-style="{ padding: 0 }">
      <div class="table-wrap">
        <DataTable
          v-if="versions.length"
          :rows="versions"
          :columns="['Release', 'Time / Notes', 'Published by', 'Routes', 'Upstreams', 'Status', 'Actions']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>#{{ r.id }}</strong></template
            >
            <template v-if="column === 1"
              >{{ timestamp(r.created_at) }}<small>{{ r.note || '—' }}</small></template
            >
            <template v-if="column === 2">{{ r.actor }}</template>
            <template v-if="column === 3">{{ r.route_count }}</template>
            <template v-if="column === 4">{{ r.upstream_count }}</template>
            <template v-if="column === 5"
              ><Tag :color="r.active ? 'green' : undefined">{{ r.active ? 'Active release' : 'Previous release' }}</Tag></template
            >
            <template v-if="column === 6"
              ><Button v-if="!r.active" type="text" @click="openRelease(r.id)">Roll back to this release</Button></template
            >
          </template>
        </DataTable>
        <EmptyState v-else title="No releases yet" detail="Publish an upstream or publish the enabled API drafts to create a release." />
      </div>
    </Card>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="record.id ? 'Roll back to release #' + record.id : 'Publish a release'"
        :submit="diff && !diff.validation_error ? (record.id ? 'Confirm rollback' : 'Publish release') : undefined"
        :busy="saving"
        :error="actionError || diff?.validation_error"
        wide
        @close="record = undefined"
        @submit="save"
      >
        <p class="muted">
          {{
            record.id
              ? 'Restore this release’s routes and upstreams. Current grants, availability, and signing keys still apply.'
              : 'Publish the enabled API drafts using the currently published upstreams.'
          }}
        </p>
        <div v-if="saving && !diff" class="diff-loading" role="status"><Spin /> Loading release changes…</div>
        <template v-if="diff">
          <p>Comparing against {{ diff.active_version ? 'active release #' + diff.active_version : 'an empty release' }}.</p>
          <Collapse :default-active-key="['Added', 'Changed', 'Removed']">
          <CollapseItem v-for="(rows, label) in { Added: diff.added, Changed: diff.changed, Removed: diff.removed }" :key="label" :header="`${label} · ${rows.length}`" class="diff-group">
            <p v-if="!rows.length" class="muted">None</p>
            <ul v-else>
              <li v-for="row in rows" :key="row.id">
                <strong>{{ row.name }}</strong>
                <code>{{ row.method }} {{ row.path }}</code>
                <small v-if="row.fields?.length">{{ row.fields.join(', ') }}</small>
                <div v-if="row.exposed_fields?.length" class="action-row">
                  <Tag color="orange">New public response fields</Tag>
                  <code v-for="field in row.exposed_fields" :key="field">{{ field }}</code>
                </div>
              </li>
            </ul>
          </CollapseItem>
          </Collapse>
        </template>
        <label>Notes<Textarea v-model="record.note" :auto-size="{ minRows: 3 }" :max-length="500" :textarea-attrs="{ 'aria-label': 'Notes' }" /></label>
      </Modal>
    </template>
  </PageView>
</template>

<style scoped>
.diff-loading { display: flex; align-items: center; gap: 8px; }
.diff-group ul {
  list-style: none;
}
.diff-group li {
  display: grid;
  gap: 4px;
  padding-block: 6px;
}
</style>
