<script setup lang="ts">
import { confirmDiscard } from '../../shared/src/decision'
import { providePageVisibility } from '../../shared/src/pageVisibility'
import { apiSelectionFingerprint } from './apiSelectionFingerprint'
import { t } from '../../shared/src/locale'
import { computed, ref, watch, useId, useTemplateRef, onMounted, onBeforeUnmount } from 'vue'
import {
  Alert,
  Badge,
  Button,
  Descriptions,
  DescriptionsItem,
  Form,
  FormItem,
  Input,
  List,
  ListItem,
  ListItemMeta,
  Skeleton,
  SkeletonLine,
  Tabs,
  TabPane,
  TypographyText,
} from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import APISelection from '../../shared/src/APISelection.vue'
import DataTable from '../../shared/src/DataTable.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import Modal from '../../shared/src/Modal.vue'
import WorkspaceDrawer from '../../shared/src/WorkspaceDrawer.vue'
import { APIError, timestamp, uiMessage } from '../../shared/src/api'
import type { APIRoute } from '../../shared/src/api'
import { useAction, usePageData, type LoadStatus } from '../../shared/src/pageData'
import DeveloperForm from './DeveloperForm.vue'
import DeveloperSignInEmail from './DeveloperSignInEmail.vue'
import { countCodePoints, sliceCodePoints } from './developerText'
import EnableDialog from './EnableDialog.vue'
import TemporaryLoginDialog from './TemporaryLogin.vue'
import { admin } from './consoleAPI'
import { useConsoleAccess } from './access'
import type { Developer, DeveloperDetail, DeveloperProfile, TemporaryLogin } from './consoleAPI'
import { useEnable } from './useEnable'

const props = defineProps<{
  row: Developer
  visible: boolean
  apis: APIRoute[]
  catalogStatus: LoadStatus
  catalogError: string
  loadCatalog: () => Promise<void> | undefined
  refreshCatalog: () => Promise<void>
}>()
const emit = defineEmits<{ dismiss: []; closed: []; updated: [developer: DeveloperDetail] }>()
const access = useConsoleAccess()
const path = 'developers/' + props.row.id
const {
  data: developer,
  busy,
  error,
  status,
  refresh,
} = usePageData(() => admin.get<DeveloperDetail>(path), undefined)
const { busy: saving, error: actionError, run } = useAction()
const { pendingStatus, toggle, statusSaved } = useEnable(refreshDeveloper)
const profile = ref<DeveloperProfile>()
const profileInitial = ref('')
const grantsInitial = ref('')
const accountInitial = ref('')
const baseline = ref('')
const baselineApis = ref<Record<string, string>>({})
const ready = computed(() => status.value === 'ready')
const safeToShow = computed(
  () => status.value !== 'unauthenticated' && status.value !== 'forbidden',
)
const identity = computed(() => (safeToShow.value ? (developer.value ?? props.row) : undefined))
providePageVisibility(status, refreshDeveloper)

type Tab = 'profile' | 'account' | 'grants' | 'applications'
const activeTab = ref<Tab>('profile')
const pendingLeave = ref<Tab | 'dismiss'>()
const grantSearch = ref('')
const formId = 'developer-profile-' + useId()
const applicationLink = '#applications?' + new URLSearchParams({ developer: props.row.id })
const canManageApplications = computed(() => access.can('applications:read'))
const catalogLoading = computed(() => props.catalogStatus === 'initial-loading')
const catalogBusy = computed(() => catalogLoading.value || props.catalogStatus === 'refreshing')
async function refreshDeveloper() {
  await refresh()
  if (ready.value && developer.value) emit('updated', developer.value)
}
function refreshCurrentTab() {
  void refreshDeveloper()
  if (activeTab.value === 'grants' || activeTab.value === 'applications')
    void props.refreshCatalog()
}
function changeTab(next: string | number) {
  if (next !== 'profile' && next !== 'account' && next !== 'grants' && next !== 'applications')
    return
  if (next !== activeTab.value) requestLeave(next)
}
function requestLeave(next: Tab | 'dismiss') {
  if (drawerBusy.value) return
  if (dirty.value) {
    pendingLeave.value = next
    return
  }
  leave(next)
}
function leave(next: Tab | 'dismiss') {
  pendingLeave.value = undefined
  profile.value = undefined
  apiIDs.value = undefined
  actionError.value = ''
  if (next === 'dismiss') {
    emit('dismiss')
    return
  }
  activeTab.value = next
  if (next === 'grants' || next === 'applications') void props.loadCatalog()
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
async function discardChanges(dirty: boolean) {
  return !dirty || (await confirmDiscard(t('draftSafety.discard')))
}
async function closeProfile() {
  if (!saving.value && (await discardChanges(profileDirty.value))) profile.value = undefined
}
async function closeGrants() {
  if (!saving.value && (await discardChanges(grantsDirty.value))) apiIDs.value = undefined
}
async function closeAccount() {
  if (!saving.value && (await discardChanges(accountDirty.value))) account.value = undefined
}
const dirty = computed(() => profileDirty.value || grantsDirty.value || accountDirty.value)
const drawerBusy = computed(
  () =>
    saving.value ||
    !!(
      account.value ||
      pendingStatus.value ||
      login.value ||
      unknownReset.value ||
      pendingLeave.value
    ),
)
async function canLeave() {
  if (saving.value || pendingStatus.value) return false
  if (login.value && !((await temporaryLoginDialog.value?.canLeave()) ?? false)) return false
  return await discardChanges(dirty.value)
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (saving.value || dirty.value) {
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
const apisById = computed(() => new Map(props.apis.map((api) => [api.id, api])))
const apiName = (id: string) => apisById.value.get(id)?.name ?? id
const visibleGrants = computed(() => {
  const query = grantSearch.value.trim().toLocaleLowerCase()
  return (developer.value?.api_ids ?? [])
    .map((id) => {
      const api = apisById.value.get(id)
      return { id, name: api?.name ?? id, path: api?.path, method: api?.method, group: api?.group }
    })
    .filter((api) =>
      [api.name, api.path, api.method, api.group].some((value) =>
        value?.toLocaleLowerCase().includes(query),
      ),
    )
})
const profileColumns = computed(() => (narrow.value ? 1 : 2))
const narrowViewport = window.matchMedia('(max-width: 480px)')
const narrow = ref(narrowViewport.matches)
function resizeProfile(event: MediaQueryListEvent) {
  narrow.value = event.matches
}
onMounted(() => narrowViewport.addEventListener('change', resizeProfile))
onBeforeUnmount(() => narrowViewport.removeEventListener('change', resizeProfile))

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
  if (!ready.value || props.catalogStatus !== 'ready' || !developer.value) return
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

async function saveProfile() {
  if (!profile.value || !ready.value || recordChanged.value) return
  if (!profileFields.value?.validate()) return
  return run(async () => {
    await admin.send(path, 'PUT', profile.value)
    profile.value = undefined
    await refreshDeveloper()
  }, t('developerDetails.developerUpdated'))
}

async function saveGrants() {
  if (!ready.value || props.catalogStatus !== 'ready' || grantsChanged.value) return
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
      await refreshDeveloper()
    },
    committing ? t('developerDetails.directGrantsUpdated') : undefined,
  )
}

async function saveAccount() {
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
        await refreshDeveloper()
        return
      }
      account.value = undefined
      login.value = credentials
      await refreshDeveloper()
    },
    operation.action === 'reset_password'
      ? undefined
      : t('developerDetails.developerAccountUpdated'),
  )
}
</script>

<template>
  <WorkspaceDrawer
    :visible="visible"
    :title="identity?.name || t('developerDetails.developer')"
    width="min(760px, 100vw)"
    :busy="drawerBusy"
    mask-closable
    @cancel="requestLeave('dismiss')"
    @close="emit('closed')"
  >
    <template #header>
      <div class="developer-drawer-identity">
        <div
          class="arco-drawer-title"
          :title="identity?.name"
        >
          {{ identity?.name || t('developerDetails.developer') }}
        </div>
        <TypographyText
          v-if="identity"
          type="secondary"
          :title="identity.email"
          class="developer-drawer-email"
        >
          {{ identity.email }}
        </TypographyText>
        <Badge
          v-if="identity"
          :status="identity.enabled ? 'success' : 'normal'"
          :text="t(identity.enabled ? 'common.enabled' : 'common.disabled')"
        />
      </div>
    </template>

    <Alert
      v-if="error"
      type="error"
      role="alert"
    >
      {{ uiMessage(error) }}
      <template #action>
        <Button
          size="small"
          @click="refreshCurrentTab"
          >{{ t('developerDetails.retry') }}</Button
        >
      </template>
    </Alert>

    <Alert
      v-if="
        (profile && (!ready || recordChanged)) ||
        (apiIDs && (!ready || grantsChanged || catalogStatus !== 'ready'))
      "
      type="warning"
    >
      {{
        t(
          !ready || (apiIDs && catalogStatus !== 'ready')
            ? 'pageView.writeUnavailable'
            : 'pageView.recordChanged',
        )
      }}
    </Alert>
    <Alert
      v-if="(profile || apiIDs) && actionError"
      type="error"
      role="alert"
    >
      {{ uiMessage(actionError) }}
    </Alert>

    <Tabs
      :active-key="activeTab"
      lazy-load
      class="developer-tabs"
      @update:active-key="changeTab"
    >
      <template #extra>
        <Button
          v-if="developer && safeToShow"
          type="text"
          shape="square"
          :aria-label="t('pageView.refresh')"
          :loading="busy || (activeTab !== 'profile' && activeTab !== 'account' && catalogBusy)"
          :disabled="drawerBusy"
          @click="refreshCurrentTab"
          ><template #icon><IconRefresh /></template
        ></Button>
      </template>
      <TabPane
        key="profile"
        :title="t('developerDetails.basicInformation')"
      >
        <Skeleton
          v-if="status === 'initial-loading'"
          animation
        >
          <SkeletonLine :rows="4" />
        </Skeleton>
        <div
          v-else-if="developer && safeToShow"
          class="developer-tab-content"
        >
          <template v-if="!profile">
            <Descriptions
              :column="profileColumns"
              layout="vertical"
            >
              <DescriptionsItem :label="t('common.name')">{{ developer.name }}</DescriptionsItem>
              <DescriptionsItem :label="t('common.type')">
                {{
                  t(
                    developer.kind === 'organization'
                      ? 'developerDetails.organization'
                      : 'developerDetails.individual',
                  )
                }}
              </DescriptionsItem>
              <DescriptionsItem :label="t('developerDetails.contact')">{{
                developer.contact || '–'
              }}</DescriptionsItem>
              <DescriptionsItem :label="t('developerDetails.phone')">{{
                developer.phone || '–'
              }}</DescriptionsItem>
              <DescriptionsItem :label="t('common.created')">{{
                timestamp(developer.created_at)
              }}</DescriptionsItem>
              <DescriptionsItem
                :label="t('common.notes')"
                :span="profileColumns"
              >
                <span class="developer-notes">{{ developer.note || '–' }}</span>
              </DescriptionsItem>
            </Descriptions>
          </template>
          <Form
            v-else
            :id="formId"
            :model="profile"
            layout="vertical"
            novalidate
            @submit="saveProfile"
          >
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
          </Form>
        </div>
      </TabPane>
      <TabPane
        key="account"
        :title="t('developerDetails.portalAccount')"
      >
        <Skeleton
          v-if="status === 'initial-loading'"
          animation
        >
          <SkeletonLine :rows="4" />
        </Skeleton>
        <List
          v-else-if="developer && safeToShow"
          :bordered="false"
          class="developer-account-settings"
        >
          <ListItem>
            <template #meta>
              <ListItemMeta
                :title="t('common.signInEmail')"
                :description="developer.email"
              />
            </template>
            <template #actions>
              <Button
                type="text"
                :disabled="!ready"
                @click="openAccount('set_email')"
              >
                {{ t('developerDetails.changeEmail') }}
              </Button>
            </template>
          </ListItem>
          <ListItem>
            <template #meta>
              <ListItemMeta
                :title="t('developerDetails.password')"
                :description="t('developerDetails.endExistingPortalSessionsAndIssueATemporary')"
              />
            </template>
            <div
              v-if="developer.must_change_password"
              class="action-row"
            >
              <Badge
                status="warning"
                :text="t('developerDetails.temporaryPassword')"
              />
              <TypographyText
                v-if="developer.temporary_password_expires_at"
                type="secondary"
              >
                {{ t('developerDetails.temporaryPasswordExpiry') }}
                {{ timestamp(developer.temporary_password_expires_at) }}
              </TypographyText>
            </div>
            <template #actions>
              <Button
                type="text"
                :disabled="!ready"
                @click="openAccount('reset_password')"
              >
                {{ t('developerDetails.resetPassword') }}
              </Button>
            </template>
          </ListItem>
          <ListItem>
            <template #meta>
              <ListItemMeta
                :title="t('developerDetails.portalSessions')"
                :description="t('developerDetails.signOutThisDeveloperOnEveryDevice')"
              />
            </template>
            <template #actions>
              <Button
                type="text"
                status="danger"
                :disabled="!ready"
                @click="openAccount('revoke_sessions')"
              >
                {{ t('developerDetails.revokeSessions') }}
              </Button>
            </template>
          </ListItem>
          <ListItem>
            <template #meta>
              <ListItemMeta :title="t('developerDetails.portalLogin')">
                <template #description>
                  <Badge
                    :status="developer.account_enabled ? 'success' : 'normal'"
                    :text="
                      t(
                        developer.account_enabled
                          ? 'developerDetails.loginEnabled'
                          : 'developerDetails.loginDisabled',
                      )
                    "
                  />
                </template>
              </ListItemMeta>
            </template>
            <template #actions>
              <Button
                type="text"
                :status="developer.account_enabled ? 'danger' : 'normal'"
                :disabled="!ready"
                @click="openAccount('set_enabled')"
              >
                {{
                  t(
                    developer.account_enabled
                      ? 'developerDetails.disableLogin'
                      : 'developerDetails.enableLogin',
                  )
                }}
              </Button>
            </template>
          </ListItem>
        </List>
      </TabPane>
      <TabPane
        key="grants"
        :title="
          t('developerDetails.withCount', {
            label: t('developerDetails.apiAccess'),
            count: identity?.api_ids.length ?? 0,
          })
        "
      >
        <Skeleton
          v-if="status === 'initial-loading' || catalogLoading"
          animation
        >
          <SkeletonLine :rows="4" />
        </Skeleton>
        <div
          v-else-if="developer && safeToShow"
          class="developer-tab-content"
        >
          <Alert
            v-if="catalogError"
            type="warning"
            role="alert"
          >
            {{ uiMessage(catalogError) }}
            <template #action>
              <Button
                size="small"
                @click="refreshCatalog"
                >{{ t('developerDetails.retry') }}</Button
              >
            </template>
          </Alert>
          <template v-if="apiIDs">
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
                  {{ apiName(api) }}
                </li>
              </ul>
              <h3>{{ t('grants.removed') }}</h3>
              <ul>
                <li
                  v-for="api in grantPreview.removed"
                  :key="api"
                >
                  {{ apiName(api) }}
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
          </template>
          <template v-else>
            <Input
              v-model="grantSearch"
              allow-clear
              :placeholder="t('developerDetails.searchGrants')"
              :input-attrs="{ 'aria-label': t('developerDetails.searchGrants') }"
            />
            <DataTable
              :rows="visibleGrants"
              :column-min-widths="[224]"
              :column-widths="[undefined, 104, 144]"
              :columns="[t('common.api'), t('routeForm.publicMethod'), t('routeForm.apiGroup')]"
            >
              <template #default="{ row, column }">
                <div
                  v-if="column === 0"
                  class="developer-resource"
                >
                  <TypographyText :title="row.name">{{ row.name }}</TypographyText>
                  <TypographyText
                    v-if="row.path"
                    type="secondary"
                    :title="row.path"
                    >{{ row.path }}</TypographyText
                  >
                </div>
                <template v-else-if="column === 1">{{ row.method || '–' }}</template>
                <template v-else>{{ row.group || '–' }}</template>
              </template>
              <template #empty><EmptyState /></template>
            </DataTable>
          </template>
        </div>
      </TabPane>
      <TabPane
        key="applications"
        :title="
          t('developerDetails.withCount', {
            label: t('common.applications'),
            count: identity?.application_count ?? 0,
          })
        "
      >
        <Skeleton
          v-if="status === 'initial-loading' || catalogLoading"
          animation
        >
          <SkeletonLine :rows="4" />
        </Skeleton>
        <div
          v-else-if="developer && safeToShow"
          class="developer-tab-content"
        >
          <Alert
            v-if="catalogError"
            type="warning"
            role="alert"
          >
            {{ uiMessage(catalogError) }}
            <template #action>
              <Button
                size="small"
                @click="refreshCatalog"
                >{{ t('developerDetails.retry') }}</Button
              >
            </template>
          </Alert>
          <DataTable
            :rows="developer.applications"
            :column-min-widths="[220, undefined, 180]"
            :column-widths="[undefined, 112]"
            :columns="[
              t('common.application'),
              t('common.status'),
              t('developerDetails.selectedApis'),
            ]"
          >
            <template #default="{ row, column }">
              <div
                v-if="column === 0"
                class="developer-resource"
              >
                <TypographyText :title="row.name">{{ row.name }}</TypographyText>
                <TypographyText
                  type="secondary"
                  :title="row.id"
                  >{{ row.id }}</TypographyText
                >
              </div>
              <Badge
                v-else-if="column === 1"
                :status="row.enabled ? 'success' : 'normal'"
                :text="t(row.enabled ? 'common.enabled' : 'common.disabled')"
              />
              <TypographyText
                v-else
                class="developer-api-names"
                :title="row.api_ids.map(apiName).join(', ')"
                >{{ row.api_ids.map(apiName).join(', ') || '–' }}</TypographyText
              >
            </template>
            <template #empty><EmptyState /></template>
          </DataTable>
        </div>
      </TabPane>
    </Tabs>

    <template #footer>
      <div class="developer-footer-actions">
        <template v-if="profile">
          <Button
            :disabled="saving"
            @click="closeProfile"
            >{{ t('common.cancel') }}</Button
          >
          <Button
            type="primary"
            html-type="submit"
            :form="formId"
            :loading="saving"
            :disabled="!ready || recordChanged"
          >
            {{ t('common.save') }}
          </Button>
        </template>
        <template v-else-if="apiIDs">
          <Button
            :disabled="saving"
            @click="closeGrants"
            >{{ t('common.cancel') }}</Button
          >
          <Button
            v-if="grantPreview"
            :disabled="saving"
            @click="grantPreview = undefined"
          >
            {{ t('grants.reviewAgain') }}
          </Button>
          <Button
            type="primary"
            :loading="saving"
            :disabled="!ready || grantsChanged || catalogStatus !== 'ready'"
            @click="saveGrants"
          >
            {{ t(grantPreview ? 'developerDetails.saveGrants' : 'workspace.preview') }}
          </Button>
        </template>
        <template v-else>
          <Button
            :disabled="drawerBusy"
            @click="requestLeave('dismiss')"
            >{{ t('common.close') }}</Button
          >
          <template v-if="developer && safeToShow && activeTab === 'profile'">
            <Button
              :status="developer.enabled ? 'danger' : 'normal'"
              :disabled="!ready || drawerBusy"
              @click="toggleDeveloper"
            >
              {{
                t(
                  developer.enabled
                    ? 'developerDetails.disableDeveloper'
                    : 'developerDetails.enableDeveloper',
                )
              }}
            </Button>
            <Button
              type="primary"
              :disabled="!ready || drawerBusy"
              @click="editProfile"
            >
              {{ t('developerDetails.editDeveloper') }}
            </Button>
          </template>
          <Button
            v-if="developer && safeToShow && activeTab === 'grants'"
            type="primary"
            :disabled="!ready || drawerBusy || catalogStatus !== 'ready'"
            @click="editGrants"
            >{{ t('developerDetails.editApiGrants') }}</Button
          >
          <Button
            v-if="developer && safeToShow && activeTab === 'applications' && canManageApplications"
            type="primary"
            :href="applicationLink"
            >{{ t('developerDetails.manageApplications') }}</Button
          >
        </template>
      </div>
    </template>
  </WorkspaceDrawer>

  <Modal
    v-if="pendingLeave"
    :title="t('developerDetails.discardTitle')"
    :submit="t('developerDetails.discard')"
    :busy="false"
    danger
    @close="pendingLeave = undefined"
    @submit="pendingLeave && leave(pendingLeave)"
    ><p>{{ t('draftSafety.discard') }}</p></Modal
  >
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
    v-if="account && accountCopy"
    :danger="
      (account.action === 'set_enabled' && !account.enabled) || account.action === 'revoke_sessions'
    "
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

<style scoped>
:global(.arco-drawer-header:has(.developer-drawer-identity)) {
  height: auto;
  padding: 16px 24px;
  justify-content: space-between;
  gap: 12px;
}
.developer-footer-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
}
.developer-drawer-identity {
  display: grid;
  gap: 4px;
  min-width: 0;
}
.developer-drawer-identity :is(.arco-drawer-title, .developer-drawer-email) {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  margin: 0;
}
.developer-drawer-email,
.developer-resource .arco-typography-secondary {
  font-size: 12px;
}
.developer-tabs {
  min-width: 0;
}
.developer-tabs :deep(.arco-tabs-content-item:not(.arco-tabs-content-item-active)) {
  visibility: hidden;
}
.developer-tab-content {
  display: grid;
  min-width: 0;
  gap: 16px;
  padding-block-start: 8px;
}
.developer-tab-content :deep(.arco-form) {
  min-width: 0;
}
.developer-notes {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.developer-tab-content :deep(.arco-descriptions-item-value),
.developer-account-settings :deep(.arco-list-item-meta-description) {
  overflow-wrap: anywhere;
}
.developer-resource {
  display: grid;
  gap: 4px;
  min-width: 0;
}
.developer-resource .arco-typography,
.developer-api-names {
  min-width: 0;
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.developer-list {
  margin-block: 0;
  padding-inline-start: 20px;
}
</style>
