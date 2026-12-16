<script setup lang="ts">
import { providePageVisibility } from '../../shared/src/pageVisibility'
import { apiSelectionFingerprint } from './apiSelectionFingerprint'
import { t } from '../../shared/src/locale'
import { computed, ref, watch, useId, useTemplateRef, onMounted, onBeforeUnmount } from 'vue'
import { Alert, Button, Card, FormItem, Input, Tag } from '@arco-design/web-vue'
import APISelection from '../../shared/src/APISelection.vue'
import DataTable from '../../shared/src/DataTable.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import Modal from '../../shared/src/Modal.vue'
import PageView from '../../shared/src/PageView.vue'
import { APIError, timestamp } from '../../shared/src/api'
import type { APIRoute } from '../../shared/src/api'
import { useAction, usePageData, type LoadStatus } from '../../shared/src/pageData'
import DeveloperForm from './DeveloperForm.vue'
import DeveloperSignInEmail from './DeveloperSignInEmail.vue'
import { countCodePoints, sliceCodePoints } from './developerText'
import EnableDialog from './EnableDialog.vue'
import TemporaryLoginDialog from './TemporaryLogin.vue'
import { admin } from './consoleAPI'
import type { DeveloperDetail, DeveloperProfile, TemporaryLogin } from './consoleAPI'
import { useEnable } from './useEnable'

const props = defineProps<{
  id: string
  apis: APIRoute[]
  parentReady: boolean
  parentStatus: LoadStatus
  parentError: string
  refreshParent: () => Promise<void>
}>()
const emit = defineEmits<{ back: [] }>()
const path = 'developers/' + props.id
const {
  data: developer,
  busy,
  error,
  status,
  refresh,
} = usePageData(() => admin.get<DeveloperDetail>(path), undefined)
const { busy: saving, error: actionError, run } = useAction()
const { pendingStatus, toggle, statusSaved } = useEnable(refresh)
const profile = ref<DeveloperProfile>()
const profileInitial = ref('')
const grantsInitial = ref('')
const accountInitial = ref('')
const baseline = ref('')
const baselineApis = ref<Record<string, string>>({})
const ready = computed(() => props.parentReady && status.value === 'ready')
const effectiveStatus = computed<LoadStatus>(() => {
  const states = [props.parentStatus, status.value]
  for (const state of [
    'unauthenticated',
    'forbidden',
    'initial-loading',
    'initial-error',
    'refreshing',
    'stale',
  ] as const) {
    if (states.includes(state)) return state
  }
  return 'ready'
})
providePageVisibility(effectiveStatus, refreshBoth)
function refreshBoth() {
  return Promise.all([props.refreshParent(), refresh()])
}
const recordChanged = computed(
  () =>
    !!baseline.value && (!developer.value || JSON.stringify(developer.value) !== baseline.value),
)
const grantsChanged = computed(
  () =>
    recordChanged.value ||
    (!!apiIDs.value &&
      apiIDs.value.some(
        (id) =>
          baselineApis.value[id] !==
          apiSelectionFingerprint(props.apis.find((api) => api.id === id)),
      )),
)
function captureBaseline() {
  baseline.value = JSON.stringify(developer.value)
}
function toggleDeveloper() {
  const row = developer.value
  if (!row || !ready.value) return
  captureBaseline()
  toggle(row.id, row.name, row.enabled)
}
const profileFields = useTemplateRef('profileFields')
const emailField = useTemplateRef('emailField')
const id = useId()
const apiIDs = ref<string[]>()
const grantPreview = ref<{
  api_ids: string[]
  added: string[]
  removed: string[]
  affected_applications: string[]
  generation: number
  revision: string
  expires_at: string
}>()
watch(
  apiIDs,
  (ids) => {
    const next: Record<string, string> = {}
    for (const apiId of ids ?? [])
      next[apiId] =
        baselineApis.value[apiId] ??
        apiSelectionFingerprint(props.apis.find((api) => api.id === apiId))
    baselineApis.value = next
    grantPreview.value = undefined
  },
  { deep: true, flush: 'sync' },
)
const login = ref<TemporaryLogin>()
const unknownReset = ref('')
const temporaryLoginDialog = useTemplateRef('temporaryLoginDialog')
const profileDirty = computed(
  () => !!profile.value && JSON.stringify(profile.value) !== profileInitial.value,
)
const grantsDirty = computed(
  () =>
    !!apiIDs.value &&
    (JSON.stringify([...apiIDs.value].sort()) !== grantsInitial.value || !!grantPreview.value),
)
const accountDirty = computed(
  () =>
    !!account.value &&
    account.value.action === 'set_email' &&
    JSON.stringify(account.value) !== accountInitial.value,
)
function discardChanges(dirty: boolean) {
  return !dirty || window.confirm(t('draftSafety.discard'))
}
function closeProfile() {
  if (!saving.value && discardChanges(profileDirty.value)) profile.value = undefined
}
function closeGrants() {
  if (!saving.value && discardChanges(grantsDirty.value)) apiIDs.value = undefined
}
function closeAccount() {
  if (!saving.value && discardChanges(accountDirty.value)) account.value = undefined
}
function canLeave() {
  if (saving.value) return false
  if (login.value && !(temporaryLoginDialog.value?.canLeave() ?? false)) return false
  return discardChanges(profileDirty.value || grantsDirty.value || accountDirty.value)
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (saving.value || profileDirty.value || grantsDirty.value || accountDirty.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
type AccountAction = 'set_email' | 'set_enabled' | 'reset_password' | 'revoke_sessions'
const account = ref<{ action: AccountAction; enabled: boolean; email: string }>()
const accountCopy = computed(() => {
  switch (account.value?.action) {
    case 'set_email':
      return {
        title: t('developerDetails.changeSignInEmail'),
        confirm: t('developerDetails.saveEmail'),
        detail: t('developerDetails.changingTheSignInEmailEndsExistingPortal'),
      }
    case 'set_enabled':
      return account.value.enabled
        ? {
            title: t('developerDetails.enablePortalLogin'),
            confirm: t('developerDetails.enableLogin'),
            detail: t('developerDetails.allowThisDeveloperToSignInToThe'),
          }
        : {
            title: t('developerDetails.disablePortalLogin'),
            confirm: t('developerDetails.disableLogin'),
            detail: t('developerDetails.endPortalSessionsAndBlockSignInExisting'),
          }
    case 'reset_password':
      return {
        title: t('developerDetails.resetDeveloperPassword'),
        confirm: t('developerDetails.generateTemporaryPassword'),
        detail: t('developerDetails.endExistingPortalSessionsAndIssueATemporary'),
      }
    case 'revoke_sessions':
      return {
        title: t('developerDetails.revokePortalSessions'),
        confirm: t('developerDetails.revokeSessions'),
        detail: t('developerDetails.signOutThisDeveloperOnEveryDevice'),
      }
    default:
      return undefined
  }
})
const apiNames = computed(() => new Map(props.apis.map((api) => [api.id, api.name])))
const removed = computed(
  () => new Set(developer.value?.api_ids.filter((id) => !apiIDs.value?.includes(id))),
)
const affected = computed(
  () =>
    developer.value?.applications.filter((app) =>
      app.api_ids.some((id) => removed.value.has(id)),
    ) ?? [],
)

function editProfile() {
  const row = developer.value
  if (!row || !ready.value) return
  captureBaseline()
  actionError.value = ''
  profile.value = {
    name: row.name,
    kind: row.kind,
    contact: row.contact,
    phone: row.phone,
    note: row.note,
  }
  profileInitial.value = JSON.stringify(profile.value)
}

function editGrants() {
  if (!ready.value || !developer.value) return
  captureBaseline()
  actionError.value = ''
  grantPreview.value = undefined
  baselineApis.value = {}
  apiIDs.value = [...(developer.value?.api_ids ?? [])]
  grantsInitial.value = JSON.stringify([...apiIDs.value].sort())
}

function openAccount(action: AccountAction) {
  const row = developer.value
  if (!row || !ready.value) return
  captureBaseline()
  actionError.value = ''
  account.value = { action, email: row.email, enabled: !row.account_enabled }
  accountInitial.value = JSON.stringify(account.value)
}

function saveProfile() {
  if (!ready.value || recordChanged.value) return
  if (!profileFields.value?.validate()) return
  return run(async () => {
    await admin.send(path, 'PUT', profile.value)
    profile.value = undefined
    await refresh()
  }, t('developerDetails.developerUpdated'))
}

function saveGrants() {
  if (!ready.value || grantsChanged.value) return
  const committing = !!grantPreview.value
  return run(
    async () => {
      if (!grantPreview.value) {
        const requested = [...(apiIDs.value ?? [])].sort()
        const preview = await admin.send<NonNullable<typeof grantPreview.value>>(
          path + '/apis/preview',
          'POST',
          { api_ids: requested },
        )
        if (JSON.stringify([...(apiIDs.value ?? [])].sort()) !== JSON.stringify(requested))
          throw new Error(t('workspace.selectionChange'))
        grantPreview.value = preview
        return
      }
      const { api_ids, generation, revision, expires_at } = grantPreview.value
      await admin.send(path + '/apis', 'PUT', { api_ids, generation, revision, expires_at })
      apiIDs.value = undefined
      await refresh()
    },
    committing ? t('developerDetails.directGrantsUpdated') : undefined,
  )
}

function saveAccount() {
  const operation = account.value
  if (!operation || !ready.value || recordChanged.value) return
  if (operation.action === 'set_email' && !emailField.value?.validate()) return
  const data =
    operation.action === 'set_email'
      ? { action: operation.action, email: operation.email }
      : operation.action === 'set_enabled'
        ? { action: operation.action, enabled: operation.enabled }
        : { action: operation.action }
  return run(
    async () => {
      let credentials: TemporaryLogin | undefined
      try {
        credentials = await admin.send<TemporaryLogin | undefined>(path + '/account', 'POST', data)
      } catch (err) {
        if (operation.action !== 'reset_password' || (err instanceof APIError && err.status < 500))
          throw err
        unknownReset.value = operation.email
        account.value = undefined
        await refresh()
        return
      }
      account.value = undefined
      login.value = credentials
      await refresh()
    },
    operation.action === 'reset_password'
      ? undefined
      : t('developerDetails.developerAccountUpdated'),
  )
}
</script>

<template>
  <PageView
    :title="
      effectiveStatus === 'unauthenticated' ||
      effectiveStatus === 'forbidden' ||
      effectiveStatus === 'initial-loading' ||
      effectiveStatus === 'initial-error'
        ? t('developerDetails.developer')
        : (developer?.name ?? t('developerDetails.developer'))
    "
    :description="t('developerDetails.manageThisDeveloperSProfileAccountAndApi')"
    :load-status="effectiveStatus"
    :reload-busy="busy || parentStatus === 'refreshing' || parentStatus === 'initial-loading'"
    :load-error="effectiveStatus === status ? error : parentError"
    :reload="refreshBoth"
  >
    <template #actions
      ><Button @click="canLeave() && emit('back')">{{
        t('developerDetails.allDevelopers')
      }}</Button></template
    >

    <Alert
      v-if="!parentReady"
      type="warning"
      role="status"
      >{{ t('pageView.writeUnavailable') }}</Alert
    >

    <template v-if="developer">
      <Card
        :title="t('developerDetails.developerProfile')"
        class="developer-card"
      >
        <div class="action-row">
          <Tag :color="developer.enabled ? 'green' : 'red'">{{
            developer.enabled
              ? t('developerDetails.developerEnabled')
              : t('developerDetails.developerDisabled')
          }}</Tag>
        </div>
        <dl class="developer-fields">
          <div>
            <dt>{{ t('common.type') }}</dt>
            <dd>
              {{
                developer.kind === 'organization'
                  ? t('developerDetails.organization')
                  : t('developerDetails.individual')
              }}
            </dd>
          </div>
          <div>
            <dt>{{ t('developerDetails.contact') }}</dt>
            <dd>{{ developer.contact || '—' }}</dd>
          </div>
          <div>
            <dt>{{ t('developerDetails.phone') }}</dt>
            <dd>{{ developer.phone || '—' }}</dd>
          </div>
          <div>
            <dt>{{ t('common.created') }}</dt>
            <dd>{{ timestamp(developer.created_at) }}</dd>
          </div>
          <div v-if="developer.note">
            <dt>{{ t('common.notes') }}</dt>
            <dd>{{ developer.note }}</dd>
          </div>
        </dl>
        <div class="action-row">
          <Button
            :disabled="!ready"
            @click="editProfile"
            >{{ t('developerDetails.editDeveloper') }}</Button
          >
          <Button
            :status="developer.enabled ? 'danger' : 'normal'"
            :disabled="!ready"
            @click="toggleDeveloper"
          >
            {{
              developer.enabled
                ? t('developerDetails.disableDeveloper')
                : t('developerDetails.enableDeveloper')
            }}
          </Button>
        </div>
      </Card>
      <Card
        :title="t('developerDetails.portalLogin')"
        class="developer-card"
      >
        <div class="action-row">
          <Tag :color="developer.account_enabled ? 'green' : 'red'">{{
            developer.account_enabled
              ? t('developerDetails.loginEnabled')
              : t('developerDetails.loginDisabled')
          }}</Tag>
          <Tag
            v-if="developer.must_change_password"
            color="orange"
            >{{ t('developerDetails.temporaryPassword') }}</Tag
          >
        </div>
        <dl class="developer-fields">
          <div>
            <dt>{{ t('common.signInEmail') }}</dt>
            <dd>{{ developer.email }}</dd>
          </div>
          <div v-if="developer.temporary_password_expires_at">
            <dt>{{ t('developerDetails.temporaryPasswordExpiry') }}</dt>
            <dd>{{ timestamp(developer.temporary_password_expires_at) }}</dd>
          </div>
        </dl>
        <div class="action-row">
          <Button
            :disabled="!ready"
            @click="openAccount('set_email')"
            >{{ t('developerDetails.changeEmail') }}</Button
          >
          <Button
            :disabled="!ready"
            @click="openAccount('reset_password')"
            >{{ t('developerDetails.resetPassword') }}</Button
          >
          <Button
            :disabled="!ready"
            @click="openAccount('revoke_sessions')"
            >{{ t('developerDetails.revokeSessions') }}</Button
          >
          <Button
            :status="developer.account_enabled ? 'danger' : 'normal'"
            :disabled="!ready"
            @click="openAccount('set_enabled')"
          >
            {{
              developer.account_enabled
                ? t('developerDetails.disableLogin')
                : t('developerDetails.enableLogin')
            }}
          </Button>
        </div>
      </Card>
      <Card
        :title="t('developerDetails.directApiGrants')"
        class="developer-card"
      >
        <template #extra
          ><Button
            :disabled="!ready"
            @click="editGrants"
            >{{ t('developerDetails.editApiGrants') }}</Button
          ></template
        >
        <ul
          v-if="developer.api_ids.length"
          class="developer-list"
        >
          <li
            v-for="id in developer.api_ids"
            :key="id"
          >
            {{ apiNames.get(id) ?? id }}
          </li>
        </ul>
        <p v-else>{{ t('developerDetails.thisDeveloperHasNoApiGrants') }}</p>
      </Card>
      <Card
        :title="t('common.applications')"
        class="developer-card"
        :body-style="{ padding: 0 }"
      >
        <template #extra
          ><a href="#applications">{{ t('developerDetails.manageApplications') }}</a></template
        >
        <DataTable
          v-if="developer.applications?.length"
          :rows="developer.applications"
          :columns="[
            t('common.application'),
            t('common.status'),
            t('developerDetails.selectedApis'),
          ]"
        >
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><strong>{{ row.name }}</strong
              ><small
                ><code>{{ row.id }}</code></small
              ></template
            >
            <Tag
              v-if="column === 1"
              :color="row.enabled ? 'green' : 'red'"
              >{{ row.enabled ? t('common.enabled') : t('common.disabled') }}</Tag
            >
            <template v-if="column === 2">{{
              row.api_ids.map((id) => apiNames.get(id) ?? id).join(', ') || '—'
            }}</template>
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="t('developerDetails.noApplicationsYet')"
          :detail="t('developerDetails.applicationsCreatedInThePortalWillAppearHere')"
        />
      </Card>
    </template>

    <template #dialogs>
      <Modal
        v-if="unknownReset"
        :title="t('temporaryRecovery.title')"
        :busy="false"
        @close="unknownReset = ''"
      >
        <p>
          <strong>{{ unknownReset }}</strong>
        </p>
        <p>{{ t('temporaryRecovery.reset') }}</p>
      </Modal>
      <Modal
        v-if="profile"
        :title="t('developerDetails.editDeveloper')"
        :submit="t('developerDetails.saveDeveloper')"
        :busy="saving"
        :submit-disabled="!ready || recordChanged"
        :error="actionError"
        novalidate
        @close="closeProfile"
        @submit="saveProfile"
      >
        <p
          v-if="!ready || recordChanged"
          role="status"
        >
          {{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}
        </p>
        <DeveloperForm
          ref="profileFields"
          :profile="profile"
          :disabled="saving"
        >
          <FormItem
            :label="t('developerDetails.contact')"
            :label-attrs="{ for: id + '-contact' }"
          >
            <Input
              v-model.trim="profile.contact"
              :disabled="saving"
              :placeholder="t('developerForm.individualExample')"
              :input-attrs="{ id: id + '-contact' }"
              :max-length="120"
              :word-length="countCodePoints"
              :word-slice="sliceCodePoints"
            />
          </FormItem>
          <FormItem
            :label="t('developerDetails.phone')"
            :label-attrs="{ for: id + '-phone' }"
          >
            <Input
              v-model.trim="profile.phone"
              :disabled="saving"
              placeholder="+1 202 555 0142"
              :max-length="40"
              :input-attrs="{ id: id + '-phone', type: 'tel' }"
            />
          </FormItem>
        </DeveloperForm>
      </Modal>
      <Modal
        v-if="apiIDs"
        :title="t('developerDetails.editApiGrants')"
        :submit="t(grantPreview ? 'developerDetails.saveGrants' : 'workspace.preview')"
        :busy="saving"
        :submit-disabled="!ready || grantsChanged"
        :error="actionError"
        wide
        @close="closeGrants"
        @submit="saveGrants"
      >
        <p
          v-if="!ready || grantsChanged"
          role="status"
        >
          {{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}
        </p>
        <APISelection
          v-model="apiIDs"
          :disabled="saving"
          :apis="apis"
          :legend="t('developerDetails.directApiGrants')"
          :empty="t('developerDetails.createApisBeforeAssigningGrants')"
        />
        <template v-if="grantPreview">
          <p>{{ t('grants.review') }} {{ grantPreview.api_ids.length }}</p>
          <h3>{{ t('grants.added') }}</h3>
          <ul>
            <li
              v-for="api in grantPreview.added"
              :key="api"
            >
              {{ apiNames.get(api) || api }}
            </li>
          </ul>
          <h3>{{ t('grants.removed') }}</h3>
          <ul>
            <li
              v-for="api in grantPreview.removed"
              :key="api"
            >
              {{ apiNames.get(api) || api }}
            </li>
          </ul>
          <template v-if="grantPreview.affected_applications.length">
            <h3>{{ t('grants.affectedApplications') }}</h3>
            <ul>
              <li
                v-for="app in grantPreview.affected_applications"
                :key="app"
              >
                {{ developer?.applications.find((item) => item.id === app)?.name || app }}
              </li>
            </ul>
          </template>
          <p>{{ t('grants.expiry') }} {{ timestamp(grantPreview.expires_at) }}</p>
          <Button
            :disabled="saving"
            @click="grantPreview = undefined"
            >{{ t('grants.reviewAgain') }}</Button
          >
        </template>
        <template v-if="affected.length && !grantPreview">
          <Alert type="warning">{{
            t(
              affected.length === 1
                ? 'developerDetails.removeGrantFromApplication'
                : 'developerDetails.removeGrantFromApplications',
            )
          }}</Alert>
          <ul class="developer-list">
            <li
              v-for="app in affected"
              :key="app.id"
            >
              {{ app.name }}
            </li>
          </ul>
        </template>
      </Modal>
      <Modal
        v-if="account && accountCopy"
        :title="accountCopy.title"
        :submit="accountCopy.confirm"
        :busy="saving"
        :submit-disabled="!ready || recordChanged"
        :error="actionError"
        novalidate
        @close="closeAccount"
        @submit="saveAccount"
      >
        <p
          v-if="!ready || recordChanged"
          role="status"
        >
          {{ t(!ready ? 'pageView.writeUnavailable' : 'pageView.recordChanged') }}
        </p>
        <p>{{ accountCopy.detail }}</p>
        <DeveloperSignInEmail
          v-if="account.action === 'set_email'"
          ref="emailField"
          v-model.trim="account.email"
          :disabled="saving"
        />
      </Modal>
      <TemporaryLoginDialog
        v-if="login"
        ref="temporaryLoginDialog"
        :login="login"
        @close="login = undefined"
      />
      <EnableDialog
        v-if="pendingStatus"
        entity="developers"
        :item="pendingStatus"
        :blocked="!ready || recordChanged"
        :changed="ready && recordChanged"
        @close="pendingStatus = undefined"
        @saved="statusSaved"
      />
    </template>
  </PageView>
</template>

<style scoped>
.developer-card + .developer-card {
  margin-top: 16px;
}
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
