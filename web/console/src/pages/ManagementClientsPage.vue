<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import Modal from '../../../shared/src/Modal.vue'
import PageView from '../../../shared/src/PageView.vue'
import { timestamp } from '../../../shared/src/api'
import { useAction, usePageData, type PageHeading } from '../../../shared/src/pageData'
import { admin } from '../consoleAPI'

defineProps<{ heading: PageHeading }>()

interface ClientPolicy {
  name: string
  description: string
  enabled: boolean
  allow_rest: boolean
  allow_mcp: boolean
  scopes: string[]
  allowed_cidrs: string[]
  requests_per_minute: number
}
interface ManagementClient extends ClientPolicy {
  id: string
  client_id: string
}
interface Credential {
  id: string
  created_at: string
  expires_at: string
  revoked_at?: string
}
interface IssuedCredential {
  client_id: string
  client_secret: string
  expires_at: string
}

const { data, busy, error, refresh } = usePageData(async () => {
  const [clients, scopes, endpoints] = await Promise.all([
    admin.list<ManagementClient>('management-clients'),
    admin.list<string>('management-scopes'),
    admin.get<{ origin: string }>('management-endpoints'),
  ])
  return { clients, scopes, origin: endpoints.origin }
}, { clients: [], scopes: [], origin: '' })
const { busy: saving, error: actionError, run } = useAction()
const editor = ref<{ id?: string; policy: ClientPolicy }>()
const cidrs = ref('')
const selected = ref<ManagementClient>()
const credentials = ref<Credential[]>([])
const issued = ref<IssuedCredential>()
const expiresInDays = ref(180)
const revokeTarget = ref<Credential>()
const scopeGroups = computed(() => {
  const groups: Record<string, string[]> = {}
  for (const scope of data.value.scopes) {
    const group = scope.split(':')[0] || 'Other'
    const entries = groups[group] ?? []
    entries.push(scope)
    groups[group] = entries
  }
  return groups
})

function edit(client?: ManagementClient) {
  actionError.value = ''
  const policy: ClientPolicy = client ? {
    name: client.name,
    description: client.description,
    enabled: client.enabled,
    allow_rest: client.allow_rest,
    allow_mcp: client.allow_mcp,
    scopes: [...client.scopes],
    allowed_cidrs: [...(client.allowed_cidrs || [])],
    requests_per_minute: client.requests_per_minute,
  } : {
    name: '', description: '', enabled: true, allow_rest: true, allow_mcp: false,
    scopes: [], allowed_cidrs: [], requests_per_minute: 600,
  }
  editor.value = { id: client?.id, policy }
  cidrs.value = policy.allowed_cidrs.join('\n')
}
function save() {
  const entry = editor.value
  if (!entry) return
  return run(async () => {
    entry.policy.allowed_cidrs = cidrs.value.split(/\s+/).filter(Boolean)
    await admin.send(entry.id ? 'management-clients/' + entry.id : 'management-clients', entry.id ? 'PUT' : 'POST', entry.policy)
    editor.value = undefined
    await refresh()
  }, 'Management application saved')
}
function credentialPath(client: ManagementClient) {
  return 'management-clients/' + client.id + '/credentials'
}
function openCredentials(client: ManagementClient) {
  selected.value = client
  credentials.value = []
  issued.value = undefined
  revokeTarget.value = undefined
  expiresInDays.value = 180
  return run(async () => { credentials.value = await admin.list<Credential>(credentialPath(client)) })
}
function issueCredential() {
  const client = selected.value
  if (!client) return
  return run(async () => {
    issued.value = await admin.send<IssuedCredential>(credentialPath(client), 'POST', { expires_in_days: expiresInDays.value })
    credentials.value = await admin.list<Credential>(credentialPath(client))
  })
}
function revoke() {
  const client = selected.value
  const credential = revokeTarget.value
  if (!client || !credential) return
  return run(async () => {
    await admin.send(credentialPath(client) + '/' + credential.id, 'DELETE')
    revokeTarget.value = undefined
    credentials.value = await admin.list<Credential>(credentialPath(client))
  }, 'Credential revoked')
}
</script>

<template>
  <PageView :title="heading.title" :description="heading.description" :busy="busy" :error="error" :reload="refresh">
    <template #actions><Button type="primary" @click="edit()">New management application</Button></template>
    <section class="panel padded">
      <p v-if="data.origin"><strong>Management origin</strong> <code>{{ data.origin }}</code></p>
      <p v-else class="muted">Set MANAGEMENT_ORIGIN in the deployment to enable remote REST and MCP access.</p>
      <div class="table-wrap">
        <table v-if="data.clients.length">
          <thead><tr><th>Application</th><th>Client ID</th><th>Access</th><th>Status</th><th>Actions</th></tr></thead>
          <tbody>
            <tr v-for="client in data.clients" :key="client.id">
              <td><strong>{{ client.name }}</strong><small v-if="client.description">{{ client.description }}</small></td>
              <td><code>{{ client.client_id }}</code></td>
              <td>{{ [client.allow_rest && 'REST', client.allow_mcp && 'MCP'].filter(Boolean).join(', ') }} · {{ client.scopes.length }} scopes</td>
              <td>{{ client.enabled ? 'Enabled' : 'Disabled' }}</td>
              <td><Button type="text" @click="edit(client)">Edit</Button><Button type="text" @click="openCredentials(client)">Credentials</Button></td>
            </tr>
          </tbody>
        </table>
        <p v-else class="muted">No management applications yet.</p>
      </div>
    </section>
    <template #dialogs>
      <Modal v-if="editor" :title="editor.id ? 'Edit management application' : 'New management application'"
        :busy="saving" :error="actionError" submit="Save application" wide @close="editor = undefined" @submit="save">
        <label>Name<input v-model="editor.policy.name" maxlength="120" required /></label>
        <label>Description<textarea v-model="editor.policy.description" rows="2" maxlength="2000" /></label>
        <fieldset>
          <legend>Access</legend>
          <label><input v-model="editor.policy.enabled" type="checkbox" /> Enabled</label>
          <label><input v-model="editor.policy.allow_rest" type="checkbox" /> Management REST API</label>
          <label><input v-model="editor.policy.allow_mcp" type="checkbox" /> MCP</label>
        </fieldset>
        <label>Allowed source CIDRs<textarea v-model="cidrs" rows="2" placeholder="One CIDR per line. Leave empty to allow any source." /></label>
        <label>Requests per minute<input v-model.number="editor.policy.requests_per_minute" type="number" min="1" max="60000" required /></label>
        <fieldset v-for="(scopes, group) in scopeGroups" :key="group" class="scope-list">
          <legend>{{ group }}</legend>
          <label v-for="scope in scopes" :key="scope"><input v-model="editor.policy.scopes" type="checkbox" :value="scope" /> {{ scope }}</label>
        </fieldset>
      </Modal>
      <Modal v-if="selected && !revokeTarget" :title="'Credentials for ' + selected.name" :busy="saving" :error="actionError"
        wide @close="selected = undefined; issued = undefined">
        <section v-if="issued" class="notice" aria-live="polite">
          <p>Save the client secret in your backend secret store. It is shown only here.</p>
          <label>Client ID<input :value="issued.client_id" readonly /></label>
          <label>Client secret<input :value="issued.client_secret" readonly autocomplete="off" spellcheck="false" /></label>
          <p>Expires {{ timestamp(issued.expires_at) }}</p>
        </section>
        <ul v-if="credentials.length">
          <li v-for="credential in credentials" :key="credential.id">
            <code>{{ credential.id }}</code> · <span>{{ credential.revoked_at ? 'Revoked' : 'Expires ' + timestamp(credential.expires_at) }}</span>
            <Button v-if="!credential.revoked_at" type="text" status="danger" :disabled="saving" @click="revokeTarget = credential">Revoke</Button>
          </li>
        </ul>
        <label>New credential lifetime in days<input v-model.number="expiresInDays" type="number" min="1" max="365" /></label>
        <Button type="primary" :disabled="saving || expiresInDays < 1 || expiresInDays > 365" @click="issueCredential">Issue credential</Button>
      </Modal>
      <Modal v-if="revokeTarget" title="Revoke management credential" submit="Revoke credential" :busy="saving" :error="actionError"
        @close="revokeTarget = undefined" @submit="revoke">
        <p>Requests using tokens issued from this credential will be rejected immediately.</p>
        <code>{{ revokeTarget.id }}</code>
      </Modal>
    </template>
  </PageView>
</template>

<style scoped>
.scope-list label { display: inline-flex; align-items: center; gap: .35rem; margin: .3rem .7rem .3rem 0; }
ul { padding-left: 1.2rem; }
</style>
