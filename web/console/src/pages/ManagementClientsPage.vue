<script setup lang="ts">
import DisplayMetadataField from '../../../shared/src/DisplayMetadataField.vue'
import { displayNameLimit, managementClientDescriptionLimit } from '../../../shared/src/displayText'
import StatusText from '../../../shared/src/StatusText.vue'
import { descriptionText } from '../../../shared/src/typography'
import { confirmDiscard } from '../../../shared/src/decision'
import ScopePresets from '../ScopePresets.vue'
import QuickValues from '../../../shared/src/QuickValues.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { t } from '../../../shared/src/locale'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  Descriptions,
  DescriptionsItem,
  InputNumber,
  Button,
  Checkbox,
  CheckboxGroup,
  Input,
  Textarea,
  Alert,
} from '@arco-design/web-vue'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import Modal from '../../../shared/src/Modal.vue'
import CopyButton from '../../../shared/src/CopyButton.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import PageView from '../../../shared/src/PageView.vue'
import { APIError, message, timestamp } from '../../../shared/src/api'
import {
  useAction,
  usePageData,
  type LoadStatus,
  type PageHeading,
} from '../../../shared/src/pageData'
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
  last_issued_at: string | null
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

const { data, busy, error, status, refresh } = usePageData(
  async () => {
    const [clients, scopes, endpoints] = await Promise.all([
      admin.list<ManagementClient>('management-clients'),
      admin.list<string>('management-scopes'),
      admin.get<{ origin: string }>('management-endpoints'),
    ])
    return { clients, scopes, origin: endpoints.origin }
  },
  { clients: [], scopes: [], origin: '' },
)
providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const editor = ref<{ id?: string; policy: ClientPolicy }>()
const cidrs = ref('')
const initialEditor = ref('')
const detailId = ref<string>()
const detail = computed(() => data.value.clients.find((client) => client.id === detailId.value))
const selected = ref<ManagementClient>()
const credentials = ref<Credential[]>([])
const issued = ref<IssuedCredential>()
const issueUnknown = ref(false)
const credentialLoadError = ref('')
const credentialStatus = ref<LoadStatus>('initial-loading')
let credentialLoaded = false
const expiresInDays = ref(180)
const revokeTarget = ref<Credential>()
const editorSnapshot = ref('')
const selectedSnapshot = ref('')
function snapshot(id?: string) {
  return JSON.stringify([
    id ? (data.value.clients.find((client) => client.id === id) ?? null) : null,
    data.value.scopes,
  ])
}
const editorChanged = computed(
  () =>
    !!editor.value &&
    status.value === 'ready' &&
    editorSnapshot.value !== snapshot(editor.value.id),
)
const selectedChanged = computed(
  () =>
    !!selected.value &&
    status.value === 'ready' &&
    selectedSnapshot.value !== snapshot(selected.value.id),
)
const writeBlocked = computed(() => status.value !== 'ready' || selectedChanged.value)
const restricted = computed(() => !['ready', 'refreshing', 'stale'].includes(status.value))
const credentialRestricted = computed(
  () => !['ready', 'refreshing', 'stale'].includes(credentialStatus.value),
)
const credentialWriteBlocked = computed(
  () => writeBlocked.value || credentialStatus.value !== 'ready',
)
const editorDirty = computed(
  () => !!editor.value && JSON.stringify([editor.value, cidrs.value]) !== initialEditor.value,
)
async function canLeave() {
  if (saving.value) return false
  if (issued.value) return await confirmDiscard(t('managementClients.discardIssuedSecret'), true)
  return !editorDirty.value || (await confirmDiscard(t('managementClients.discardEditor')))
}
defineExpose({ canLeave })
async function closeEditor() {
  if (await canLeave()) editor.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (saving.value || issued.value || editorDirty.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onUnmounted(() => window.removeEventListener('beforeunload', beforeUnload))
async function closeCredentials() {
  if (!(await canLeave())) return
  selected.value = undefined
  issued.value = undefined
}
const scopeGroups = computed(() => {
  const groups: Record<string, string[]> = {}
  for (const scope of data.value.scopes) {
    const group = scope.split(':')[0] || t('managementClients.other')
    const entries = groups[group] ?? []
    entries.push(scope)
    groups[group] = entries
  }
  return groups
})

function edit(client?: ManagementClient) {
  if (status.value !== 'ready' || saving.value) return
  editorSnapshot.value = snapshot(client?.id)
  actionError.value = ''
  const policy: ClientPolicy = client
    ? {
        name: client.name,
        description: client.description,
        enabled: client.enabled,
        allow_rest: client.allow_rest,
        allow_mcp: client.allow_mcp,
        scopes: [...client.scopes],
        allowed_cidrs: [...(client.allowed_cidrs || [])],
        requests_per_minute: client.requests_per_minute,
      }
    : {
        name: '',
        description: '',
        enabled: true,
        allow_rest: true,
        allow_mcp: false,
        scopes: [],
        allowed_cidrs: [],
        requests_per_minute: 600,
      }
  editor.value = { id: client?.id, policy }
  cidrs.value = policy.allowed_cidrs.join('\n')
  initialEditor.value = JSON.stringify([editor.value, cidrs.value])
}
async function save() {
  const entry = editor.value
  if (!entry || status.value !== 'ready' || editorChanged.value || saving.value) return
  return run(async () => {
    entry.policy.allowed_cidrs = cidrs.value.split(/\s+/).filter(Boolean)
    await admin.send(
      entry.id ? 'management-clients/' + entry.id : 'management-clients',
      entry.id ? 'PUT' : 'POST',
      entry.policy,
    )
    editor.value = undefined
    await refresh()
  }, t('managementClients.managementApplicationSaved'))
}
function credentialPath(client: ManagementClient) {
  return 'management-clients/' + client.id + '/credentials'
}
function openCredentials(client: ManagementClient) {
  if (status.value !== 'ready' || saving.value) return
  selectedSnapshot.value = snapshot(client.id)
  selected.value = client
  credentials.value = []
  issued.value = undefined
  issueUnknown.value = false
  credentialLoadError.value = ''
  credentialStatus.value = 'initial-loading'
  credentialLoaded = false
  revokeTarget.value = undefined
  expiresInDays.value = 180
  return run(() => refreshCredentials(client))
}
function retryCredentials() {
  const client = selected.value
  if (client && !writeBlocked.value) return run(() => refreshCredentials(client))
}
async function refreshCredentials(client: ManagementClient) {
  credentialLoadError.value = ''
  credentialStatus.value = credentialLoaded ? 'refreshing' : 'initial-loading'
  try {
    credentials.value = await admin.list<Credential>(credentialPath(client))
    credentialLoaded = true
    credentialStatus.value = 'ready'
  } catch (err) {
    credentialStatus.value =
      err instanceof APIError && err.status === 401
        ? 'unauthenticated'
        : err instanceof APIError && err.status === 403
          ? 'forbidden'
          : credentialLoaded
            ? 'stale'
            : 'initial-error'
    if (credentialStatus.value === 'unauthenticated' || credentialStatus.value === 'forbidden')
      credentialLoaded = false
    credentialLoadError.value =
      err instanceof APIError && err.status === 401 ? t('common.sessionExpired') : message(err)
  }
}
async function issueCredential() {
  const client = selected.value
  if (
    !client ||
    saving.value ||
    issueUnknown.value ||
    credentialLoadError.value ||
    credentialWriteBlocked.value
  )
    return
  if (issued.value && !(await confirmDiscard(t('managementClients.discardIssuedSecret'), true)))
    return
  issued.value = undefined
  return run(async () => {
    try {
      issued.value = await admin.send<IssuedCredential>(credentialPath(client), 'POST', {
        expires_in_days: expiresInDays.value,
      })
    } catch (err) {
      if (err instanceof APIError && err.status < 500) throw err
      issueUnknown.value = true
      await refreshCredentials(client)
      return
    }
    await refreshCredentials(client)
  })
}
async function revoke() {
  const client = selected.value
  const credential = revokeTarget.value
  if (
    !client ||
    !credential ||
    saving.value ||
    credentialWriteBlocked.value ||
    credentialLoadError.value ||
    !credentials.value.some((entry) => entry.id === credential.id && !entry.revoked_at)
  )
    return
  return run(async () => {
    await admin.send(credentialPath(client) + '/' + credential.id, 'DELETE')
    revokeTarget.value = undefined
    await refreshCredentials(client)
  }, t('managementClients.credentialRevoked'))
}
</script>

<template>
  <PageView
    layout="list"
    :title="heading.title"
    :load-status="status"
    :load-error="error"
    :reload-busy="busy"
    :reload="refresh"
    :reload-disabled="saving"
    ><template #actions>
      <Button
        type="primary"
        :disabled="status !== 'ready' || saving"
        @click="edit()"
      >
        {{ t('managementClients.newManagementApplication') }}
      </Button>
    </template>
    <section class="panel list-surface">
      <Alert
        v-if="!data.origin"
        type="warning"
      >
        {{ t('managementClients.setManagementOriginInTheDeploymentToEnable') }}
      </Alert>
      <div class="table-wrap">
        <DataTable
          :action-column-width="176"
          :numeric-columns="[2]"
          :column-widths="[undefined, undefined, 160, 140]"
          :rows="data.clients"
          :columns="[
            t('common.application'),
            t('managementClients.access'),
            t('managementClients.permissions'),
            t('common.status'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row: client, column }">
            <template v-if="column === 0"
              ><Button
                type="text"
                @click="detailId = client.id"
                >{{ client.name }}</Button
              ></template
            >
            <template v-else-if="column === 1"
              >{{
                [client.allow_rest && 'REST', client.allow_mcp && 'MCP'].filter(Boolean).join(', ')
              }} </template
            ><template v-else-if="column === 2">{{ client.scopes.length }}</template>
            <StatusText
              v-else-if="column === 3"
              :status="client.enabled ? 'success' : 'normal'"
              :text="client.enabled ? t('common.enabled') : t('common.disabled')"
            />
            <template v-else
              ><Button
                type="text"
                :disabled="status !== 'ready' || saving"
                :aria-label="
                  t('rowActions.resource', {
                    action: t('apIs.edit'),
                    name: client.name,
                    id: client.client_id,
                  })
                "
                @click="edit(client)"
                >{{ t('apIs.edit') }}</Button
              ><Button
                type="text"
                :disabled="status !== 'ready' || saving"
                :aria-label="
                  t('rowActions.resource', {
                    action: t('managementClients.credentials'),
                    name: client.name,
                    id: client.client_id,
                  })
                "
                @click="openCredentials(client)"
                >{{ t('managementClients.credentials') }}</Button
              ></template
            >
          </template>
        </DataTable>
      </div>
    </section>
    <template #dialogs>
      <WorkspaceDrawer
        :visible="!!detail && !restricted"
        :title="t('common.application')"
        width="min(640px,100vw)"
        mask-closable
        @cancel="detailId = undefined"
      >
        <Descriptions
          v-bind="descriptionText"
          v-if="detail && !restricted"
          :column="1"
        >
          <DescriptionsItem :label="t('common.name')">{{ detail.name }}</DescriptionsItem>
          <DescriptionsItem :label="t('common.description')">{{
            detail.description || '-'
          }}</DescriptionsItem>
          <DescriptionsItem :label="t('managementClients.clientId')"
            ><code>{{ detail.client_id }}</code
            ><CopyButton
              :name="t('managementClients.clientId')"
              :value="detail.client_id"
          /></DescriptionsItem>
          <DescriptionsItem :label="t('managementClients.allowedSourceCidrs')">{{
            detail.allowed_cidrs?.join(', ') || t('common.unrestricted')
          }}</DescriptionsItem>
          <DescriptionsItem :label="t('managementClients.requestsPerMinute')">{{
            detail.requests_per_minute
          }}</DescriptionsItem>
          <DescriptionsItem :label="t('operators.scopes')">{{
            detail.scopes.join(', ') || '-'
          }}</DescriptionsItem>
        </Descriptions>
      </WorkspaceDrawer>
      <Modal
        v-if="editor"
        :title="
          editor.id
            ? t('managementClients.editManagementApplication')
            : t('managementClients.newManagementApplication')
        "
        :busy="saving"
        :submit-disabled="status !== 'ready' || editorChanged"
        :error="actionError"
        :submit="t('managementClients.saveApplication')"
        wide
        @close="closeEditor"
        @submit="save"
      >
        <p
          v-if="status !== 'ready'"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <p
          v-else-if="editorChanged"
          role="alert"
        >
          {{ t('pageView.recordChanged') }}
        </p>
        <DisplayMetadataField
          required
          v-model="editor.policy.name"
          field="name"
          :label="t('common.name')"
          :placeholder="t('managementClients.nameExample')"
          :limit="displayNameLimit"
        />
        <DisplayMetadataField
          multiline
          v-model="editor.policy.description"
          field="description"
          :label="t('common.description')"
          :placeholder="t('managementClients.descriptionExample')"
          :limit="managementClientDescriptionLimit"
        />
        <fieldset>
          <legend>{{ t('managementClients.access') }}</legend>
          <Checkbox v-model="editor.policy.enabled">{{ t('common.enabled') }}</Checkbox>
          <Checkbox v-model="editor.policy.allow_rest">{{
            t('managementClients.managementRestApi')
          }}</Checkbox>
          <Checkbox v-model="editor.policy.allow_mcp">MCP</Checkbox>
        </fieldset>
        <label>
          {{ t('managementClients.allowedSourceCidrs') }}
          <Textarea
            v-model="cidrs"
            :auto-size="{ minRows: 2 }"
            placeholder="192.0.2.0/24"
            :textarea-attrs="{ 'aria-describedby': 'management-client-cidr-help' }"
          />
        </label>
        <small
          class="muted"
          id="management-client-cidr-help"
          >{{ t('managementClients.cidrHelp') }}</small
        >
        <div>
          <label
            >{{ t('managementClients.requestsPerMinute')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              v-model="editor.policy.requests_per_minute"
              :precision="0"
              :min="1"
              :max="60000"
              :input-attrs="{ required: true }" /></label
          ><QuickValues
            v-model="editor.policy.requests_per_minute"
            kind="rate"
            :label="t('managementClients.requestsPerMinute')"
            :min="1"
            :max="60000"
          />
        </div>
        <ScopePresets
          v-model="editor.policy.scopes"
          :available="data.scopes"
          :disabled="saving"
        />
        <fieldset
          v-for="(scopes, group) in scopeGroups"
          :key="group"
          class="scope-list"
        >
          <legend>{{ group }}</legend>
          <CheckboxGroup v-model="editor.policy.scopes"
            ><Checkbox
              v-for="scope in scopes"
              :key="scope"
              :value="scope"
              >{{ scope }}</Checkbox
            ></CheckboxGroup
          >
        </fieldset>
      </Modal>
      <Modal
        v-if="selected && (!revokeTarget || (restricted && issued) || credentialRestricted)"
        :title="t('managementClients.credentials')"
        :allow-when-restricted="!!issued"
        :busy="saving"
        :error="actionError"
        wide
        @close="closeCredentials"
      >
        <span v-if="!restricted">{{ selected.name }}</span>
        <dl
          v-if="!restricted"
          class="management-connection"
        >
          <dt class="section-title">{{ t('managementClients.connection') }}</dt>
          <div v-if="data.origin">
            <dt>{{ t('managementClients.managementOrigin') }}</dt>
            <dd>
              <code>{{ data.origin }}</code>
              <CopyButton
                :value="data.origin"
                :name="t('managementClients.managementOrigin')"
              />
            </dd>
          </div>
          <div>
            <dt>{{ t('managementClients.clientId') }}</dt>
            <dd>
              <code>{{ selected.client_id }}</code>
              <CopyButton
                :value="selected.client_id"
                :name="t('managementClients.clientId')"
              />
            </dd>
          </div>
        </dl>
        <p
          v-if="status !== 'ready'"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <p
          v-else-if="selectedChanged"
          role="alert"
        >
          {{ t('pageView.recordChanged') }}
        </p>
        <p
          v-if="!restricted && credentialStatus !== 'ready'"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <p
          v-if="!restricted && credentialStatus === 'stale'"
          role="alert"
        >
          {{ t('pageView.stale') }}
        </p>
        <p
          v-if="!restricted && credentialStatus === 'forbidden'"
          role="alert"
        >
          {{ t('pageView.forbidden') }}
        </p>
        <a
          v-if="!restricted && credentialStatus === 'unauthenticated'"
          href="/auth/login"
          >{{ t('pageView.signIn') }}</a
        >
        <Alert
          v-if="issueUnknown && !restricted"
          type="warning"
          role="alert"
        >
          {{ t('oneTimeRecovery.management') }}
          <Button
            :disabled="saving || !!credentialLoadError || credentialWriteBlocked"
            @click="issueUnknown = false"
          >
            {{ t('oneTimeRecovery.checked') }}
          </Button>
        </Alert>
        <Alert
          v-if="credentialLoadError && !restricted"
          type="error"
          role="alert"
        >
          {{ t('oneTimeRecovery.refreshFailed') }} {{ credentialLoadError }}
          <Button
            :disabled="saving || writeBlocked"
            @click="retryCredentials"
          >
            {{ t('oneTimeRecovery.retryRefresh') }}
          </Button>
        </Alert>
        <section
          v-if="issued"
          class="notice"
          aria-live="polite"
        >
          <Alert type="warning">{{
            t('managementClients.saveTheClientSecretInYourBackendSecret')
          }}</Alert>
          <label
            >{{ t('managementClients.clientId')
            }}<Input
              :value="issued.client_id"
              readonly
              :input-attrs="{ 'aria-label': t('managementClients.clientId') }"
          /></label>
          <CopyButton
            :value="issued.client_id"
            :name="t('managementClients.clientId')"
          />
          <label
            >{{ t('managementClients.clientSecret')
            }}<Input
              :value="issued.client_secret"
              readonly
              :input-attrs="{
                'aria-label': t('managementClients.clientSecret'),
                autocomplete: 'off',
                spellcheck: false,
              }"
          /></label>
          <CopyButton
            :value="issued.client_secret"
            :name="t('managementClients.clientSecret')"
          />
          <p>{{ t('temporaryLogin.expires') }} {{ timestamp(issued.expires_at) }}</p>
        </section>
        <section v-if="!restricted && !credentialRestricted && credentials.length">
          <h3>{{ t('managementClients.existing') }}</h3>
          <p>{{ t('credentialUsage.note') }}</p>
          <Alert
            v-if="
              credentials.filter((c) => !c.revoked_at && Date.parse(c.expires_at) > Date.now())
                .length > 1
            "
            type="warning"
            >{{ t('credentialUsage.overlap') }}</Alert
          >
          <DataTable
            unpaginated
            :rows="credentials"
            :columns="[
              t('audit.credentialId'),
              t('temporaryLogin.expires'),
              t('common.status'),
              t('common.actions'),
            ]"
            :column-widths="[undefined, 210, 110]"
            :action-column-width="100"
          >
            <template #default="{ row: credential, column }">
              <template v-if="column === 0"
                ><code :title="credential.id"
                  >{{ credential.id.slice(0, 8) }}…{{ credential.id.slice(-4) }}</code
                ><CopyButton
                  :name="credential.id"
                  :value="credential.id"
              /></template>
              <template v-else-if="column === 1"
                ><div>{{ timestamp(credential.expires_at) }}</div>
                <StatusText
                  v-if="
                    !credential.revoked_at &&
                    Date.parse(credential.expires_at) > Date.now() &&
                    Date.parse(credential.expires_at) - Date.now() <= 2592000000
                  "
                  status="warning"
                  :text="t('credentialUsage.expiring')"
                />
                <div class="muted">
                  {{ t('credentialUsage.issued') }} ·
                  {{
                    credential.last_issued_at
                      ? timestamp(credential.last_issued_at)
                      : t('credentialUsage.none')
                  }}
                </div></template
              >
              <StatusText
                v-else-if="column === 2"
                :status="
                  credential.revoked_at || Date.parse(credential.expires_at) <= Date.now()
                    ? 'normal'
                    : 'success'
                "
                :text="
                  credential.revoked_at
                    ? t('managementClients.revoked')
                    : Date.parse(credential.expires_at) <= Date.now()
                      ? t('managementClients.expired')
                      : t('credentialsDialog.active')
                "
              />
              <Button
                v-else-if="!credential.revoked_at"
                type="text"
                status="danger"
                :disabled="saving || credentialWriteBlocked || !!credentialLoadError"
                @click="revokeTarget = credential"
                >{{ t('managementClients.revoke') }}</Button
              >
            </template></DataTable
          >
        </section>
        <div v-if="!restricted">
          <label
            >{{ t('managementClients.newCredentialLifetimeInDays')
            }}<InputNumber
              :placeholder="t('forms.enterNumber')"
              style="width: min(200px, 100%)"
              v-model="expiresInDays"
              :precision="0"
              :min="1"
              :max="365" /></label
          ><QuickValues
            v-model="expiresInDays"
            kind="days"
            :label="t('managementClients.newCredentialLifetimeInDays')"
            :min="1"
            :max="365"
          />
        </div>
        <template #actions>
          <Button
            v-if="!restricted"
            type="primary"
            :disabled="
              saving ||
              credentialWriteBlocked ||
              issueUnknown ||
              !!credentialLoadError ||
              expiresInDays < 1 ||
              expiresInDays > 365
            "
            @click="issueCredential"
            >{{ t('managementClients.issueCredential') }}</Button
          >
        </template>
      </Modal>
      <Modal
        v-if="revokeTarget && !credentialRestricted"
        :title="t('managementClients.revokeManagementCredential')"
        :submit="t('managementClients.revokeCredential')"
        :busy="saving"
        :submit-disabled="credentialWriteBlocked || !!credentialLoadError"
        :error="actionError"
        @close="revokeTarget = undefined"
        @submit="revoke"
      >
        <p
          v-if="status !== 'ready'"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <p
          v-else-if="selectedChanged"
          role="alert"
        >
          {{ t('pageView.recordChanged') }}
        </p>
        <p>{{ t('managementClients.requestsUsingTokensIssuedFromThisCredentialWill') }}</p>
        <code>{{ revokeTarget.id }}</code>
      </Modal>
    </template>
  </PageView>
</template>

<style scoped>
.management-connection {
  display: grid;
  gap: 12px;
  margin: 0;
}
.management-connection > div {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 16px;
}
.management-connection div dt {
  width: 150px;
  color: var(--color-text-2);
}
.management-connection dd {
  margin: 0;
  overflow-wrap: anywhere;
}

.scope-list label {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  margin: 0.3rem 0.7rem 0.3rem 0;
}
</style>
