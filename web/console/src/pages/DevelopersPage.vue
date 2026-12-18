<script setup lang="ts">
import { confirmDiscard } from '../../../shared/src/decision'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { apiSelectionFingerprint } from '../apiSelectionFingerprint'
import { t } from '../../../shared/src/locale'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import {
  Alert,
  Badge,
  Button,
  Form,
  Step,
  Steps,
  Input,
  Message,
  Select,
  Tooltip,
  TypographyText,
} from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import PageSkeleton from '../../../shared/src/PageSkeleton.vue'
import PageRefreshNotice from '../../../shared/src/PageRefreshNotice.vue'
import { useConsoleAccess } from '../access'
import Modal from '../../../shared/src/Modal.vue'
import APISelection from '../../../shared/src/APISelection.vue'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import CopyButton from '../../../shared/src/CopyButton.vue'
import { APIError, timestamp, uiMessage, type APIRoute } from '../../../shared/src/api'
import type { PageHeading } from '../../../shared/src/pageData'
import DeveloperForm from '../DeveloperForm.vue'
import DeveloperDetails from '../DeveloperDetails.vue'
import DeveloperSignInEmail from '../DeveloperSignInEmail.vue'
import TemporaryLoginDialog from '../TemporaryLogin.vue'
import { admin } from '../consoleAPI'
import type { CreateDeveloper, Developer, TemporaryLogin } from '../consoleAPI'

defineProps<{ heading: PageHeading }>()
const {
  data: developers,
  busy,
  error,
  status,
  refresh,
} = usePageData(() => admin.list<Developer>('developers'), [])
const {
  data: apis,
  status: catalogStatus,
  error: catalogError,
  refresh: refreshCatalog,
} = usePageData(() => admin.list<APIRoute>('apis'), [], { immediate: false })
let catalogRequested = false
function loadCatalog() {
  if (catalogRequested) return
  catalogRequested = true
  return refreshCatalog()
}
function refreshList() {
  return Promise.all([refresh(), catalogRequested ? refreshCatalog() : undefined])
}

const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
const kind = ref<Developer['kind']>()
const state = ref<'enabled' | 'disabled'>()
const filtersActive = computed(() => Boolean(search.value || kind.value || state.value))
const filtered = computed(() =>
  developers.value.filter(
    (row) =>
      (!kind.value || kind.value === row.kind) &&
      (!state.value || (state.value === 'enabled') === row.enabled) &&
      matches([row.name, row.email]),
  ),
)
const tableKey = computed(() => JSON.stringify([search.value, kind.value, state.value]))
function resetFilters() {
  clearSearch()
  kind.value = undefined
  state.value = undefined
}
const selection = ref<Developer>()
const drawerVisible = ref(false)
function manageDeveloper(row: Developer) {
  selection.value = row
  drawerVisible.value = true
}
function updateDeveloper(developer: Developer) {
  developers.value = developers.value.map((row) => (row.id === developer.id ? developer : row))
}
const draft = ref<CreateDeveloper>()
const access = useConsoleAccess()
const canCreate = computed(() => access.can('developers:write'))
const canGrant = computed(() => access.can('grants:write') && access.can('apis:read'))
const grantable = computed(() =>
  apis.value.filter((api) => api.id && access.can('grants:write', 'api', api.id)),
)
const step = ref(1)
const stepHeading = useTemplateRef('stepHeading')
const canSubmit = computed(
  () =>
    ready.value &&
    canCreate.value &&
    (!draft.value?.api_ids.length ||
      (canGrant.value && catalogStatus.value === 'ready' && !apisChanged.value)),
)
const login = ref<TemporaryLogin>()
const unknownCreation = ref('')
const draftInitial = ref('')
const draftApis = ref<Record<string, string>>({})
const ready = computed(() => status.value === 'ready')
const apisChanged = computed(
  () =>
    !!draft.value &&
    draft.value.api_ids.some(
      (id) =>
        draftApis.value[id] !==
        apiSelectionFingerprint(grantable.value.find((api) => api.id === id)),
    ),
)
watch(
  () => draft.value?.api_ids,
  (ids) => {
    const next: Record<string, string> = {}
    for (const id of ids ?? [])
      next[id] =
        draftApis.value[id] ?? apiSelectionFingerprint(apis.value.find((api) => api.id === id))
    draftApis.value = next
  },
  { deep: true, flush: 'sync' },
)
const draftDirty = computed(
  () => !!draft.value && JSON.stringify(draft.value) !== draftInitial.value,
)
const developerForm = useTemplateRef('developerForm')
const signInEmail = useTemplateRef('signInEmail')
providePageVisibility(status, refreshList)
const { busy: saving, error: actionError, run } = useAction()
const temporaryLoginDialog = useTemplateRef('temporaryLoginDialog')
const developerDetails = useTemplateRef('developerDetails')
async function canLeave() {
  if (saving.value) return false
  if (drawerVisible.value) return (await developerDetails.value?.canLeave()) ?? true
  if (login.value && !((await temporaryLoginDialog.value?.canLeave()) ?? false)) return false
  return !draftDirty.value || (await confirmDiscard(t('draftSafety.discard')))
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (saving.value || draftDirty.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))

function openDeveloper() {
  if (!ready.value || !canCreate.value) return
  step.value = 1
  actionError.value = ''
  draft.value = { name: '', email: '', kind: 'individual', note: '', api_ids: [] }
  draftInitial.value = JSON.stringify(draft.value)
  draftApis.value = {}
}
function changeStep(target: 1 | 2) {
  if (saving.value || !draft.value) return
  if (target === 2) {
    if (!developerForm.value?.validate() || !signInEmail.value?.validate()) return
    void (catalogRequested ? refreshCatalog() : loadCatalog())
  }
  step.value = target
  showStepHeading()
}
function showStepHeading() {
  void nextTick(() => {
    stepHeading.value?.focus({ preventScroll: true })
    stepHeading.value?.scrollIntoView({ block: 'start' })
  })
}
watch(actionError, (error) => {
  if (error) showStepHeading()
})
async function closeDeveloper() {
  if (!saving.value && (!draftDirty.value || (await confirmDiscard(t('draftSafety.discard')))))
    draft.value = undefined
}

async function create() {
  if (!draft.value || !ready.value || !canCreate.value || saving.value) return
  if (step.value === 1 && canGrant.value) {
    changeStep(2)
    return
  }
  if (!canSubmit.value) return
  if (!developerForm.value?.validate() || !signInEmail.value?.validate()) {
    step.value = 1
    return
  }
  const email = draft.value.email
  return run(async () => {
    try {
      login.value = await admin.send('developers', 'POST', draft.value)
    } catch (err) {
      if (err instanceof APIError && err.status < 500) throw err
      unknownCreation.value = email
      draft.value = undefined
      await refresh()
      return
    }
    draft.value = undefined
    await refresh()
    Message.success(t('developers.developerCreated'))
  })
}
</script>

<template>
  <PageView
    layout="list"
    :title="heading.title"
    :description="heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="status === 'initial-error' ? refresh : undefined"
  >
    <section class="panel list-surface">
      <SearchForm
        class="developer-toolbar"
        :reload="refreshList"
        :reload-busy="busy"
        @search="applySearch"
      >
        <template #query>
          <Input
            v-model="draftSearch"
            :placeholder="t('developers.search')"
            :input-attrs="{ 'aria-label': t('developers.search') }"
            allow-clear
          />
        </template>
        <template #criteria>
          <Select
            v-model="kind"
            :aria-label="t('common.type')"
            :placeholder="t('common.type')"
            :options="[
              { value: 'individual', label: t('developerDetails.individual') },
              { value: 'organization', label: t('developerDetails.organization') },
            ]"
            allow-clear
          />
          <Select
            v-model="state"
            :aria-label="t('common.status')"
            :placeholder="t('common.status')"
            :options="[
              { value: 'enabled', label: t('common.enabled') },
              { value: 'disabled', label: t('common.disabled') },
            ]"
            allow-clear
          />
        </template>
        <template #query-actions>
          <Button @click="resetFilters">{{ t('developers.reset') }}</Button>
        </template>
        <template #tools>
          <Button
            v-if="canCreate"
            type="primary"
            :disabled="!ready"
            @click="openDeveloper"
          >
            {{ t('developers.createDeveloper') }}
          </Button>
        </template>
      </SearchForm>
      <DataTable
        :action-column-width="120"
        :column-widths="[undefined, 120, 140, 120, 120, 180]"
        :column-min-widths="[300]"
        v-if="filtered.length"
        :scroll-key="tableKey"
        :key="tableKey"
        class="developer-table"
        :rows="filtered"
        :columns="[
          t('developerDetails.developer'),
          t('common.type'),
          t('common.status'),
          t('developerDetails.apiAccess'),
          t('common.applications'),
          t('common.created'),
          t('common.actions'),
        ]"
      >
        <template #default="{ row, column }">
          <div
            v-if="column === 0"
            class="developer-identity"
          >
            <Tooltip :content="row.name">
              <TypographyText class="developer-identity__name">{{ row.name }}</TypographyText>
            </Tooltip>
            <div class="developer-identity__email">
              <Tooltip :content="row.email">
                <TypographyText
                  type="secondary"
                  class="developer-identity__address"
                >
                  {{ row.email }}
                </TypographyText>
              </Tooltip>
              <CopyButton
                :value="row.email"
                :name="t('common.signInEmail')"
              />
            </div>
          </div>
          <template v-else-if="column === 1">{{
            row.kind === 'organization'
              ? t('developerDetails.organization')
              : t('developerDetails.individual')
          }}</template>
          <Badge
            v-else-if="column === 2"
            :status="row.enabled ? 'success' : 'normal'"
            :text="t(row.enabled ? 'common.enabled' : 'common.disabled')"
          />
          <template v-else-if="column === 3">{{ row.api_ids.length }}</template>
          <template v-else-if="column === 4">{{ row.application_count }}</template>
          <template v-else-if="column === 5">{{ timestamp(row.created_at) }}</template>
          <Button
            v-else-if="column === 6"
            type="text"
            :aria-label="t('rowActions.manageDeveloper', { name: row.name, email: row.email })"
            @click="manageDeveloper(row)"
            >{{ t('developers.manage') }}</Button
          >
        </template>
      </DataTable>
      <EmptyState v-else>
        <Button
          v-if="filtersActive"
          @click="resetFilters"
          >{{ t('apiUx.clearFilters') }}</Button
        >
      </EmptyState>
    </section>
    <template #dialogs>
      <DeveloperDetails
        v-if="selection"
        :key="selection.id"
        ref="developerDetails"
        :row="selection"
        :visible="drawerVisible"
        :apis="apis"
        :catalog-status="catalogStatus"
        :catalog-error="catalogError"
        :load-catalog="loadCatalog"
        :refresh-catalog="refreshCatalog"
        @dismiss="drawerVisible = false"
        @closed="selection = undefined"
        @updated="updateDeveloper"
      />
      <Modal
        v-if="unknownCreation"
        :title="t('temporaryRecovery.title')"
        :busy="false"
        @close="unknownCreation = ''"
      >
        <p>
          <strong>{{ unknownCreation }}</strong>
        </p>
        <p>{{ t('temporaryRecovery.creation') }}</p>
      </Modal>
      <WorkspaceDrawer
        v-if="draft"
        :visible="['ready', 'refreshing', 'stale'].includes(status)"
        :title="t('developers.createDeveloper')"
        width="min(720px, 100vw)"
        :busy="saving"
        @cancel="closeDeveloper"
      >
        <div
          v-if="canGrant"
          ref="stepHeading"
          tabindex="-1"
          class="step-heading"
          :aria-label="
            t(step === 1 ? 'developerDetails.basicInformation' : 'developers.optionalGrants')
          "
        >
          <span
            class="compact-steps"
            role="status"
            >{{ step }} / 2 ·
            {{
              t(step === 1 ? 'developerDetails.basicInformation' : 'developers.optionalGrants')
            }}</span
          >
          <Steps
            class="wide-steps"
            :current="step"
            small
          >
            <Step :title="t('developerDetails.basicInformation')" />
            <Step :title="t('developers.optionalGrants')" />
          </Steps>
        </div>
        <PageRefreshNotice :disabled="saving" />
        <Alert
          v-if="actionError"
          type="error"
          role="alert"
          >{{ uiMessage(actionError) }}</Alert
        >
        <Form
          v-show="step === 1"
          id="create-developer"
          :model="draft"
          layout="vertical"
          novalidate
          @submit="create"
        >
          <DeveloperForm
            ref="developerForm"
            :profile="draft"
            :disabled="saving"
          >
            <DeveloperSignInEmail
              ref="signInEmail"
              v-model.trim="draft.email"
              :disabled="saving"
              class="full"
              :hint="t('developers.theDeveloperUsesThisEmailToSignIn')"
            />
          </DeveloperForm>
        </Form>
        <div
          v-if="canGrant"
          v-show="step === 2"
          class="grant-step"
        >
          <div class="creation-summary">
            <span>{{ draft.name }}</span
            ><span class="muted">{{ draft.email }}</span>
          </div>
          <p class="muted">{{ t('developers.grantsHelp') }}</p>
          <PageSkeleton
            v-if="catalogStatus === 'initial-loading'"
            layout="list"
          />
          <Alert
            v-if="catalogError"
            type="warning"
            role="alert"
          >
            {{ uiMessage(catalogError) }}
            <template #action
              ><Button @click="refreshCatalog">{{ t('pageView.retryPage') }}</Button></template
            >
          </Alert>
          <Alert
            v-else-if="apisChanged && catalogStatus === 'ready'"
            type="warning"
            role="status"
            >{{ t('pageView.recordChanged') }}</Alert
          >
          <APISelection
            v-if="['ready', 'refreshing', 'stale'].includes(catalogStatus)"
            v-model="draft.api_ids"
            :disabled="saving || catalogStatus !== 'ready'"
            :apis="grantable"
            :legend="t('developerDetails.directApiGrants')"
            :empty="t('developers.noApisAreAvailableToGrantYouCan')"
          />
        </div>
        <p
          v-if="!canGrant || step === 2"
          class="muted"
        >
          {{ t('developers.passwordHelp') }}
        </p>
        <template #footer>
          <div class="create-actions">
            <Button
              :disabled="saving"
              @click="closeDeveloper"
              >{{ t('common.cancel') }}</Button
            >
            <Button
              v-if="step === 2"
              :disabled="saving"
              @click="changeStep(1)"
              >{{ t('developers.previous') }}</Button
            >
            <Button
              type="primary"
              html-type="submit"
              form="create-developer"
              :loading="saving"
              :disabled="step === 1 && canGrant ? !ready : !canSubmit"
              >{{
                t(
                  step === 1 && canGrant
                    ? 'developers.next'
                    : 'developers.createAndGeneratePassword',
                )
              }}</Button
            >
          </div>
        </template>
      </WorkspaceDrawer>
      <TemporaryLoginDialog
        v-if="login"
        ref="temporaryLoginDialog"
        :login="login"
        @close="login = undefined"
      />
    </template>
  </PageView>
</template>

<style scoped>
.compact-steps {
  display: none;
}
@container dialog (width < 420px) {
  .compact-steps {
    display: block;
  }
  .wide-steps {
    display: none;
  }
}
.step-heading {
  scroll-margin-top: 24px;
}
.creation-summary,
.create-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  overflow-wrap: anywhere;
}
.create-actions {
  justify-content: flex-end;
}
.create-actions > :first-child {
  margin-inline-end: auto;
}
.grant-step {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
}

.developer-toolbar :deep(.list-toolbar__filters) {
  flex: 1 1 530px;
}
.developer-toolbar :deep(.search-form__query) {
  flex: 1 1 480px;
}
.developer-toolbar :deep(.search-form__query > .arco-select) {
  flex: 0 1 128px;
  min-width: 96px;
}
.developer-toolbar :deep(.search-form__query > .arco-input-wrapper) {
  max-width: 320px;
}
@container workspace (max-width: 600px) {
  .developer-toolbar :deep(.search-form__query) {
    display: grid;
    grid-template-columns: minmax(0, 1fr) repeat(2, auto);
  }
  .developer-toolbar :deep(.search-form__query > .arco-select) {
    grid-row: 2;
    min-width: 0;
  }
  .developer-toolbar :deep(.search-form__query > .arco-btn) {
    grid-row: 1;
  }
}

.developer-table :deep(.arco-table-td) {
  height: 64px;
}
.developer-table :deep(.arco-table-td .arco-table-cell) {
  padding-block: 7px;
}
.developer-identity {
  display: grid;
  gap: 4px;
  min-width: 0;
}
.developer-identity__name,
.developer-identity__address {
  min-width: 0;
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.developer-identity__name {
  font-size: 14px;
  font-weight: 500;
}
.developer-identity__email {
  display: flex;
  align-items: center;
  gap: 4px;
}
.developer-identity__address {
  font-size: 12px;
}
.developer-identity__email :deep(button) {
  flex: none;
}
</style>
