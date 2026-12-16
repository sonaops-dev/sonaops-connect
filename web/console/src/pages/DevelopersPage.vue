<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { Button, Card, Input, Message, Tag } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import APISelection from '../../../shared/src/APISelection.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import { APIError, type APIRoute } from '../../../shared/src/api'
import type { PageHeading } from '../../../shared/src/pageData'
import DeveloperForm from '../DeveloperForm.vue'
import DeveloperDetails from '../DeveloperDetails.vue'
import DeveloperSignInEmail from '../DeveloperSignInEmail.vue'
import TemporaryLoginDialog from '../TemporaryLogin.vue'
import { admin } from '../consoleAPI'
import type { CreateDeveloper, Developer, TemporaryLogin } from '../consoleAPI'

defineProps<{ heading: PageHeading }>()
const { data, busy, error, refresh } = usePageData(
  async () => {
    const [developers, apis] = await Promise.all([
      admin.list<Developer>('developers'),
      admin.list<APIRoute>('apis'),
    ])
    return { developers, apis }
  },
  { developers: [], apis: [] },
)
const { search, matches } = useSearch()
const filtered = computed(() =>
  data.value.developers.filter((developer) => matches([developer.name, developer.email])),
)
const selection = ref('')
const draft = ref<CreateDeveloper>()
const login = ref<TemporaryLogin>()
const unknownCreation = ref('')
const draftInitial = ref('')
const draftDirty = computed(
  () => !!draft.value && JSON.stringify(draft.value) !== draftInitial.value,
)
const developerForm = useTemplateRef('developerForm')
const signInEmail = useTemplateRef('signInEmail')
const { busy: saving, error: actionError, run } = useAction()
const temporaryLoginDialog = useTemplateRef('temporaryLoginDialog')
const developerDetails = useTemplateRef('developerDetails')
function canLeave() {
  if (saving.value) return false
  if (selection.value) return developerDetails.value?.canLeave() ?? true
  if (login.value && !(temporaryLoginDialog.value?.canLeave() ?? false)) return false
  return !draftDirty.value || window.confirm(t('draftSafety.discard'))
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

function returnToDevelopers() {
  selection.value = ''
  void refresh()
}

function openDeveloper() {
  actionError.value = ''
  draft.value = { name: '', email: '', kind: 'individual', note: '', api_ids: [] }
  draftInitial.value = JSON.stringify(draft.value)
}
function closeDeveloper() {
  if (!saving.value && (!draftDirty.value || window.confirm(t('draftSafety.discard'))))
    draft.value = undefined
}

function create() {
  if (!draft.value) return
  if (!developerForm.value?.validate() || !signInEmail.value?.validate()) return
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
  <DeveloperDetails
    v-if="selection"
    ref="developerDetails"
    :id="selection"
    :apis="data.apis"
    @back="returnToDevelopers"
  />
  <PageView
    v-else
    :title="heading.title"
    :description="heading.description"
    :busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <template #actions
      ><Button
        type="primary"
        @click="openDeveloper"
        >{{ t('developers.createDeveloper') }}</Button
      ></template
    >
    <Card
      :title="t('common.developers')"
      :body-style="{ padding: 0 }"
    >
      <div
        v-if="data.developers.length"
        class="toolbar"
      >
        <Input
          v-model="search"
          :placeholder="t('common.filterList')"
          :input-attrs="{ 'aria-label': t('common.filterList') }"
          allow-clear
        />
      </div>
      <DataTable
        v-if="filtered.length"
        :rows="filtered"
        :columns="[
          t('developers.nameEmail'),
          t('common.type'),
          t('common.status'),
          t('console.apis'),
          t('common.applications'),
          t('common.actions'),
        ]"
      >
        <template #default="{ row, column }">
          <template v-if="column === 0"
            ><strong>{{ row.name }}</strong
            ><small>{{ row.email }}</small></template
          >
          <template v-if="column === 1">{{
            row.kind === 'organization'
              ? t('developerDetails.organization')
              : t('developerDetails.individual')
          }}</template>
          <div
            v-if="column === 2"
            class="action-row"
          >
            <Tag :color="row.enabled ? 'green' : 'red'">{{
              row.enabled
                ? t('developerDetails.developerEnabled')
                : t('developerDetails.developerDisabled')
            }}</Tag>
            <Tag
              v-if="!row.account_enabled"
              color="red"
              >{{ t('developerDetails.loginDisabled') }}</Tag
            >
            <Tag
              v-else-if="row.must_change_password"
              color="orange"
              >{{ t('developerDetails.temporaryPassword') }}</Tag
            >
          </div>
          <template v-if="column === 3">{{ row.api_ids.length }}</template>
          <template v-if="column === 4">{{ row.application_count }}</template>
          <Button
            v-if="column === 5"
            type="text"
            :aria-label="t('rowActions.manageDeveloper', { name: row.name, email: row.email })"
            @click="selection = row.id"
            >{{ t('developers.manageDeveloper') }}</Button
          >
        </template>
      </DataTable>
      <EmptyState
        v-else
        :title="search ? t('developers.noMatchingDevelopers') : t('developers.noDevelopersYet')"
        :detail="
          search
            ? t('developers.tryADifferentNameOrEmail')
            : t('developers.createADeveloperIdentityAndChooseTheApis')
        "
      >
        <Button
          v-if="!search"
          type="primary"
          @click="openDeveloper"
          >{{ t('developers.createDeveloper') }}</Button
        >
        <Button
          v-else
          @click="search = ''"
          >{{ t('apiUx.clearFilters') }}</Button
        >
      </EmptyState>
    </Card>
    <template #dialogs>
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
      <Modal
        v-if="draft"
        :title="t('developers.createDeveloper')"
        :submit="t('developers.createAndGeneratePassword')"
        :busy="saving"
        :error="actionError"
        wide
        novalidate
        @close="closeDeveloper"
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
        <APISelection
          v-model="draft.api_ids"
          :disabled="saving"
          :apis="data.apis"
          :legend="t('developerDetails.directApiGrants')"
          :empty="t('developers.noApisAreAvailableToGrantYouCan')"
        />
      </Modal>
      <TemporaryLoginDialog
        v-if="login"
        ref="temporaryLoginDialog"
        :login="login"
        @close="login = undefined"
      />
    </template>
  </PageView>
</template>
