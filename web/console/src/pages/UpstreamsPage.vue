<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import EnableDialog from '../EnableDialog.vue'
import { useEnable } from '../useEnable'
import { admin } from '../consoleAPI'
import type { Upstream } from '../consoleAPI'

const { data, busy, error, refresh } = usePageData(
  async () => {
    const [upstreams, targets] = await Promise.all([
      admin.list<Upstream>('upstreams'),
      admin.list<string>('targets'),
    ])
    return { upstreams, targets }
  },
  { upstreams: [], targets: [] },
)
const upstreams = computed(() => data.value.upstreams)
const targets = computed(() => data.value.targets)
const { busy: saving, error: actionError, run } = useAction()
const record = ref<{ name: string; target: string }>()
function open() {
  actionError.value = ''
  record.value = { name: '', target: '' }
}
function save() {
  const entry = record.value
  if (!entry) return
  return run(async () => {
    await admin.send('upstreams', 'POST', entry)
    record.value = undefined
    void refresh()
  }, 'Changes saved')
}

const { pendingStatus, toggle, statusSaved } = useEnable(refresh)

const { search, matches } = useSearch()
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
      <Button type="primary" @click="open">Register upstream</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="Filter this list" aria-label="Filter this list" />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="upstreams.filter((r) => matches([r.name, r.target])).length"
          :rows="upstreams.filter((r) => matches([r.name, r.target]))"
          :columns="['Upstream name', 'Deployment target', 'Status', 'Actions']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong></template
            >
            <template v-if="column === 1"
              ><code>{{ r.target }}</code></template
            >
            <template v-if="column === 2"
              ><span class="pill" :class="r.enabled ? 'good' : ''">{{
                r.enabled ? 'Enabled' : 'Disabled'
              }}</span></template
            >
            <template v-if="column === 3"
              ><Button type="text" @click="toggle(r.id, r.name, r.enabled)">{{
                r.enabled ? 'Disable' : 'Enable'
              }}</Button></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? 'No matching upstreams' : 'No upstreams registered'"
          :detail="targets.length ? 'Select an upstream from the approved deployment targets.' : 'Add an upstream target to the deployment configuration first.'"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="'Register upstream'"
        submit="Register"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <label>Upstream name<input v-model="record.name" required maxlength="120" /></label>
        <label
          >Deployment target<select v-model="record.target" required>
            <option value="" disabled>Select target</option>
            <option v-for="target in targets" :key="target">{{ target }}</option></select
          ><small v-if="!targets.length">No upstream targets are defined in the deployment.</small></label
        > </Modal
      ><EnableDialog
        v-if="pendingStatus"
        entity="upstreams"
        :item="pendingStatus"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>
