<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { businessColumns } from '../../shared/src/typography'
import { confirmDiscard } from '../../shared/src/decision'
import { providePageVisibility } from '../../shared/src/pageVisibility'
import { t } from '../../shared/src/locale'
import {
  computed,
  nextTick,
  ref,
  watch,
  useId,
  useTemplateRef,
  onMounted,
  onBeforeUnmount,
} from 'vue'
import {
  Alert,
  Button,
  Form,
  FormItem,
  Input,
  Tag,
  Table,
  Tooltip,
  Tabs,
  TabPane,
  TypographyText,
} from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import CopyButton from '../../shared/src/CopyButton.vue'
import HttpMethod from '../../shared/src/HttpMethod.vue'
import PageSkeleton from '../../shared/src/PageSkeleton.vue'
import APIChoicePicker from '../../shared/src/APIChoicePicker.vue'
import DataTable from '../../shared/src/DataTable.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import Modal from '../../shared/src/Modal.vue'
import WorkspaceDrawer from '../../shared/src/WorkspaceDrawer.vue'
import { APIError, timestamp, uiMessage } from '../../shared/src/api'
import {
  loadAPIChoiceLabels,
  type APIChoice,
  type APIChoicePage,
  type LoadAPIChoices,
} from '../../shared/src/apiChoices'
import { useAction, usePageData } from '../../shared/src/pageData'
import DeveloperForm from './DeveloperForm.vue'
import DeveloperSignInEmail from './DeveloperSignInEmail.vue'
import { countCodePoints, sliceCodePoints } from '../../shared/src/displayText'
import EnableDialog from './EnableDialog.vue'
import TemporaryLoginDialog from './TemporaryLogin.vue'
import { admin } from './consoleAPI'
import { useConsoleAccess } from './access'
import type { Developer, DeveloperDetail, DeveloperProfile, TemporaryLogin } from './consoleAPI'
import { useEnable } from './useEnable'

const props = defineProps<{
  row: Developer
  visible: boolean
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
const grantsInitial = ref<string[]>([])
const accountInitial = ref('')
const baseline = ref('')
const ready = computed(() => status.value === 'ready')
const safeToShow = computed(
  () => status.value !== 'unauthenticated' && status.value !== 'forbidden',
)
const identity = computed(() => (safeToShow.value ? (developer.value ?? props.row) : undefined))
providePageVisibility(status, refreshDeveloper)

type Tab = 'profile' | 'account' | 'grants' | 'applications'
const activeTab = ref<Tab>('profile')
const tabAnchor = useTemplateRef('tabAnchor')
const tabScroll = new Map<Tab, number>()
function drawerBody() {
  return tabAnchor.value?.closest<HTMLElement>('.workspace-drawer-body')
}
function showTabStart() {
  void nextTick(() => drawerBody()?.scrollTo(0, 0))
}
const grantSearch = ref('')
const formId = 'developer-profile-' + useId()
const applicationLink = '#applications?' + new URLSearchParams({ developer: props.row.id })
const canManageApplications = computed(() => access.can('applications:read'))
const canReadCatalog = computed(() => access.can('apis:read'))
const canEditProfile = computed(() => access.can('developers:write', 'developer', props.row.id))
const canChangeStatus = computed(() => access.can('developers:status', 'developer', props.row.id))
const canManageAccount = computed(() => access.can('accounts:manage', 'developer', props.row.id))
const canWriteGrants = computed(
  () => canReadCatalog.value && access.can('grants:write', 'developer', props.row.id),
)
const canManageGrants = computed(() => canWriteGrants.value && !!developer.value)
const loadChoices: LoadAPIChoices = (query) =>
  admin.send<APIChoicePage>(path + '/api-choices', 'POST', query)
const {
  data: publishedLabels,
  error: catalogError,
  status: catalogStatus,
  refresh: refreshCatalog,
} = usePageData(
  () => loadAPIChoiceLabels(developer.value?.api_ids ?? [], loadChoices),
  new Map<string, APIChoice>(),
  { immediate: false },
)
const catalogVisible = computed(
  () => canReadCatalog.value && ['ready', 'refreshing', 'stale'].includes(catalogStatus.value),
)
const catalogLoading = computed(
  () => canReadCatalog.value && catalogStatus.value === 'initial-loading',
)
const catalogBusy = computed(() => catalogLoading.value || catalogStatus.value === 'refreshing')
const selectedLabels = ref(new Map<string, APIChoice>())
function rememberLabels(rows: APIChoice[]) {
  selectedLabels.value = new Map([
    ...selectedLabels.value,
    ...rows.map((row) => [row.id, row] as const),
  ])
}
async function refreshDeveloper() {
  await refresh()
  if (ready.value && developer.value) emit('updated', developer.value)
}
async function refreshCurrentTab() {
  await refreshDeveloper()
  if (canReadCatalog.value && (activeTab.value === 'grants' || activeTab.value === 'applications'))
    await refreshCatalog()
}
function changeTab(next: string | number) {
  if (next !== 'profile' && next !== 'account' && next !== 'grants' && next !== 'applications')
    return
  if (next !== activeTab.value) requestLeave(next)
}
async function requestLeave(next: Tab | 'dismiss') {
  if (drawerBusy.value || !(await discardChanges(dirty.value))) return
  const body = drawerBody()
  tabScroll.set(activeTab.value, profile.value || apiIDs.value ? 0 : (body?.scrollTop ?? 0))
  profile.value = undefined
  apiIDs.value = undefined
  actionError.value = ''
  if (next === 'dismiss') {
    emit('dismiss')
    return
  }
  activeTab.value = next
  if (canReadCatalog.value && (next === 'grants' || next === 'applications')) void refreshCatalog()
  await nextTick()
  drawerBody()?.scrollTo(0, tabScroll.get(next) ?? 0)
}
const recordChanged = computed(
  () =>
    !!baseline.value && (!developer.value || JSON.stringify(developer.value) !== baseline.value),
)
const grantsChanged = computed(() => recordChanged.value)
function captureBaseline() {
  baseline.value = JSON.stringify(developer.value)
}
function toggleDeveloper() {
  const row = developer.value
  if (!row || !ready.value || !canChangeStatus.value) return
  captureBaseline()
  toggle(row.id, row.name, row.enabled)
}
const profileFields = useTemplateRef('profileFields')
const emailField = useTemplateRef('emailField')
const id = useId()
const apiIDs = ref<string[]>()
type GrantScope = { kind: 'product' | 'group'; id: string; label: string; include: boolean }
const grantScopes = ref<GrantScope[]>([])
function canChangeGrantScope(kind: 'product' | 'group', id: string) {
  return kind === 'product'
    ? access.can('products:read', 'product', id)
    : access.can('api-groups:read', 'api_group', id)
}
function changeGrantScope(kind: GrantScope['kind'], id: string, label: string, include: boolean) {
  grantScopes.value = [
    ...grantScopes.value.filter((scope) => scope.id !== id),
    { kind, id, label, include },
  ]
}
function removeGrantScope(id: string) {
  grantScopes.value = grantScopes.value.filter((scope) => scope.id !== id)
}
interface GrantPreview {
  added: string[]
  removed: string[]
  affected_applications: string[]
  generation: number
  revision: string
  expires_at: string
}
const grantPreview = ref<GrantPreview>()
watch(
  apiIDs,
  (ids) => {
    if (!ids) {
      selectedLabels.value = new Map()
      grantScopes.value = []
    }
    grantPreview.value = undefined
  },
  { deep: true, flush: 'sync' },
)
watch(actionError, (message) => {
  if (message && (profile.value || apiIDs.value)) showTabStart()
})
const login = ref<TemporaryLogin>()
const unknownReset = ref('')
const temporaryLoginDialog = useTemplateRef('temporaryLoginDialog')
const profileDirty = computed(
  () => !!profile.value && JSON.stringify(profile.value) !== profileInitial.value,
)
const grantsDirty = computed(
  () =>
    !!apiIDs.value &&
    (grantScopes.value.length > 0 ||
      JSON.stringify([...apiIDs.value].sort()) !== JSON.stringify(grantsInitial.value)),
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
  if (!saving.value && (await discardChanges(grantsDirty.value))) {
    apiIDs.value = undefined
    showTabStart()
  }
}
async function closeAccount() {
  if (!saving.value && (await discardChanges(accountDirty.value))) account.value = undefined
}
const dirty = computed(() => profileDirty.value || grantsDirty.value || accountDirty.value)
const drawerBusy = computed(
  () =>
    saving.value || !!(account.value || pendingStatus.value || login.value || unknownReset.value),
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
const apisById = computed(
  () => new Map(catalogVisible.value ? [...publishedLabels.value, ...selectedLabels.value] : []),
)
const apiName = (id: string) => apisById.value.get(id)?.name ?? t('developerDetails.unknownApi')
const visibleGrants = computed(() => {
  const query = grantSearch.value.trim().toLocaleLowerCase()
  return (developer.value?.api_ids ?? [])
    .map((id) => {
      const api = apisById.value.get(id)
      return { id, name: apiName(id), path: api?.path, method: api?.method, group: api?.group }
    })
    .filter((api) =>
      [api.name, api.path, api.method, api.group].some((value) =>
        value?.toLocaleLowerCase().includes(query),
      ),
    )
})
const previewExpired = ref(false)
watch(grantPreview, (preview, _, onCleanup) => {
  previewExpired.value = false
  if (!preview) return
  const remaining = Date.parse(preview.expires_at) - Date.now()
  const timeout = window.setTimeout(
    () => {
      previewExpired.value = true
    },
    Math.max(0, remaining),
  )
  onCleanup(() => window.clearTimeout(timeout))
})
const changes = computed(() => {
  const preview = grantPreview.value
  if (!preview) return []
  return [
    ...preview.added.map((id) => ({ id, added: true })),
    ...preview.removed.map((id) => ({ id, added: false })),
  ].map((item) => ({ ...item, name: apiName(item.id), api: apisById.value.get(item.id) }))
})
const impactedNames = computed(() => {
  const byId = new Map(developer.value?.applications.map((app) => [app.id, app.name]))
  return (
    grantPreview.value?.affected_applications.map(
      (id) => byId.get(id) || t('developerDetails.unknownApplication'),
    ) ?? []
  )
})

const removed = computed(
  () => new Set(grantsInitial.value.filter((id) => !apiIDs.value?.includes(id))),
)
const affected = computed(
  () =>
    developer.value?.applications.filter((app) =>
      app.api_ids.some((id) => removed.value.has(id)),
    ) ?? [],
)

function editProfile() {
  const row = developer.value
  if (!row || !ready.value || !canEditProfile.value) return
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
  if (!ready.value || !canManageGrants.value || catalogStatus.value !== 'ready' || !developer.value)
    return
  captureBaseline()
  actionError.value = ''
  grantPreview.value = undefined
  showTabStart()
  grantsInitial.value = developer.value.api_ids
    .filter((id) => access.can('grants:write', 'api', id))
    .sort()
  apiIDs.value = [...grantsInitial.value]
}

function openAccount(action: AccountAction) {
  const row = developer.value
  if (!row || !ready.value || !canManageAccount.value) return
  captureBaseline()
  actionError.value = ''
  account.value = { action, email: row.email, enabled: !row.account_enabled }
  accountInitial.value = JSON.stringify(account.value)
}

async function saveProfile() {
  if (
    !profile.value ||
    !profileDirty.value ||
    !canEditProfile.value ||
    !ready.value ||
    recordChanged.value
  )
    return
  if (!profileFields.value?.validate()) return
  return run(async () => {
    await admin.send(path, 'PUT', profile.value)
    profile.value = undefined
    await refreshDeveloper()
  }, t('developerDetails.developerUpdated'))
}

function returnToSelection() {
  grantPreview.value = undefined
  actionError.value = ''
  showTabStart()
}
async function saveGrants() {
  if (
    !ready.value ||
    catalogStatus.value !== 'ready' ||
    grantsChanged.value ||
    !grantsDirty.value ||
    !canManageGrants.value
  )
    return
  if (grantPreview.value && Date.parse(grantPreview.value.expires_at) <= Date.now()) {
    previewExpired.value = true
    return
  }
  const committing = !!grantPreview.value
  return run(
    async () => {
      if (!grantPreview.value) {
        const requested = new Set(apiIDs.value ?? [])
        const previous = new Set(grantsInitial.value)
        const added = [...requested].filter((id) => !previous.has(id))
        const removed = [...previous].filter((id) => !requested.has(id))
        function selector(include: boolean) {
          const scopes = grantScopes.value.filter((scope) => scope.include === include)
          const ids = include ? added : removed
          if (!ids.length && !scopes.length) return
          return {
            api_ids: ids,
            product_ids: scopes.filter(({ kind }) => kind === 'product').map(({ id }) => id),
            group_ids: scopes.filter(({ kind }) => kind === 'group').map(({ id }) => id),
            exclude_api_ids: scopes.length ? (include ? removed : added) : undefined,
          }
        }
        const preview = await admin.send<GrantPreview>(path + '/apis/preview', 'POST', {
          add: selector(true),
          remove: selector(false),
        })
        grantPreview.value = preview
        const labels = await loadAPIChoiceLabels(
          [...preview.added, ...preview.removed],
          loadChoices,
        ).catch(() => new Map<string, APIChoice>())
        rememberLabels([...labels.values()])
        showTabStart()
        return
      }
      await admin.send(path + '/apis', 'PUT', { revision: grantPreview.value.revision })
      apiIDs.value = undefined
      showTabStart()
      await refreshCurrentTab()
    },
    committing ? t('developerDetails.directGrantsUpdated') : undefined,
  )
}

async function saveAccount() {
  const operation = account.value
  if (!operation || !canManageAccount.value || !ready.value || recordChanged.value) return
  if (operation.action === 'set_email' && !accountDirty.value) return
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
      <div class="developer-identity">
        <span
          class="developer-name"
          :title="identity?.name"
          >{{ identity?.name || t('developerDetails.developer') }}</span
        >
        <StatusText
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

    <div
      ref="tabAnchor"
      class="developer-body"
    >
      <Tabs
        :active-key="activeTab"
        lazy-load
        class="developer-tabs"
        @update:active-key="changeTab"
      >
        <template #extra>
          <Tooltip
            v-if="developer && safeToShow"
            :content="t('pageView.refresh')"
          >
            <Button
              type="text"
              shape="square"
              :aria-label="t('pageView.refresh')"
              :loading="
                status === 'refreshing' ||
                ((activeTab === 'grants' || activeTab === 'applications') &&
                  catalogStatus === 'refreshing')
              "
              :disabled="
                drawerBusy ||
                busy ||
                ((activeTab === 'grants' || activeTab === 'applications') && catalogBusy)
              "
              @click="refreshCurrentTab"
              ><template #icon><IconRefresh /></template
            ></Button>
          </Tooltip>
        </template>
        <TabPane
          key="profile"
          :title="t('developerDetails.basicInformation')"
        >
          <PageSkeleton v-if="status === 'initial-loading'" />
          <div
            v-else-if="developer && safeToShow"
            class="developer-tab-content"
          >
            <template v-if="!profile">
              <div class="profile-summary">
                <div class="profile-title">
                  <span class="muted">{{ t('common.type') }}</span>
                  <span>{{
                    t(
                      developer.kind === 'organization'
                        ? 'developerDetails.organization'
                        : 'developerDetails.individual',
                    )
                  }}</span>
                </div>
                <Button
                  v-if="canEditProfile"
                  :disabled="!ready || drawerBusy"
                  @click="editProfile"
                  >{{ t('developerDetails.editDeveloper') }}</Button
                >
              </div>
              <dl class="developer-fields">
                <div>
                  <dt>{{ t('common.signInEmail') }}</dt>
                  <dd>
                    {{ developer.email }}
                    <CopyButton
                      :name="t('common.signInEmail')"
                      :value="developer.email"
                    />
                  </dd>
                </div>
                <div>
                  <dt>{{ t('common.created') }}</dt>
                  <dd>{{ timestamp(developer.created_at) }}</dd>
                </div>
                <div>
                  <dt>{{ t('developerDetails.contact') }}</dt>
                  <dd>{{ developer.contact || '-' }}</dd>
                </div>
                <div>
                  <dt>{{ t('developerDetails.phone') }}</dt>
                  <dd>{{ developer.phone || '-' }}</dd>
                </div>
                <div
                  v-if="developer.note"
                  class="developer-notes"
                >
                  <dt>{{ t('common.notes') }}</dt>
                  <dd>{{ developer.note }}</dd>
                </div>
              </dl>
              <section
                v-if="canChangeStatus"
                class="developer-status setting-row"
              >
                <div>
                  <h3>{{ t('developerDetails.statusHeading') }}</h3>
                  <p class="muted">
                    {{
                      t(
                        developer.enabled
                          ? 'developerDetails.disableImpact'
                          : 'developerDetails.enableImpact',
                      )
                    }}
                  </p>
                </div>
                <Button
                  :status="developer.enabled ? 'danger' : 'normal'"
                  :disabled="!ready || drawerBusy"
                  @click="toggleDeveloper"
                  >{{
                    t(
                      developer.enabled
                        ? 'developerDetails.disableDeveloper'
                        : 'developerDetails.enableDeveloper',
                    )
                  }}</Button
                >
              </section>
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
          <PageSkeleton v-if="status === 'initial-loading'" />
          <div
            v-else-if="developer && safeToShow"
            class="developer-tab-content"
          >
            <Alert
              v-if="!developer.enabled"
              type="warning"
              >{{ t('developerDetails.disabledAccountNote') }}</Alert
            >
            <div class="account-settings">
              <section class="setting-row">
                <div>
                  <h3>{{ t('developerDetails.portalLogin') }}</h3>
                  <StatusText
                    :status="developer.account_enabled ? 'success' : 'normal'"
                    :text="
                      t(
                        developer.account_enabled
                          ? 'developerDetails.loginEnabled'
                          : 'developerDetails.loginDisabled',
                      )
                    "
                  />
                </div>
                <Button
                  v-if="canManageAccount"
                  type="text"
                  :status="developer.account_enabled ? 'danger' : 'normal'"
                  :disabled="!ready || drawerBusy"
                  @click="openAccount('set_enabled')"
                  >{{
                    t(
                      developer.account_enabled
                        ? 'developerDetails.disableLogin'
                        : 'developerDetails.enableLogin',
                    )
                  }}</Button
                >
              </section>
              <section class="setting-row">
                <div>
                  <h3>{{ t('common.signInEmail') }}</h3>
                  <p class="muted">
                    {{ developer.email }}
                    <CopyButton
                      :name="t('common.signInEmail')"
                      :value="developer.email"
                    />
                  </p>
                </div>
                <Button
                  v-if="canManageAccount"
                  type="text"
                  :disabled="!ready || drawerBusy"
                  @click="openAccount('set_email')"
                  >{{ t('developerDetails.changeEmail') }}</Button
                >
              </section>
              <section
                v-if="canManageAccount || developer.must_change_password"
                class="setting-row"
              >
                <div>
                  <h3>{{ t('developerDetails.password') }}</h3>
                  <div
                    v-if="developer.must_change_password"
                    class="action-row"
                  >
                    <StatusText
                      status="warning"
                      :text="t('developerDetails.temporaryPassword')"
                    />
                    <span
                      class="muted"
                      v-if="developer.temporary_password_expires_at"
                      >{{ t('developerDetails.temporaryPasswordExpiry') }}
                      {{ timestamp(developer.temporary_password_expires_at) }}</span
                    >
                  </div>
                  <p
                    v-if="canManageAccount"
                    class="muted"
                  >
                    {{ t('developerDetails.endExistingPortalSessionsAndIssueATemporary') }}
                  </p>
                </div>
                <Button
                  v-if="canManageAccount"
                  type="text"
                  :disabled="!ready || drawerBusy"
                  @click="openAccount('reset_password')"
                  >{{ t('developerDetails.resetPassword') }}</Button
                >
              </section>
              <section
                v-if="canManageAccount"
                class="setting-row"
              >
                <div>
                  <h3>{{ t('developerDetails.portalSessions') }}</h3>
                  <p class="muted">{{ t('developerDetails.signOutThisDeveloperOnEveryDevice') }}</p>
                </div>
                <Button
                  type="text"
                  status="danger"
                  :disabled="!ready || drawerBusy"
                  @click="openAccount('revoke_sessions')"
                  >{{ t('developerDetails.revokeSessions') }}</Button
                >
              </section>
            </div>
          </div>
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
          <PageSkeleton
            v-if="status === 'initial-loading' || catalogLoading"
            layout="list"
          />
          <div
            v-else-if="developer && safeToShow"
            class="developer-tab-content"
          >
            <Alert
              v-if="catalogError && canReadCatalog"
              type="warning"
              role="alert"
            >
              {{ uiMessage(catalogError) }}
              <template #action
                ><Button @click="refreshCatalog">{{
                  t('developerDetails.retry')
                }}</Button></template
              >
            </Alert>
            <template v-if="apiIDs && catalogVisible">
              <APIChoicePicker
                v-show="!grantPreview"
                v-model="apiIDs"
                :can-bulk="canChangeGrantScope"
                server-bulk
                @labels="rememberLabels"
                @bulk="changeGrantScope"
                :disabled="saving || !ready || catalogStatus !== 'ready'"
                :load="loadChoices"
                :legend="t('developerDetails.directApiGrants')"
                :empty="t('developerDetails.createApisBeforeAssigningGrants')"
              />
              <div
                v-if="!grantPreview && grantScopes.length"
                class="profile-summary"
              >
                <p>{{ t('apiSelection.bulkReview') }}</p>
                <ul>
                  <li
                    v-for="scope in grantScopes"
                    :key="scope.id"
                    class="action-row"
                  >
                    <span>{{
                      t(
                        scope.include
                          ? 'apiSelection.pendingAddScope'
                          : 'apiSelection.pendingRemoveScope',
                        { name: scope.label },
                      )
                    }}</span>
                    <Button
                      :disabled="saving"
                      @click="removeGrantScope(scope.id)"
                      >{{ t('common.cancel') }}</Button
                    >
                  </li>
                </ul>
              </div>
              <template v-if="grantPreview">
                <div class="profile-summary">
                  <h3>
                    {{
                      t('developerDetails.previewSummary', {
                        added: grantPreview.added.length,
                        removed: grantPreview.removed.length,
                      })
                    }}
                  </h3>
                  <span class="muted"
                    >{{ t('grants.expiry') }} {{ timestamp(grantPreview.expires_at) }}</span
                  >
                </div>
                <Alert
                  v-if="previewExpired"
                  type="warning"
                  role="alert"
                  >{{ t('developerDetails.previewExpired') }}</Alert
                >
                <Alert
                  v-if="impactedNames.length"
                  type="warning"
                  role="alert"
                >
                  {{
                    t(
                      impactedNames.length === 1
                        ? 'developerDetails.removeGrantFromApplication'
                        : 'developerDetails.removeGrantFromApplications',
                    )
                  }}
                  <p>{{ t('grants.affectedApplications') }} · {{ impactedNames.join(', ') }}</p>
                </Alert>
                <Table
                  :data="changes"
                  row-key="id"
                  :pagination="false"
                  :bordered="false"
                  :columns="
                    businessColumns([
                      { title: t('developerDetails.grantChange'), slotName: 'change', width: 110 },
                      { title: t('common.api'), slotName: 'api' },
                    ])
                  "
                >
                  <template #change="{ record }">
                    <Tag :color="record.added ? 'green' : 'red'">{{
                      t(record.added ? 'grants.added' : 'grants.removed')
                    }}</Tag>
                  </template>
                  <template #api="{ record }">
                    <div class="preview-item">
                      {{ record.name }}
                      <div
                        v-if="record.api"
                        class="api-route"
                      >
                        <HttpMethod :method="record.api.method" /><code>{{ record.api.path }}</code>
                      </div>
                      <CopyButton
                        v-else
                        :name="t('apiSelection.apiId')"
                        :value="record.id"
                      />
                    </div>
                  </template>
                </Table>
              </template>
              <Alert
                v-else-if="affected.length"
                type="warning"
              >
                {{
                  t(
                    affected.length === 1
                      ? 'developerDetails.removeGrantFromApplication'
                      : 'developerDetails.removeGrantFromApplications',
                  )
                }}
                <p>
                  {{ t('grants.affectedApplications') }} ·
                  {{ affected.map((app) => app.name).join(', ') }}
                </p>
              </Alert>
            </template>
            <template v-else-if="!apiIDs">
              <div
                v-if="developer.api_ids.length || canManageGrants"
                class="grants-toolbar"
              >
                <Input
                  v-if="developer.api_ids.length"
                  v-model="grantSearch"
                  allow-clear
                  class="grant-search"
                  :placeholder="t('developerDetails.searchGrants')"
                  :input-attrs="{ 'aria-label': t('developerDetails.searchGrants') }"
                />
                <Button
                  v-if="canManageGrants"
                  :disabled="!ready || drawerBusy || catalogStatus !== 'ready'"
                  @click="editGrants"
                  >{{ t('developerDetails.editApiGrants') }}</Button
                >
              </div>
              <Alert
                v-if="canWriteGrants && !canManageGrants"
                type="info"
                >{{ t('developerDetails.grantRestricted') }}</Alert
              >
              <DataTable
                v-if="visibleGrants.length"
                :key="grantSearch"
                :rows="visibleGrants"
                :column-min-widths="[224]"
                :column-widths="[undefined, 144]"
                :columns="[t('common.api'), t('routeForm.apiGroup')]"
              >
                <template #default="{ row, column }">
                  <div
                    v-if="column === 0"
                    class="developer-resource"
                  >
                    <span
                      class="grant-name"
                      :title="row.name"
                      >{{ row.name }}</span
                    >
                    <div
                      v-if="row.path && row.method"
                      class="api-route"
                    >
                      <HttpMethod :method="row.method" />
                      <code :title="row.path">{{ row.path }}</code>
                    </div>
                    <CopyButton
                      v-else
                      :name="t('apiSelection.apiId')"
                      :value="row.id"
                    />
                  </div>
                  <template v-else>{{ row.group || '-' }}</template>
                </template>
              </DataTable>
              <EmptyState
                v-else
                :description="
                  t(grantSearch ? 'apiSelection.noMatchingApis' : 'developerDetails.noGrants')
                "
              />
            </template>
          </div>
        </TabPane>
        <TabPane
          v-if="canManageApplications"
          key="applications"
          :title="
            t('developerDetails.withCount', {
              label: t('common.applications'),
              count: identity?.application_count ?? 0,
            })
          "
        >
          <PageSkeleton
            v-if="status === 'initial-loading' || catalogLoading"
            layout="list"
          />
          <div
            v-else-if="developer && safeToShow"
            class="developer-tab-content"
          >
            <Alert
              v-if="catalogError && canReadCatalog"
              type="warning"
              role="alert"
            >
              {{ uiMessage(catalogError) }}
              <template #action
                ><Button @click="refreshCatalog">{{
                  t('developerDetails.retry')
                }}</Button></template
              >
            </Alert>
            <div class="grants-toolbar">
              <Button :href="applicationLink">{{
                t('developerDetails.manageApplications')
              }}</Button>
            </div>
            <DataTable
              v-if="developer.applications.length"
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
                  class="application-name"
                >
                  <span :title="row.name">{{ row.name }}</span>
                  <CopyButton
                    :name="t('applications.applicationId')"
                    :value="row.id"
                  />
                </div>
                <StatusText
                  v-else-if="column === 1"
                  :status="row.enabled ? 'success' : 'normal'"
                  :text="t(row.enabled ? 'common.enabled' : 'common.disabled')"
                />
                <TypographyText
                  v-else
                  class="developer-api-names"
                  :title="row.api_ids.map(apiName).join(', ')"
                  >{{ row.api_ids.map(apiName).join(', ') || '-' }}</TypographyText
                >
              </template>
            </DataTable>
            <EmptyState
              v-else
              :description="t('developerDetails.noApplications')"
            />
          </div>
        </TabPane>
      </Tabs>
    </div>

    <template
      v-if="profile || apiIDs"
      #footer
    >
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
            :disabled="!ready || recordChanged || !profileDirty"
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
            @click="returnToSelection"
          >
            {{ t('developerDetails.returnToSelection') }}
          </Button>
          <Button
            type="primary"
            :loading="saving"
            :status="grantPreview?.removed.length ? 'danger' : 'normal'"
            :disabled="
              !ready ||
              grantsChanged ||
              !grantsDirty ||
              !canManageGrants ||
              previewExpired ||
              catalogStatus !== 'ready'
            "
            @click="saveGrants"
          >
            {{ t(grantPreview ? 'developerDetails.saveGrants' : 'developerDetails.previewAction') }}
          </Button>
        </template>
      </div>
    </template>
  </WorkspaceDrawer>
  <Modal
    v-if="unknownReset"
    :title="t('temporaryRecovery.title')"
    :busy="false"
    @close="unknownReset = ''"
  >
    <p>
      <span>{{ unknownReset }}</span>
    </p>
    <p>{{ t('temporaryRecovery.reset') }}</p>
  </Modal>
  <Modal
    v-if="account && accountCopy"
    :danger="
      (account.action === 'set_enabled' && !account.enabled) ||
      account.action === 'revoke_sessions' ||
      account.action === 'reset_password'
    "
    :title="accountCopy.title"
    :submit="accountCopy.confirm"
    :busy="saving"
    :submit-disabled="!ready || recordChanged || (account.action === 'set_email' && !accountDirty)"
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
    <div class="account-target">
      <span>{{ identity?.name }}</span><span class="muted">{{ identity?.email }}</span>
    </div>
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
    >{{
      t(pendingStatus.enabled ? 'developerDetails.disableImpact' : 'developerDetails.enableImpact')
    }}</EnableDialog
  >
</template>

<style scoped>
.developer-footer-actions,
.developer-identity,
.profile-summary,
.profile-title,
.grants-toolbar,
.account-target,
.application-name,
.api-route {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
}
.developer-footer-actions {
  justify-content: flex-end;
}
.developer-identity {
  flex: 1;
  flex-wrap: nowrap;
  margin-inline-end: 12px;
}
.developer-name {
  font-size: 16px;
  font-weight: 500;
  line-height: 24px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.developer-identity .status-text {
  flex: none;
  white-space: nowrap;
}
.developer-body,
.developer-tabs {
  min-width: 0;
}
.developer-tabs :deep(.arco-tabs-content-item:not(.arco-tabs-content-item-active)) {
  visibility: hidden;
}
.developer-tab-content {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  min-width: 0;
  gap: 16px;
  padding-block-start: 8px;
  overflow-wrap: anywhere;
}
.profile-summary {
  justify-content: space-between;
}
.profile-title {
  gap: 8px 16px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.developer-fields {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  margin: 0;
}
@container dialog (min-width:600px) {
  .developer-fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
.developer-fields dt {
  color: var(--color-text-2);
}
.developer-fields dd {
  margin: 4px 0 0;
}
.developer-notes {
  grid-column: 1/-1;
}
.developer-notes dd {
  white-space: pre-wrap;
}
.developer-status {
  margin-block-start: 8px;
  border-top: 1px solid var(--color-border-2);
  padding-top: 20px;
}
.setting-row {
  display: flex;
  gap: 8px 16px;
  align-items: center;
  flex-wrap: wrap;
}
.setting-row > div {
  flex: 1 1 340px;
  min-width: 0;
  display: grid;
  gap: 4px;
  grid-template-columns: minmax(0, 1fr);
}
.account-settings .setting-row + .setting-row {
  border-block-start: 1px solid var(--color-border-2);
  padding-top: 16px;
  margin-top: 16px;
}
.account-target {
  overflow-wrap: anywhere;
}
.grants-toolbar {
  justify-content: flex-end;
}
.grants-toolbar .grant-search {
  flex: 1 1 240px;
  min-width: 0;
}
.developer-resource {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 4px;
  min-width: 0;
}
.api-route {
  align-items: baseline;
  flex-wrap: nowrap;
  color: var(--color-text-2);
}
.api-route code {
  font-size: 13px;
  line-height: 22px;
}
.preview-item {
  overflow-wrap: anywhere;
  white-space: normal;
}
.application-name {
  flex-wrap: nowrap;
}
.application-name > span,
.grant-name,
.developer-resource .api-route code,
.developer-api-names {
  min-width: 0;
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
