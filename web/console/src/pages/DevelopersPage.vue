<script setup lang="ts">
import { ref } from 'vue'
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
import type { Developer } from '../consoleAPI'
const { data: developers, busy, error, refresh } = usePageData(() => admin.list<Developer>('developers'), [])
const { busy: saving, error: actionError, run } = useAction()
const record = ref<{ name: string; email: string; kind: string }>()
const reinvite = ref<Developer>()
const secret = ref('')
function openDeveloper() {
  actionError.value = ''
  record.value = { name: '', email: '', kind: 'individual' }
}
function openInvite(row: Developer) {
  actionError.value = ''
  reinvite.value = row
}
function save() {
  const entry = record.value
  const existing = reinvite.value
  if (!entry && !existing) return
  return run(async () => {
    const invite = existing
      ? await admin.send<{ invite_token: string }>('developers/' + existing.id + '/invite', 'POST')
      : await admin.send<{ invite_token: string }>('developers', 'POST', entry)
    record.value = undefined
    reinvite.value = undefined
    secret.value = invite.invite_token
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
      <Button type="primary" @click="openDeveloper">Invite developer</Button>
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" placeholder="Filter this list" aria-label="Filter this list" />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="developers.filter((r) => matches([r.name, r.email])).length"
          :rows="developers.filter((r) => matches([r.name, r.email]))"
          :columns="['Name / Email', 'Type', 'Status', 'Actions']"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong
              ><small>{{ r.email }}</small></template
            >
            <template v-if="column === 1">{{ r.kind === 'organization' ? 'Organization' : 'Individual' }}</template>
            <template v-if="column === 2"
              ><span class="pill" :class="r.enabled ? 'good' : ''">{{
                r.enabled ? 'Enabled' : 'Disabled'
              }}</span></template
            >
            <template v-if="column === 3"
              ><div class="table-actions">
                <Button v-if="r.invite_pending && r.enabled" type="text" @click="openInvite(r)"
                  >Invite again</Button
                ><Button type="text" @click="toggle(r.id, r.name, r.enabled)">{{
                  r.enabled ? 'Disable' : 'Enable'
                }}</Button>
              </div></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? 'No matching developers' : 'No developers yet'"
          detail="Invite individuals or organizations to the Developer Portal."
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="'Invite developer'"
        submit="Generate invitation"
        :busy="saving"
        :error="actionError"
        @close="record = undefined"
        @submit="save"
      >
        <label>Name<input v-model="record.name" required maxlength="120" /></label>
        <label>Email<input v-model="record.email" required type="email" /></label>
        <label
          >Type<select v-model="record.kind">
            <option value="individual">Individual</option>
            <option value="organization">Organization</option>
          </select></label
        > </Modal
      ><Modal
        v-if="reinvite"
        :title="'Reissue invitation'"
        submit="Generate invitation"
        :busy="saving"
        :error="actionError"
        @close="reinvite = undefined"
        @submit="save"
      >
        <p>
          Generate a new invitation token for <strong>{{ reinvite.email }}</strong>. They can redeem it and sign in to their account.
        </p>
      </Modal>
      <Modal v-if="secret" title="Developer invitation token" :busy="false" @close="secret = ''">
        <div class="secret-values">
          <p>Shown only once. Share the token securely. The developer can redeem it from the portal.</p>
          <code class="code-block">{{ secret }}</code>
        </div> </Modal
      ><EnableDialog
        v-if="pendingStatus"
        entity="developers"
        :item="pendingStatus"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>
