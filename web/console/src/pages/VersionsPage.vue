<script setup lang="ts">
import { ref } from 'vue'
import { Button } from '@arco-design/web-vue'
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
function openRelease(id?: number) {
  actionError.value = ''
  record.value = { id, note: '' }
}
function save() {
  const entry = record.value
  if (!entry) return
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
    <section class="panel">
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
              ><span class="pill" :class="r.active ? 'good' : ''">{{
                r.active ? 'Active release' : 'Previous release'
              }}</span></template
            >
            <template v-if="column === 6"
              ><Button v-if="!r.active" type="text" @click="openRelease(r.id)">Roll back to this release</Button></template
            >
          </template>
        </DataTable>
        <EmptyState v-else title="No releases yet" detail="Publish an upstream or publish the enabled API drafts to create a release." />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="record.id ? 'Roll back to release #' + record.id : 'Publish a release'"
        :submit="record.id ? 'Confirm rollback' : 'Publish release'"
        :busy="saving"
        :error="actionError"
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
        <label>Notes<textarea v-model="record.note" rows="3" maxlength="500"></textarea></label>
      </Modal>
    </template>
  </PageView>
</template>
