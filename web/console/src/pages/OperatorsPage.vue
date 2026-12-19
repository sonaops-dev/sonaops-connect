<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../../shared/src/decision'
import ScopePresets from '../ScopePresets.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import {
  Button,
  Checkbox,
  CheckboxGroup,
  Dropdown,
  Doption,
  Input,
  Select,
} from '@arco-design/web-vue'
import PageView from '../../../shared/src/PageView.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import { useDesktopColumns } from '../../../shared/src/useDesktopColumns'
import Modal from '../../../shared/src/Modal.vue'
import { APIError } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { useAction, usePageData, type PageHeading } from '../../../shared/src/pageData'
import { admin, type TemporaryLogin } from '../consoleAPI'
import TemporaryLoginDialog from '../TemporaryLogin.vue'
import OperatorAPIResourcePicker from '../OperatorAPIResourcePicker.vue'
defineProps<{ heading: PageHeading }>()
const desktopColumns = useDesktopColumns()
interface Permission {
  scope: string
  resource_kind: string
  resource_id: string
}
interface Operator {
  id: string
  email: string
  enabled: boolean
  scopes: string[]
  permissions: Permission[]
  must_change_password: boolean
}
const { data, busy, error, status, refresh } = usePageData(
  async () => {
    const [
      accounts,
      scopes,
      products,
      groups,
      services,
      developers,
      applications,
      schemas,
      eventTypes,
      inboundEndpoints,
    ] = await Promise.all([
      admin.list<Operator>('operator-accounts'),
      admin.list<string>('management-scopes'),
      admin.list<{ id: string; name: string }>('products'),
      admin.list<{ id: string; name: string }>('api-groups'),
      admin.list<{ id: string; name: string }>('service-choices'),
      admin.list<{ id: string; name: string }>('developers'),
      admin.list<{ id: string; name: string }>('applications'),
      admin.list<{ id: string; name: string }>('schemas'),
      admin.list<{ id: string; key: string; version: string }>('event-types'),
      admin.list<{ id: string; name: string }>('webhooks/inbound-endpoints'),
    ])
    return {
      accounts,
      scopes,
      resources: {
        api: [],
        product: products,
        api_group: groups,
        service: services,
        developer: developers,
        application: applications,
        schema: schemas,
        event_type: eventTypes.map((e) => ({ id: e.id, name: e.key + ' · ' + e.version })),
        inbound_endpoint: inboundEndpoints,
      },
    }
  },
  {
    accounts: [],
    scopes: [],
    resources: {
      api: [],
      product: [],
      api_group: [],
      service: [],
      developer: [],
      application: [],
      schema: [],
      event_type: [],
      inbound_endpoint: [],
    },
  },
)
providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const editor = ref<{ id?: string; email: string; scopes: string[] }>()
const permissions = ref<{ account: Operator; items: Permission[] }>()
const issued = ref<TemporaryLogin>()
const unknownOutcome = ref<{ kind: 'create' | 'reset'; email: string }>()
const pendingAction = ref<{
  account: Operator
  action: 'set_enabled' | 'reset_password' | 'revoke_sessions'
}>()
const editorSnapshot = ref('')
const permissionSnapshot = ref('')
const actionSnapshot = ref('')
function snapshot(id?: string, resources = false) {
  return JSON.stringify([
    id ? (data.value.accounts.find((account) => account.id === id) ?? null) : null,
    data.value.scopes,
    resources ? data.value.resources : null,
  ])
}
const editorChanged = computed(
  () =>
    !!editor.value &&
    status.value === 'ready' &&
    editorSnapshot.value !== snapshot(editor.value.id),
)
const permissionChanged = computed(
  () =>
    !!permissions.value &&
    status.value === 'ready' &&
    permissionSnapshot.value !== snapshot(permissions.value.account.id, true),
)
const actionChanged = computed(
  () =>
    !!pendingAction.value &&
    status.value === 'ready' &&
    actionSnapshot.value !== snapshot(pendingAction.value.account.id),
)
const actionTitle = computed(() => {
  if (pendingAction.value?.action === 'set_enabled')
    return t(pendingAction.value.account.enabled ? 'enableDialog.disable' : 'enableDialog.enable')
  return t(
    pendingAction.value?.action === 'reset_password'
      ? 'developerDetails.resetPassword'
      : 'operators.revoke',
  )
})
const editorInitial = ref('')
const permissionsInitial = ref('')
const editorDirty = computed(
  () => !!editor.value && JSON.stringify(editor.value) !== editorInitial.value,
)
const permissionsDirty = computed(
  () => !!permissions.value && JSON.stringify(permissions.value.items) !== permissionsInitial.value,
)
async function discardChanges(dirty: boolean) {
  return !dirty || (await confirmDiscard(t('draftSafety.discard')))
}
async function closeEditor() {
  if (!saving.value && (await discardChanges(editorDirty.value))) editor.value = undefined
}
async function closePermissions() {
  if (!saving.value && (await discardChanges(permissionsDirty.value))) permissions.value = undefined
}
const temporaryLoginDialog = useTemplateRef('temporaryLoginDialog')
async function canLeave() {
  if (saving.value) return false
  if (issued.value && !((await temporaryLoginDialog.value?.canLeave()) ?? false)) return false
  return await discardChanges(editorDirty.value || permissionsDirty.value)
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (saving.value || editorDirty.value || permissionsDirty.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
function edit(account?: Operator) {
  if (status.value !== 'ready' || saving.value) return
  editorSnapshot.value = snapshot(account?.id)
  editor.value = {
    id: account?.id,
    email: account?.email ?? '',
    scopes: [...(account?.scopes ?? [])],
  }
  editorInitial.value = JSON.stringify(editor.value)
}
async function save() {
  if (!editor.value || status.value !== 'ready' || editorChanged.value || saving.value) return
  return run(async () => {
    const entry = editor.value!
    if (entry.id)
      await admin.send('operator-accounts/' + entry.id + '/account', 'POST', {
        action: 'set_scopes',
        scopes: entry.scopes,
      })
    else {
      const email = entry.email
      try {
        issued.value = await admin.send('operator-accounts', 'POST', {
          email: entry.email,
          scopes: entry.scopes,
        })
      } catch (err) {
        if (err instanceof APIError && err.status < 500) throw err
        unknownOutcome.value = { kind: 'create', email }
        editor.value = undefined
        await refresh()
        return
      }
    }
    editor.value = undefined
    await refresh()
  })
}
function requestAccountAction(
  account: Operator,
  action: 'set_enabled' | 'reset_password' | 'revoke_sessions',
) {
  if (status.value !== 'ready' || saving.value) return
  actionSnapshot.value = snapshot(account.id)
  actionError.value = ''
  pendingAction.value = { account, action }
}
async function accountAction() {
  const pending = pendingAction.value
  if (!pending || status.value !== 'ready' || actionChanged.value || saving.value) return
  const { account, action } = pending
  return run(async () => {
    let value: TemporaryLogin | undefined
    try {
      value = await admin.send<TemporaryLogin | undefined>(
        'operator-accounts/' + account.id + '/account',
        'POST',
        { action, ...(action === 'set_enabled' ? { enabled: !account.enabled } : {}) },
      )
    } catch (err) {
      if (action !== 'reset_password' || (err instanceof APIError && err.status < 500)) throw err
      unknownOutcome.value = { kind: 'reset', email: account.email }
      pendingAction.value = undefined
      await refresh()
      return
    }
    if (value) issued.value = value
    pendingAction.value = undefined
    await refresh()
  })
}
function editPermissions(account: Operator) {
  if (status.value !== 'ready' || saving.value) return
  permissionSnapshot.value = snapshot(account.id, true)
  permissions.value = { account, items: JSON.parse(JSON.stringify(account.permissions)) }
  permissionsInitial.value = JSON.stringify(permissions.value.items)
}
async function savePermissions() {
  if (!permissions.value || status.value !== 'ready' || permissionChanged.value || saving.value)
    return
  return run(async () => {
    await admin.send('resource-permissions', 'PUT', {
      actor_type: 'operator_account',
      actor_key: permissions.value!.account.id,
      permissions: permissions.value!.items,
    })
    permissions.value = undefined
    await refresh()
  })
}
function resources(kind: string) {
  return data.value.resources[kind as keyof typeof data.value.resources] ?? []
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
        {{ t('operators.create') }}
      </Button>
    </template>
    <section class="panel list-surface">
      <DataTable
        :action-column-width="desktopColumns ? 248 : 144"
        :rows="data.accounts"
        :columns="[
          t('common.signInEmail'),
          t('common.status'),
          t('operators.scopes'),
          t('common.actions'),
        ]"
      >
        <template #default="{ row, column }">
          <span v-if="column === 0">{{ row.email }}</span>
          <StatusText
            v-if="column === 1"
            :status="row.enabled ? 'success' : 'normal'"
            :text="row.enabled ? t('common.enabled') : t('common.disabled')"
          />
          <span v-if="column === 2">{{
            t('operators.scopeCount', { count: row.scopes.length })
          }}</span>
          <template v-if="column === 3">
            <Button
              type="text"
              :disabled="status !== 'ready' || saving"
              :aria-label="
                t('operators.actionFor', { action: t('operators.editScopes'), email: row.email })
              "
              @click="edit(row)"
              >{{ t('operators.scopesShort') }}</Button
            >
            <Button
              v-if="desktopColumns"
              type="text"
              :disabled="status !== 'ready' || saving"
              :aria-label="
                t('operators.actionFor', { action: t('operators.permissions'), email: row.email })
              "
              @click="editPermissions(row)"
              >{{ t('operators.permissionsShort') }}</Button
            >
            <Dropdown trigger="click">
              <Button
                type="text"
                :disabled="saving || status !== 'ready'"
                :aria-label="t('operators.actionFor', { action: t('apIs.more'), email: row.email })"
                >{{ t('apIs.more') }}</Button
              >
              <template #content>
                <Doption
                  v-if="!desktopColumns"
                  @click="editPermissions(row)"
                >
                  {{ t('operators.permissions') }}
                </Doption>
                <Doption @click="requestAccountAction(row, 'set_enabled')">{{
                  row.enabled ? t('enableDialog.disable') : t('enableDialog.enable')
                }}</Doption>
                <Doption @click="requestAccountAction(row, 'reset_password')">{{
                  t('developerDetails.resetPassword')
                }}</Doption>
                <Doption @click="requestAccountAction(row, 'revoke_sessions')">{{
                  t('operators.revoke')
                }}</Doption>
              </template>
            </Dropdown>
          </template>
        </template>
      </DataTable>
    </section>
    <p
      v-if="actionError"
      class="error-notice"
    >
      {{ actionError }}
    </p>
    <template #dialogs>
      <Modal
        v-if="unknownOutcome"
        :title="t('temporaryRecovery.title')"
        :busy="false"
        @close="unknownOutcome = undefined"
      >
        <p>
          <span>{{ unknownOutcome.email }}</span>
        </p>
        <p>
          {{
            t(
              unknownOutcome.kind === 'create'
                ? 'temporaryRecovery.creation'
                : 'temporaryRecovery.reset',
            )
          }}
        </p>
      </Modal>
      <Modal
        v-if="pendingAction"
        :title="actionTitle"
        :submit="actionTitle"
        :busy="saving"
        :submit-disabled="status !== 'ready' || actionChanged"
        :error="actionError"
        @close="pendingAction = undefined"
        @submit="accountAction"
      >
        <p
          v-if="status !== 'ready'"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <p
          v-else-if="actionChanged"
          role="alert"
        >
          {{ t('pageView.recordChanged') }}
        </p>
        <p>
          <span>{{ pendingAction.account.email }}</span>
        </p>
        <p>{{ t('accountSecurity.endAllActiveSessionsForThisAccount') }}</p>
        <p v-if="pendingAction.action === 'reset_password'">
          {{ t('temporaryLogin.shareTheseSignInDetailsSecurelyTheTemporary') }}
        </p>
      </Modal>
      <Modal
        v-if="editor"
        :title="editor.id ? t('operators.editScopes') : t('operators.create')"
        :submit="t('common.save')"
        :busy="saving"
        :submit-disabled="status !== 'ready' || editorChanged"
        :error="actionError"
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
        <label
          >{{ t('common.signInEmail')
          }}<Input
            v-model="editor.email"
            :disabled="saving"
            :readonly="!!editor.id"
            :input-attrs="{ type: 'email', 'aria-label': t('common.signInEmail') }"
        /></label>
        <p>{{ t('operators.scopeHelp') }}</p>
        <ScopePresets
          v-model="editor.scopes"
          :available="data.scopes"
          :disabled="saving"
        />
        <CheckboxGroup
          v-model="editor.scopes"
          :disabled="saving"
          ><Checkbox
            v-for="scope in data.scopes"
            :key="scope"
            :value="scope"
            :aria-label="scope"
            >{{ scope }}</Checkbox
          ></CheckboxGroup
        >
      </Modal>
      <Modal
        v-if="permissions"
        :title="t('operators.permissions')"
        :submit="t('common.save')"
        :busy="saving"
        :submit-disabled="status !== 'ready' || permissionChanged"
        :error="actionError"
        wide
        @close="closePermissions"
        @submit="savePermissions"
      >
        <p
          v-if="status !== 'ready'"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <p
          v-else-if="permissionChanged"
          role="alert"
        >
          {{ t('pageView.recordChanged') }}
        </p>
        <p>{{ permissions.account.email }}</p>
        <p>{{ t('operators.resourceHelp') }}</p>
        <div
          v-for="(item, index) in permissions.items"
          :key="index"
          class="form-grid"
        >
          <Select
            v-model="item.scope"
            :options="permissions.account.scopes"
            :aria-label="t('operators.permissionScope')"
          />
          <Select
            v-model="item.resource_kind"
            :options="Object.keys(data.resources)"
            :aria-label="t('operators.resourceKind')"
            @change="item.resource_id = ''"
          />
          <OperatorAPIResourcePicker
            v-if="item.resource_kind === 'api'"
            v-model="item.resource_id"
          />
          <Select
            v-else
            v-model="item.resource_id"
            allow-search
            :options="resources(item.resource_kind).map((r) => ({ value: r.id, label: r.name }))"
            :aria-label="t('operators.resource')"
          />
          <Button
            status="danger"
            @click="permissions.items.splice(index, 1)"
            >{{ t('common.remove') }}</Button
          >
        </div>
        <Button
          @click="
            permissions.items.push({
              scope: permissions.account.scopes[0] ?? '',
              resource_kind: 'api',
              resource_id: '',
            })
          "
          >{{ t('operators.addPermission') }}</Button
        >
      </Modal>
      <TemporaryLoginDialog
        v-if="issued"
        ref="temporaryLoginDialog"
        :title="t('operators.credentials')"
        :login="issued"
        @close="issued = undefined"
      />
    </template>
  </PageView>
</template>
