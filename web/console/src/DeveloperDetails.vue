<script setup lang="ts">
import { computed, ref } from 'vue'
import { Alert, Button, Card, FormItem, Input, Tag } from '@arco-design/web-vue'
import APISelection from '../../shared/src/APISelection.vue'
import DataTable from '../../shared/src/DataTable.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import Modal from '../../shared/src/Modal.vue'
import PageView from '../../shared/src/PageView.vue'
import { timestamp } from '../../shared/src/api'
import type { APIRoute } from '../../shared/src/api'
import { useAction, usePageData } from '../../shared/src/pageData'
import DeveloperForm from './DeveloperForm.vue'
import EnableDialog from './EnableDialog.vue'
import TemporaryLoginDialog from './TemporaryLogin.vue'
import { admin } from './consoleAPI'
import type { DeveloperDetail, DeveloperProfile, TemporaryLogin } from './consoleAPI'
import { useEnable } from './useEnable'

const props = defineProps<{ id: string; apis: APIRoute[] }>()
const emit = defineEmits<{ back: [] }>()
const path = 'developers/' + props.id
const { data: developer, busy, error, refresh } = usePageData(() => admin.get<DeveloperDetail>(path), undefined)
const { busy: saving, error: actionError, run } = useAction()
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)
const profile = ref<DeveloperProfile>()
const apiIDs = ref<string[]>()
const login = ref<TemporaryLogin>()
type AccountAction = 'set_email' | 'set_enabled' | 'reset_password' | 'revoke_sessions'
const account = ref<{ action: AccountAction; enabled: boolean; email: string }>()
const accountCopy = computed(() => {
  switch (account.value?.action) {
    case 'set_email': return { title: 'Change sign-in email', confirm: 'Save email', detail: 'Changing the sign-in email ends existing portal sessions.' }
    case 'set_enabled': return account.value.enabled
      ? { title: 'Enable portal login', confirm: 'Enable login', detail: 'Allow this developer to sign in to the portal.' }
      : { title: 'Disable portal login', confirm: 'Disable login', detail: 'End portal sessions and block sign-in. Existing application credentials remain usable subject to current API access.' }
    case 'reset_password': return { title: 'Reset developer password', confirm: 'Generate temporary password', detail: 'End existing portal sessions and issue a temporary password for the next sign-in.' }
    case 'revoke_sessions': return { title: 'Revoke portal sessions', confirm: 'Revoke sessions', detail: 'Sign out this developer on every device.' }
    default: return undefined
  }
})
const apiNames = computed(() => new Map(props.apis.map((api) => [api.id, api.name])))
const removed = computed(() => new Set(developer.value?.api_ids.filter((id) => !apiIDs.value?.includes(id))))
const affected = computed(() =>
  developer.value?.applications.filter((app) => app.api_ids.some((id) => removed.value.has(id))) ?? [],
)

function editProfile() {
  const row = developer.value
  if (!row) return
  actionError.value = ''
  profile.value = { name: row.name, kind: row.kind, contact: row.contact, phone: row.phone, note: row.note }
}

function editGrants() {
  actionError.value = ''
  apiIDs.value = [...(developer.value?.api_ids ?? [])]
}

function openAccount(action: AccountAction) {
  const row = developer.value
  if (!row) return
  actionError.value = ''
  account.value = { action, email: row.email, enabled: !row.account_enabled }
}

function saveProfile() {
  return run(async () => {
    await admin.send(path, 'PUT', profile.value)
    profile.value = undefined
    await refresh()
  }, 'Developer updated')
}

function saveGrants() {
  return run(async () => {
    await admin.send(path + '/apis', 'PUT', { api_ids: apiIDs.value })
    apiIDs.value = undefined
    await refresh()
  }, 'Direct grants updated')
}

function saveAccount() {
  const operation = account.value
  if (!operation) return
  const data = operation.action === 'set_email' ? { action: operation.action, email: operation.email }
    : operation.action === 'set_enabled' ? { action: operation.action, enabled: operation.enabled }
    : { action: operation.action }
  return run(async () => {
    const credentials = await admin.send<TemporaryLogin | undefined>(path + '/account', 'POST', data)
    account.value = undefined
    login.value = credentials
    await refresh()
  }, operation.action === 'reset_password' ? undefined : 'Developer account updated')
}
</script>

<template>
  <PageView :title="developer?.name ?? 'Developer'" description="Manage this developer's profile, account, and API grants." :busy="busy" :error="error" :reload="refresh">
    <template #actions><Button @click="emit('back')">All developers</Button></template>

    <template v-if="developer">
      <Card title="Developer profile" class="developer-card">
        <div class="action-row">
          <Tag :color="developer.enabled ? 'green' : 'red'">{{ developer.enabled ? 'Developer enabled' : 'Developer disabled' }}</Tag>
        </div>
        <dl class="developer-fields">
          <div><dt>Type</dt><dd>{{ developer.kind === 'organization' ? 'Organization' : 'Individual' }}</dd></div>
          <div><dt>Contact</dt><dd>{{ developer.contact || '—' }}</dd></div>
          <div><dt>Phone</dt><dd>{{ developer.phone || '—' }}</dd></div>
          <div><dt>Created</dt><dd>{{ timestamp(developer.created_at) }}</dd></div>
          <div v-if="developer.note"><dt>Notes</dt><dd>{{ developer.note }}</dd></div>
        </dl>
        <div class="action-row">
          <Button @click="editProfile">Edit developer</Button>
          <Button :status="developer.enabled ? 'danger' : 'normal'" @click="toggle(developer.id, developer.name, developer.enabled)">
            {{ developer.enabled ? 'Disable developer' : 'Enable developer' }}
          </Button>
        </div>
      </Card>
      <Card title="Portal login" class="developer-card">
        <div class="action-row">
          <Tag :color="developer.account_enabled ? 'green' : 'red'">{{ developer.account_enabled ? 'Login enabled' : 'Login disabled' }}</Tag>
          <Tag v-if="developer.must_change_password" color="orange">Temporary password</Tag>
        </div>
        <dl class="developer-fields">
          <div><dt>Sign-in email</dt><dd>{{ developer.email }}</dd></div>
          <div v-if="developer.temporary_password_expires_at">
            <dt>Temporary password expiry</dt><dd>{{ timestamp(developer.temporary_password_expires_at) }}</dd>
          </div>
        </dl>
        <div class="action-row">
          <Button @click="openAccount('set_email')">Change email</Button>
          <Button @click="openAccount('reset_password')">Reset password</Button>
          <Button @click="openAccount('revoke_sessions')">Revoke sessions</Button>
          <Button :status="developer.account_enabled ? 'danger' : 'normal'" @click="openAccount('set_enabled')">
            {{ developer.account_enabled ? 'Disable login' : 'Enable login' }}
          </Button>
        </div>
      </Card>
      <Card title="Direct API grants" class="developer-card">
        <template #extra><Button @click="editGrants">Edit API grants</Button></template>
        <ul v-if="developer.api_ids.length" class="developer-list">
          <li v-for="id in developer.api_ids" :key="id">{{ apiNames.get(id) ?? id }}</li>
        </ul>
        <p v-else>This developer has no API grants.</p>
      </Card>
      <Card title="Applications" class="developer-card" :body-style="{ padding: 0 }">
        <template #extra><a href="#applications">Manage applications</a></template>
        <DataTable v-if="developer.applications?.length" :rows="developer.applications" :columns="['Application', 'Status', 'Selected APIs']">
          <template #default="{ row, column }">
            <template v-if="column === 0"><strong>{{ row.name }}</strong><small><code>{{ row.id }}</code></small></template>
            <Tag v-if="column === 1" :color="row.enabled ? 'green' : 'red'">{{ row.enabled ? 'Enabled' : 'Disabled' }}</Tag>
            <template v-if="column === 2">{{ row.api_ids.map((id) => apiNames.get(id) ?? id).join(', ') || '—' }}</template>
          </template>
        </DataTable>
        <EmptyState v-else title="No applications yet" detail="Applications created in the portal will appear here." />
      </Card>
    </template>

    <template #dialogs>
      <Modal v-if="profile" title="Edit developer" submit="Save developer" :busy="saving" :error="actionError" @close="profile = undefined" @submit="saveProfile">
        <DeveloperForm :profile="profile" />
      </Modal>
      <Modal v-if="apiIDs" title="Edit API grants" submit="Save grants" :busy="saving" :error="actionError" wide @close="apiIDs = undefined" @submit="saveGrants">
        <APISelection v-model="apiIDs" :apis="apis" legend="Direct API grants" empty="Create APIs before assigning grants." />
        <template v-if="affected.length">
          <Alert type="warning">Removing these grants immediately removes access from {{ affected.length === 1 ? 'this application' : 'these applications' }}.</Alert>
          <ul class="developer-list"><li v-for="app in affected" :key="app.id">{{ app.name }}</li></ul>
        </template>
      </Modal>
      <Modal v-if="account && accountCopy" :title="accountCopy.title" :submit="accountCopy.confirm" :busy="saving" :error="actionError" @close="account = undefined" @submit="saveAccount">
        <p>{{ accountCopy.detail }}</p>
        <FormItem v-if="account.action === 'set_email'" label="Sign-in email" required><Input v-model.trim="account.email" :input-attrs="{ type: 'email', required: true, 'aria-label': 'Sign-in email' }" /></FormItem>
      </Modal>
      <TemporaryLoginDialog v-if="login" :login="login" @close="login = undefined" />
      <EnableDialog v-if="pendingStatus" entity="developers" :item="pendingStatus" @close="pendingStatus = undefined" @saved="statusSaved" />
    </template>
  </PageView>
</template>

<style scoped>
.developer-card + .developer-card { margin-top: 16px; }
.developer-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 180px), 1fr));
  gap: 12px;
  margin-block: 14px;
}
.developer-fields dt {
  color: var(--muted);
  font-size: 12px;
}
.developer-fields dd {
  margin: 4px 0 0;
  overflow-wrap: anywhere;
}
.developer-list {
  padding-inline-start: 20px;
}
</style>
